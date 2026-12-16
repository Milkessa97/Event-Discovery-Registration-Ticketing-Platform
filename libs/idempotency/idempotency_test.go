package idempotency_test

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

	"event-platform/libs/idempotency"
)

func TestHashRequest_DeterministicAndCollisionSafe(t *testing.T) {
	h1 := idempotency.HashRequest([]byte("ab"), []byte("c"))
	h2 := idempotency.HashRequest([]byte("a"), []byte("bc"))
	h3 := idempotency.HashRequest([]byte("ab"), []byte("c"))

	require.Equal(t, h1, h3)
	require.NotEqual(t, h1, h2, "length-prefixing must distinguish part boundaries")
}

func TestBegin_RejectsInvalidInput(t *testing.T) {
	_, err := idempotency.Begin(context.Background(), nil, idempotency.Request{})
	require.Error(t, err)
}

func startTicketingPostgres(t *testing.T) *pgxpool.Pool {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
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

	migrationsDir := filepath.Join(repoRoot, "services", "ticketing", "migrations")
	src, err := iofs.New(os.DirFS(migrationsDir), ".")
	require.NoError(t, err)

	dsn := fmt.Sprintf("pgx5://ticketing_svc:ticketing_dev_password@%s/ticketing?sslmode=disable", endpoint)
	m, err := migrate.NewWithSourceInstance("iofs", src, dsn)
	require.NoError(t, err)
	require.NoError(t, m.Up())
	srcErr, dbErr := m.Close()
	require.NoError(t, srcErr)
	require.NoError(t, dbErr)

	pgDSN := fmt.Sprintf("postgres://ticketing_svc:ticketing_dev_password@%s/ticketing?sslmode=disable", endpoint)
	pool, err := pgxpool.New(ctx, pgDSN)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	return pool
}

func TestIdempotency_PostgresConcurrencyAndEdgeCases(t *testing.T) {
	ctx := context.Background()
	pool := startTicketingPostgres(t)

	t.Run("concurrent_retries_execute_once_and_replay", func(t *testing.T) {
		const workers = 20
		req := idempotency.Request{
			Scope:       "user:u1",
			Key:         "idem-concurrent-1",
			Operation:   "create_registration",
			RequestHash: idempotency.HashRequest([]byte(`{"ticket_type_id":"tt-1"}`)),
			TTL:         time.Hour,
		}

		var executed atomic.Int32
		var replayed atomic.Int32
		errCh := make(chan error, workers)
		var wg sync.WaitGroup
		start := make(chan struct{})

		for range workers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start

				tx, txErr := pool.Begin(ctx)
				if txErr != nil {
					errCh <- txErr
					return
				}
				defer func() { _ = tx.Rollback(ctx) }()

				res, beginErr := idempotency.Begin(ctx, tx, req)
				if beginErr != nil {
					errCh <- beginErr
					return
				}

				switch res.Outcome {
				case idempotency.OutcomeAcquired:
					executed.Add(1)
					body := json.RawMessage(`{"registration_id":"reg-1","status":"confirmed"}`)
					if compErr := idempotency.Complete(ctx, tx, req.Scope, req.Key, 201, body); compErr != nil {
						errCh <- compErr
						return
					}
					if commitErr := tx.Commit(ctx); commitErr != nil {
						errCh <- commitErr
					}
				case idempotency.OutcomeReplay:
					replayed.Add(1)
					if res.ResponseStatus != 201 {
						errCh <- fmt.Errorf("expected replay status 201, got %d", res.ResponseStatus)
						return
					}
					if string(res.ResponseBody) != `{"registration_id":"reg-1","status":"confirmed"}` &&
						string(res.ResponseBody) != `{"status": "confirmed", "registration_id": "reg-1"}` {
						var got, want map[string]any
						if uErr := json.Unmarshal(res.ResponseBody, &got); uErr != nil {
							errCh <- uErr
							return
						}
						_ = json.Unmarshal([]byte(`{"registration_id":"reg-1","status":"confirmed"}`), &want)
						if fmt.Sprint(got) != fmt.Sprint(want) {
							errCh <- fmt.Errorf("unexpected replay body: %s", string(res.ResponseBody))
							return
						}
					}
					if commitErr := tx.Commit(ctx); commitErr != nil {
						errCh <- commitErr
					}
				default:
					errCh <- fmt.Errorf("unexpected outcome: %s", res.Outcome)
				}
			}()
		}

		close(start)
		wg.Wait()
		close(errCh)

		for gErr := range errCh {
			require.NoError(t, gErr)
		}

		require.Equal(t, int32(1), executed.Load(), "mutation must run exactly once")
		require.Equal(t, int32(workers-1), replayed.Load(), "all remaining retries must replay stored response")
	})

	t.Run("mismatch_on_different_payload_or_operation", func(t *testing.T) {
		req := idempotency.Request{
			Scope:       "user:u1",
			Key:         "idem-mismatch-1",
			Operation:   "create_registration",
			RequestHash: idempotency.HashRequest([]byte(`{"ticket_type_id":"tt-1"}`)),
		}

		res, err := idempotency.Begin(ctx, pool, req)
		require.NoError(t, err)
		require.Equal(t, idempotency.OutcomeAcquired, res.Outcome)
		require.NoError(t, idempotency.Complete(ctx, pool, req.Scope, req.Key, 201, json.RawMessage(`{"ok":true}`)))

		diffPayload := req
		diffPayload.RequestHash = idempotency.HashRequest([]byte(`{"ticket_type_id":"tt-2"}`))
		res2, err2 := idempotency.Begin(ctx, pool, diffPayload)
		require.ErrorIs(t, err2, idempotency.ErrRequestMismatch)
		require.Equal(t, idempotency.OutcomeMismatch, res2.Outcome)
	})

	t.Run("expired_key_can_be_reacquired", func(t *testing.T) {
		_, err := pool.Exec(
			ctx,
			`INSERT INTO idempotency_keys (scope, idempotency_key, operation, request_hash, status, response_status, response_body, expires_at)
			 VALUES ('user:u2', 'idem-expired-1', 'create_registration', 'old-hash', 'completed', 201, '{"old":true}'::jsonb, now() - interval '1 minute')`,
		)
		require.NoError(t, err)

		res, err := idempotency.Begin(ctx, pool, idempotency.Request{
			Scope:       "user:u2",
			Key:         "idem-expired-1",
			Operation:   "create_registration",
			RequestHash: "new-hash",
		})
		require.NoError(t, err)
		require.Equal(t, idempotency.OutcomeAcquired, res.Outcome)
	})
}
