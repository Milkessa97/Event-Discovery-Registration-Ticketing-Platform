package postgres_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	authadapter "event-platform/services/core/internal/adapters/auth"
	pgadapter "event-platform/services/core/internal/adapters/postgres"
	"event-platform/services/core/internal/app"
	"event-platform/services/core/internal/domain"
)

type pgTestMailer struct {
	mu    sync.Mutex
	codes map[string]string
}

func (m *pgTestMailer) SendLoginCode(_ context.Context, toEmail, code string, _ time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.codes == nil {
		m.codes = make(map[string]string)
	}
	m.codes[toEmail] = code
	return nil
}

func (m *pgTestMailer) lastCode(email string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.codes[email]
}

type pgTestGoogle struct {
	ident app.GoogleIdentity
	err   error
}

func (g *pgTestGoogle) VerifyIDToken(context.Context, string) (app.GoogleIdentity, error) {
	return g.ident, g.err
}

func startCorePostgres(t *testing.T) *pgxpool.Pool {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	repoRoot, err := filepath.Abs(filepath.Join("..", "..", "..", "..", ".."))
	require.NoError(t, err)

	initScript := filepath.Join(repoRoot, "deploy", "compose", "postgres", "init", "01_databases.sh")
	ctr, err := postgres.Run(
		ctx,
		"postgres:17.12-alpine",
		postgres.WithDatabase("postgres"),
		postgres.WithUsername("postgres"),
		postgres.WithPassword("postgres_dev_password"),
		postgres.WithInitScripts(initScript),
		postgres.BasicWaitStrategies(),
	)
	require.NoError(t, err)

	t.Cleanup(func() {
		termCtx, termCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer termCancel()
		_ = ctr.Terminate(termCtx)
	})

	endpoint, err := ctr.PortEndpoint(ctx, "5432/tcp", "")
	require.NoError(t, err)

	migrationsDir := filepath.Join(repoRoot, "services", "core", "migrations")
	src, err := iofs.New(os.DirFS(migrationsDir), ".")
	require.NoError(t, err)

	migDSN := fmt.Sprintf("pgx5://core_svc:core_dev_password@%s/core?sslmode=disable", endpoint)
	m, err := migrate.NewWithSourceInstance("iofs", src, migDSN)
	require.NoError(t, err)
	require.NoError(t, m.Up())
	srcErr, dbErr := m.Close()
	require.NoError(t, srcErr)
	require.NoError(t, dbErr)

	pgDSN := fmt.Sprintf("postgres://core_svc:core_dev_password@%s/core?sslmode=disable", endpoint)
	pool, err := pgxpool.New(ctx, pgDSN)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	return pool
}

func TestAuthStore_PostgresConcurrencyAndOutbox(t *testing.T) {
	ctx := context.Background()
	pool := startCorePostgres(t)
	store := pgadapter.NewAuthStore(pool)
	mailer := &pgTestMailer{}
	google := &pgTestGoogle{}
	tokenSvc, err := authadapter.NewEdDSATokenService("local", "pg-k1", "", authadapter.DefaultAccessTokenTTL)
	require.NoError(t, err)

	uc := app.NewAuthUseCase(store, store, mailer, google, tokenSvc, nil, app.AuthConfig{
		SecretPepper: "pg-test-pepper",
	})

	t.Run("concurrent_login_code_verify_consumes_once", func(t *testing.T) {
		email := "race-login@example.com"
		_, err := uc.RequestLoginCode(ctx, email, "10.0.0.1")
		require.NoError(t, err)
		code := mailer.lastCode(email)
		require.Len(t, code, 6)

		const workers = 20
		var successes atomic.Int32
		var failures atomic.Int32
		errCh := make(chan error, workers)
		var wg sync.WaitGroup
		start := make(chan struct{})

		for range workers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_, vErr := uc.VerifyLoginCode(ctx, "corr-race", email, code, "10.0.0.1")
				if vErr == nil {
					successes.Add(1)
					return
				}
				if vErr != domain.ErrInvalidCredentials {
					errCh <- vErr
					return
				}
				failures.Add(1)
			}()
		}

		close(start)
		wg.Wait()
		close(errCh)
		for gErr := range errCh {
			require.NoError(t, gErr)
		}

		require.Equal(t, int32(1), successes.Load())
		require.Equal(t, int32(workers-1), failures.Load())

		var outboxPayload string
		err = pool.QueryRow(
			ctx,
			`SELECT payload::text FROM outbox_events WHERE event_type = 'core.user.created' ORDER BY occurred_at DESC LIMIT 1`,
		).Scan(&outboxPayload)
		require.NoError(t, err)
		require.NotContains(t, outboxPayload, email)
	})

	t.Run("max_attempts_exhaustion_blocks_subsequent_valid_code", func(t *testing.T) {
		email := "attempts@example.com"
		_, err := uc.RequestLoginCode(ctx, email, "10.0.0.2")
		require.NoError(t, err)
		realCode := mailer.lastCode(email)
		wrongCode := "000000"
		if realCode == wrongCode {
			wrongCode = "999999"
		}

		for range app.LoginCodeMaxAttempts {
			_, vErr := uc.VerifyLoginCode(ctx, "corr-att", email, wrongCode, "10.0.0.2")
			require.ErrorIs(t, vErr, domain.ErrInvalidCredentials)
		}

		_, vErr := uc.VerifyLoginCode(ctx, "corr-att-valid", email, realCode, "10.0.0.2")
		require.ErrorIs(t, vErr, domain.ErrInvalidCredentials)
	})

	t.Run("google_links_existing_email_and_refresh_reuse_revokes_family", func(t *testing.T) {
		email := "link-and-reuse@example.com"
		_, err := uc.RequestLoginCode(ctx, email, "10.0.0.3")
		require.NoError(t, err)
		sess1, err := uc.VerifyLoginCode(ctx, "corr-1", email, mailer.lastCode(email), "10.0.0.3")
		require.NoError(t, err)

		google.ident = app.GoogleIdentity{
			Subject:       "google-uid-42",
			Email:         email,
			EmailVerified: true,
			Name:          "Dawit",
		}
		sessGoogle, err := uc.SignInWithGoogle(ctx, "corr-2", "id-tok", "10.0.0.3")
		require.NoError(t, err)
		require.Equal(t, sess1.User.ID, sessGoogle.User.ID)

		var userCount int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE email = $1`, email).Scan(&userCount))
		require.Equal(t, 1, userCount)

		// Rotate sess1 -> sess2, then replay sess1 to trigger family revocation on both.
		sess2, err := uc.RefreshSession(ctx, sess1.RefreshToken, "10.0.0.3")
		require.NoError(t, err)

		_, err = uc.RefreshSession(ctx, sess1.RefreshToken, "10.0.0.3")
		require.ErrorIs(t, err, domain.ErrInvalidCredentials)

		_, err = uc.RefreshSession(ctx, sess2.RefreshToken, "10.0.0.3")
		require.ErrorIs(t, err, domain.ErrInvalidCredentials)

		// UpdateMe saves core.user.updated outbox event without PII.
		newCity := "Hawassa"
		_, err = uc.UpdateMe(ctx, "corr-upd", sess1.User.ID, app.UpdateMeInput{City: &newCity})
		require.NoError(t, err)

		var payloadBytes []byte
		require.NoError(t, pool.QueryRow(
			ctx,
			`SELECT payload FROM outbox_events WHERE event_type = 'core.user.updated' AND subject = $1`,
			"user:"+sess1.User.ID,
		).Scan(&payloadBytes))
		var payload map[string]any
		require.NoError(t, json.Unmarshal(payloadBytes, &payload))
		require.Equal(t, "Hawassa", payload["city"])
		require.NotContains(t, payload, "email")
		require.NotContains(t, payload, "phone")
	})

	t.Run("concurrent_refresh_rotation_issues_at_most_once", func(t *testing.T) {
		email := "race-refresh@example.com"
		_, err := uc.RequestLoginCode(ctx, email, "10.0.0.4")
		require.NoError(t, err)
		sess, err := uc.VerifyLoginCode(ctx, "corr-r1", email, mailer.lastCode(email), "10.0.0.4")
		require.NoError(t, err)

		const workers = 10
		var successes atomic.Int32
		var latestRefresh string
		var mu sync.Mutex
		var wg sync.WaitGroup
		start := make(chan struct{})

		for range workers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				rotated, rErr := uc.RefreshSession(ctx, sess.RefreshToken, "10.0.0.4")
				if rErr == nil {
					successes.Add(1)
					mu.Lock()
					latestRefresh = rotated.RefreshToken
					mu.Unlock()
				}
			}()
		}

		close(start)
		wg.Wait()

		require.Equal(t, int32(1), successes.Load(), "at most one goroutine may rotate a single refresh token")
		require.NotEmpty(t, latestRefresh)
	})
}
