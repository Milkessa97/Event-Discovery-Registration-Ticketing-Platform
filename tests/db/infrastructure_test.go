package db_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
)

type dbEnv struct {
	endpoint string
	repoRoot string
}

// startPostgres boots a disposable Postgres 17 container seeded with 01_databases.sh
// so integration tests verify the exact same roles and database isolation used in Compose.
func startPostgres(t *testing.T) dbEnv {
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
		// Wait for two readiness logs because the official image restarts Postgres once after init scripts.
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

	return dbEnv{
		endpoint: endpoint,
		repoRoot: repoRoot,
	}
}

// serviceDSN connects as the service's least-privilege role (<svc>_svc), never as superuser.
func serviceDSN(scheme, endpoint, svc, dbName string) string {
	return fmt.Sprintf("%s://%s_svc:%s_dev_password@%s/%s?sslmode=disable", scheme, svc, svc, endpoint, dbName)
}

// newMigrator loads migrations via iofs rather than file:// URLs so Windows/Linux paths behave identically.
func newMigrator(t *testing.T, env dbEnv, svc string) *migrate.Migrate {
	t.Helper()

	migrationsDir := filepath.Join(env.repoRoot, "services", svc, "migrations")
	src, err := iofs.New(os.DirFS(migrationsDir), ".")
	require.NoError(t, err)

	m, err := migrate.NewWithSourceInstance("iofs", src, serviceDSN("pgx5", env.endpoint, svc, svc))
	require.NoError(t, err)

	return m
}

func closeMigrator(t *testing.T, m *migrate.Migrate) {
	t.Helper()
	srcErr, dbErr := m.Close()
	require.NoError(t, srcErr)
	require.NoError(t, dbErr)
}

func migrateAllUp(t *testing.T, env dbEnv) {
	t.Helper()
	for _, svc := range []string{"core", "ticketing", "payment", "notification"} {
		m := newMigrator(t, env, svc)
		err := m.Up()
		if err != nil && err != migrate.ErrNoChange {
			require.NoError(t, err)
		}
		closeMigrator(t, m)
	}
}

// listPublicTables returns sorted user tables in the public schema for verifying exact per-service schemas.
func listPublicTables(t *testing.T, ctx context.Context, env dbEnv, svc string) []string {
	t.Helper()

	pool, err := pgxpool.New(ctx, serviceDSN("postgres", env.endpoint, svc, svc))
	require.NoError(t, err)
	defer pool.Close()

	rows, err := pool.Query(ctx, `
		SELECT table_name
		FROM information_schema.tables
		WHERE table_schema = 'public' AND table_type = 'BASE TABLE'
		ORDER BY table_name
	`)
	require.NoError(t, err)
	defer rows.Close()

	var tables []string
	for rows.Next() {
		var name string
		require.NoError(t, rows.Scan(&name))
		tables = append(tables, name)
	}
	require.NoError(t, rows.Err())
	return tables
}

// newUUID generates a time-ordered UUIDv7 per ADR-0010.
func newUUID(t *testing.T) string {
	t.Helper()
	id, err := uuid.NewV7()
	require.NoError(t, err)
	return id.String()
}

func TestDatabaseFoundation(t *testing.T) {
	ctx := context.Background()
	env := startPostgres(t)

	expectedTables := map[string][]string{
		"core": {
			"auth_identities",
			"categories",
			"email_login_codes",
			"event_tags",
			"events",
			"organization_follows",
			"organization_invitations",
			"organization_members",
			"organizations",
			"outbox_events",
			"refresh_tokens",
			"schema_migrations",
			"tags",
			"users",
		},
		"ticketing": {
			"checkin_conflicts",
			"events_rm",
			"idempotency_keys",
			"inbox_messages",
			"organization_members_rm",
			"organizations_rm",
			"outbox_events",
			"qr_signing_keys",
			"registration_answers",
			"registration_questions",
			"registration_settings",
			"registrations",
			"schema_migrations",
			"ticket_types",
			"tickets",
			"users_rm",
		},
		"payment":      {"idempotency_keys", "inbox_messages", "outbox_events", "schema_migrations"},
		"notification": {"inbox_messages", "schema_migrations"},
		"discovery":    nil,
	}

	t.Run("1_apply_reverse_reapply", func(t *testing.T) {
		for _, svc := range []string{"core", "ticketing", "payment", "notification"} {
			m := newMigrator(t, env, svc)
			require.NoError(t, m.Up(), "initial up for %s", svc)
			require.Equal(t, expectedTables[svc], listPublicTables(t, ctx, env, svc))

			require.NoError(t, m.Down(), "down for %s", svc)
			require.Equal(t, []string{"schema_migrations"}, listPublicTables(t, ctx, env, svc))

			require.NoError(t, m.Up(), "reapply up for %s", svc)
			require.Equal(t, expectedTables[svc], listPublicTables(t, ctx, env, svc))
			closeMigrator(t, m)
		}
	})

	migrateAllUp(t, env)

	t.Run("2_exact_tables", func(t *testing.T) {
		for svc, want := range expectedTables {
			require.Equal(t, want, listPublicTables(t, ctx, env, svc), "tables for %s", svc)
		}
	})

	t.Run("3_constraints_reject_bad_rows", func(t *testing.T) {
		pool, err := pgxpool.New(ctx, serviceDSN("postgres", env.endpoint, "ticketing", "ticketing"))
		require.NoError(t, err)
		defer pool.Close()

		cases := []struct {
			name string
			sql  string
			args []any
		}{
			{
				name: "empty outbox event_type",
				sql:  `INSERT INTO outbox_events (id, event_type, subject, correlation_id, payload) VALUES ($1, '', 'order:1', 'corr-1', '{}'::jsonb)`,
				args: []any{newUUID(t)},
			},
			{
				name: "negative outbox attempts",
				sql:  `INSERT INTO outbox_events (id, event_type, subject, correlation_id, payload, attempts) VALUES ($1, 'order.created', 'order:1', 'corr-1', '{}'::jsonb, -1)`,
				args: []any{newUUID(t)},
			},
			{
				name: "non-positive outbox schema_version",
				sql:  `INSERT INTO outbox_events (id, event_type, schema_version, subject, correlation_id, payload) VALUES ($1, 'order.created', 0, 'order:1', 'corr-1', '{}'::jsonb)`,
				args: []any{newUUID(t)},
			},
			{
				name: "empty inbox consumer",
				sql:  `INSERT INTO inbox_messages (consumer, message_id, event_type) VALUES ('', $1, 'payment.succeeded')`,
				args: []any{newUUID(t)},
			},
			{
				name: "completed idempotency key without response_status",
				sql:  `INSERT INTO idempotency_keys (scope, idempotency_key, operation, request_hash, status, expires_at) VALUES ('user:1', 'k1', 'create_order', 'h1', 'completed', now() + interval '1 hour')`,
			},
			{
				name: "in_progress idempotency key with response_status",
				sql:  `INSERT INTO idempotency_keys (scope, idempotency_key, operation, request_hash, status, response_status, expires_at) VALUES ('user:1', 'k2', 'create_order', 'h1', 'in_progress', 201, now() + interval '1 hour')`,
			},
			{
				name: "empty idempotency_key",
				sql:  `INSERT INTO idempotency_keys (scope, idempotency_key, operation, request_hash, expires_at) VALUES ('user:1', '', 'create_order', 'h1', now() + interval '1 hour')`,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				_, execErr := pool.Exec(ctx, tc.sql, tc.args...)
				require.Error(t, execErr)
				var pgErr *pgconn.PgError
				require.ErrorAs(t, execErr, &pgErr)
				// PostgreSQL SQLSTATE 23514 = check_violation.
				require.Equal(t, "23514", pgErr.Code, "expected check_violation")
			})
		}
	})

	t.Run("4_outbox_concurrent_claim_and_lease", func(t *testing.T) {
		pool, err := pgxpool.New(ctx, serviceDSN("postgres", env.endpoint, "core", "core"))
		require.NoError(t, err)
		defer pool.Close()

		const totalRows = 200
		for i := range totalRows {
			_, err := pool.Exec(
				ctx,
				`INSERT INTO outbox_events (id, event_type, subject, correlation_id, payload) VALUES ($1, 'event.published', $2, $3, '{"ok":true}'::jsonb)`,
				newUUID(t),
				fmt.Sprintf("event:%d", i),
				fmt.Sprintf("corr-%d", i),
			)
			require.NoError(t, err)
		}

		const claimSQL = `
			UPDATE outbox_events
			SET locked_until = now() + interval '30 seconds'
			WHERE id IN (
				SELECT id
				FROM outbox_events
				WHERE published_at IS NULL
				  AND next_attempt_at <= now()
				  AND (locked_until IS NULL OR locked_until < now())
				ORDER BY occurred_at
				LIMIT 10
				FOR UPDATE SKIP LOCKED
			)
			RETURNING id::text
		`

		// Use a barrier channel so all 4 workers race on FOR UPDATE SKIP LOCKED at the same instant.
		const workers = 4
		var mu sync.Mutex
		claimed := make([]string, 0, totalRows)
		var wg sync.WaitGroup
		start := make(chan struct{})

		for range workers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				for {
					rows, qErr := pool.Query(ctx, claimSQL)
					require.NoError(t, qErr)

					var batch []string
					for rows.Next() {
						var id string
						require.NoError(t, rows.Scan(&id))
						batch = append(batch, id)
					}
					require.NoError(t, rows.Err())
					rows.Close()

					if len(batch) == 0 {
						return
					}

					mu.Lock()
					claimed = append(claimed, batch...)
					mu.Unlock()
				}
			}()
		}

		close(start)
		wg.Wait()

		require.Len(t, claimed, totalRows)
		unique := make(map[string]struct{}, totalRows)
		for _, id := range claimed {
			unique[id] = struct{}{}
		}
		require.Len(t, unique, totalRows, "no outbox row may be claimed twice")

		// While leased, claiming again must return zero rows.
		rows, err := pool.Query(ctx, claimSQL)
		require.NoError(t, err)
		require.False(t, rows.Next(), "leased rows must not be claimed before lease expires")
		require.NoError(t, rows.Err())
		rows.Close()

		// Once lease expires, rows can be claimed again.
		_, err = pool.Exec(ctx, `UPDATE outbox_events SET locked_until = now() - interval '1 second'`)
		require.NoError(t, err)

		rows, err = pool.Query(ctx, claimSQL)
		require.NoError(t, err)
		var reclaimed int
		for rows.Next() {
			var id string
			require.NoError(t, rows.Scan(&id))
			reclaimed++
		}
		require.NoError(t, rows.Err())
		rows.Close()
		require.Equal(t, 10, reclaimed)
	})

	t.Run("5_inbox_concurrent_dedupe", func(t *testing.T) {
		pool, err := pgxpool.New(ctx, serviceDSN("postgres", env.endpoint, "ticketing", "ticketing"))
		require.NoError(t, err)
		defer pool.Close()

		msgID := newUUID(t)
		const goroutines = 20
		var wg sync.WaitGroup
		start := make(chan struct{})
		results := make(chan int64, goroutines)

		for range goroutines {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				tag, execErr := pool.Exec(
					ctx,
					`INSERT INTO inbox_messages (consumer, message_id, event_type) VALUES ('ticketing.payments', $1, 'payment.succeeded') ON CONFLICT DO NOTHING`,
					msgID,
				)
				require.NoError(t, execErr)
				results <- tag.RowsAffected()
			}()
		}

		close(start)
		wg.Wait()
		close(results)

		var inserted int64
		for n := range results {
			inserted += n
		}
		require.Equal(t, int64(1), inserted, "only one concurrent insert should win")

		// Same message_id for a different consumer must succeed.
		tag, err := pool.Exec(
			ctx,
			`INSERT INTO inbox_messages (consumer, message_id, event_type) VALUES ('ticketing.audit', $1, 'payment.succeeded') ON CONFLICT DO NOTHING`,
			msgID,
		)
		require.NoError(t, err)
		require.Equal(t, int64(1), tag.RowsAffected())
	})

	t.Run("6_idempotency_concurrent_and_complete", func(t *testing.T) {
		pool, err := pgxpool.New(ctx, serviceDSN("postgres", env.endpoint, "payment", "payment"))
		require.NoError(t, err)
		defer pool.Close()

		const scope = "user:11111111-1111-4111-8111-111111111111"
		const idemKey = "idem-concurrent-key"
		const goroutines = 20

		var wg sync.WaitGroup
		start := make(chan struct{})
		results := make(chan int64, goroutines)

		for range goroutines {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				tag, execErr := pool.Exec(
					ctx,
					`INSERT INTO idempotency_keys (scope, idempotency_key, operation, request_hash, expires_at)
					 VALUES ($1, $2, 'initiate_payment', 'sha256:abc', now() + interval '24 hours')
					 ON CONFLICT (scope, idempotency_key) DO NOTHING`,
					scope,
					idemKey,
				)
				require.NoError(t, execErr)
				results <- tag.RowsAffected()
			}()
		}

		close(start)
		wg.Wait()
		close(results)

		var inserted int64
		for n := range results {
			inserted += n
		}
		require.Equal(t, int64(1), inserted)

		_, err = pool.Exec(
			ctx,
			`UPDATE idempotency_keys
			 SET status = 'completed', response_status = 201, response_body = '{"payment_id":"p1"}'::jsonb, completed_at = now()
			 WHERE scope = $1 AND idempotency_key = $2`,
			scope,
			idemKey,
		)
		require.NoError(t, err)

		var status string
		var respStatus int
		var respBody string
		err = pool.QueryRow(
			ctx,
			`SELECT status, response_status, response_body::text FROM idempotency_keys WHERE scope = $1 AND idempotency_key = $2`,
			scope,
			idemKey,
		).Scan(&status, &respStatus, &respBody)
		require.NoError(t, err)
		require.Equal(t, "completed", status)
		require.Equal(t, 201, respStatus)
		require.JSONEq(t, `{"payment_id":"p1"}`, respBody)
	})

	t.Run("7_cross_database_isolation", func(t *testing.T) {
		for _, pair := range []struct {
			role string
			db   string
		}{
			{role: "ticketing", db: "core"},
			{role: "notification", db: "ticketing"},
		} {
			pool, err := pgxpool.New(ctx, serviceDSN("postgres", env.endpoint, pair.role, pair.db))
			if err == nil {
				pingErr := pool.Ping(ctx)
				pool.Close()
				err = pingErr
			}
			require.Error(t, err, "%s_svc must not connect to %s database", pair.role, pair.db)
		}
	})
}
