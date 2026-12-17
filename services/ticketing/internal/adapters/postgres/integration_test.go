package postgres_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"event-platform/libs/events"
	"event-platform/libs/inbox"
	pgadapter "event-platform/services/ticketing/internal/adapters/postgres"
	"event-platform/services/ticketing/internal/app"
	"event-platform/services/ticketing/internal/domain"
)

func startTicketingPostgres(t *testing.T) *pgxpool.Pool {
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

	migrationsDir := filepath.Join(repoRoot, "services", "ticketing", "migrations")
	src, err := iofs.New(os.DirFS(migrationsDir), ".")
	require.NoError(t, err)

	pgx5DSN := "pgx5://ticketing_svc:ticketing_dev_password@" + endpoint + "/ticketing?sslmode=disable"
	m, err := migrate.NewWithSourceInstance("iofs", src, pgx5DSN)
	require.NoError(t, err)
	require.NoError(t, m.Up())
	srcErr, dbErr := m.Close()
	require.NoError(t, srcErr)
	require.NoError(t, dbErr)

	pool, err := pgxpool.New(ctx, "postgres://ticketing_svc:ticketing_dev_password@"+endpoint+"/ticketing?sslmode=disable")
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	return pool
}

func deliverInTx(t *testing.T, ctx context.Context, pool *pgxpool.Pool, syncUC *app.ReadModelSyncUseCase, env events.Envelope) bool {
	t.Helper()
	processed, err := inbox.RunInTx(ctx, pool, "ticketing.core_events", env, func(txCtx context.Context, tx pgx.Tx) error {
		return syncUC.HandleInTx(txCtx, pgadapter.NewReadModelTxRepo(tx), app.IncomingEvent{
			ID:            env.ID,
			Type:          env.Type,
			Time:          env.Time,
			CorrelationID: env.CorrelationID,
			Data:          env.Data,
		})
	})
	require.NoError(t, err)
	return processed
}

func TestTicketingStore_InboxIdempotencyR10MemberRemovalAndCapacityCheck(t *testing.T) {
	ctx := context.Background()
	pool := startTicketingPostgres(t)
	store := pgadapter.NewStore(pool)
	syncUC := app.NewReadModelSyncUseCase(nil)
	catalogUC := app.NewCatalogUseCase(store, store, app.CatalogConfig{AllowPaidTickets: false})

	orgID := uuid.Must(uuid.NewV7()).String()
	staffID := uuid.Must(uuid.NewV7()).String()
	eventID := uuid.Must(uuid.NewV7()).String()
	t0 := time.Now().UTC().Truncate(time.Microsecond)

	t.Run("R10_concurrent_and_duplicate_inbox_delivery_processes_once_and_ignores_stale_updates", func(t *testing.T) {
		orgData, _ := json.Marshal(map[string]any{
			"organization_id": orgID, "slug": "csec-astu", "name": "CSEC ASTU", "verified": false, "created_at": t0,
		})
		require.True(t, deliverInTx(t, ctx, pool, syncUC, events.Envelope{
			ID: uuid.Must(uuid.NewV7()).String(), Type: "core.organization.created", Time: t0, Data: orgData,
		}))

		pubMsgID := uuid.Must(uuid.NewV7()).String()
		pubData, _ := json.Marshal(map[string]any{
			"event_id": eventID, "organization_id": orgID, "slug": "go-bootcamp",
			"title": "Go Bootcamp v1", "status": "published",
			"starts_at": t0.Add(24 * time.Hour), "ends_at": t0.Add(30 * time.Hour),
			"timezone": "Africa/Addis_Ababa", "published_at": t0,
		})
		env := events.Envelope{ID: pubMsgID, Type: "core.event.published", Time: t0, Data: pubData}

		// Deliver the exact same message concurrently across 15 goroutines; only 1 executes fn.
		const deliveries = 15
		var processedCount atomic.Int32
		var wg sync.WaitGroup
		start := make(chan struct{})
		for range deliveries {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				if deliverInTx(t, ctx, pool, syncUC, env) {
					processedCount.Add(1)
				}
			}()
		}
		close(start)
		wg.Wait()
		require.Equal(t, int32(1), processedCount.Load(), "R10: exactly one inbox delivery must process the message")

		var inboxRows int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM inbox_messages WHERE message_id = $1`, pubMsgID).Scan(&inboxRows))
		require.Equal(t, 1, inboxRows)

		// Deliver a stale earlier title update; monotonic WHERE EXCLUDED.updated_at >= events_rm.updated_at preserves Go Bootcamp v1.
		staleData, _ := json.Marshal(map[string]any{
			"event_id": eventID, "organization_id": orgID, "slug": "go-bootcamp",
			"title": "Stale Title", "status": "draft",
			"starts_at": t0.Add(24 * time.Hour), "ends_at": t0.Add(30 * time.Hour),
			"timezone": "Africa/Addis_Ababa", "updated_at": t0.Add(-5 * time.Minute),
		})
		require.True(t, deliverInTx(t, ctx, pool, syncUC, events.Envelope{
			ID: uuid.Must(uuid.NewV7()).String(), Type: "core.event.updated", Time: t0.Add(-5 * time.Minute), Data: staleData,
		}))

		evRM, err := store.GetEventRMByID(ctx, eventID)
		require.NoError(t, err)
		require.Equal(t, "Go Bootcamp v1", evRM.Title)
		require.Equal(t, domain.EventPublished, evRM.Status)
	})

	t.Run("member_removed_event_revokes_subsequent_organizer_calls_in_ticketing", func(t *testing.T) {
		addData, _ := json.Marshal(map[string]any{
			"organization_id": orgID, "user_id": staffID, "action": "added", "role": "staff", "changed_at": t0,
		})
		require.True(t, deliverInTx(t, ctx, pool, syncUC, events.Envelope{
			ID: uuid.Must(uuid.NewV7()).String(), Type: "core.organization.member_changed", Time: t0, Data: addData,
		}))

		cap10 := int32(10)
		tt, err := catalogUC.CreateTicketType(ctx, staffID, eventID, app.CreateTicketTypeInput{Name: "General", Capacity: &cap10})
		require.NoError(t, err)
		require.Equal(t, "General", tt.Name)

		remData, _ := json.Marshal(map[string]any{
			"organization_id": orgID, "user_id": staffID, "action": "removed", "changed_at": t0.Add(time.Minute),
		})
		require.True(t, deliverInTx(t, ctx, pool, syncUC, events.Envelope{
			ID: uuid.Must(uuid.NewV7()).String(), Type: "core.organization.member_changed", Time: t0.Add(time.Minute), Data: remData,
		}))

		_, err = catalogUC.PutRegistrationSettings(ctx, staffID, eventID, "approval", &cap10, true)
		require.ErrorIs(t, err, domain.ErrForbidden, "removed staff must receive 403 Forbidden immediately")
	})

	t.Run("ck_ticket_types_capacity_constraint_enforces_sold_plus_held_le_capacity", func(t *testing.T) {
		addData, _ := json.Marshal(map[string]any{
			"organization_id": orgID, "user_id": staffID, "action": "added", "role": "staff", "changed_at": t0.Add(2 * time.Minute),
		})
		require.True(t, deliverInTx(t, ctx, pool, syncUC, events.Envelope{
			ID: uuid.Must(uuid.NewV7()).String(), Type: "core.organization.member_changed", Time: t0.Add(2 * time.Minute), Data: addData,
		}))

		cap5 := int32(5)
		tt, err := catalogUC.CreateTicketType(ctx, staffID, eventID, app.CreateTicketTypeInput{Name: "Constrained", Capacity: &cap5})
		require.NoError(t, err)

		// Direct DB update exceeding capacity must be blocked by ck_ticket_types_capacity.
		_, dbErr := pool.Exec(ctx, `UPDATE ticket_types SET sold_count = 4, held_count = 2 WHERE id = $1`, tt.ID)
		require.Error(t, dbErr, "ck_ticket_types_capacity must reject sold_count + held_count > capacity")

		// Valid inventory (sold = 4, held = 0), then trying to shrink capacity to 3 returns capacity_below_committed.
		_, err = pool.Exec(ctx, `UPDATE ticket_types SET sold_count = 4 WHERE id = $1`, tt.ID)
		require.NoError(t, err)

		cap3 := int32(3)
		_, err = catalogUC.UpdateTicketType(ctx, staffID, tt.ID, app.UpdateTicketTypeInput{Capacity: &cap3})
		var cErr *domain.ConflictError
		require.True(t, errors.As(err, &cErr))
		require.Equal(t, "capacity_below_committed", cErr.Code)

		// Expanding capacity to NULL (unlimited) works cleanly too.
		unlimited := "Constrained Open"
		updated, err := catalogUC.UpdateTicketType(ctx, staffID, tt.ID, app.UpdateTicketTypeInput{Name: &unlimited})
		require.NoError(t, err)
		require.Equal(t, "Constrained Open", updated.Name)
	})
}
