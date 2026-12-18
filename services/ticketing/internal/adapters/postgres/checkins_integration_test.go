package postgres_test

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	pgadapter "event-platform/services/ticketing/internal/adapters/postgres"
	"event-platform/services/ticketing/internal/adapters/qr"
	"event-platform/services/ticketing/internal/app"
	"event-platform/services/ticketing/internal/domain"
)

func TestTicketingCheckIns_PostgresR6RaceR7OfflineConflictsAndTamper(t *testing.T) {
	ctx := context.Background()
	pool := startTicketingPostgres(t)
	store := pgadapter.NewStore(pool)
	syncUC := app.NewReadModelSyncUseCase(nil)

	qrSvc, err := qr.NewService("qr-pg-1", "", true)
	require.NoError(t, err)
	_, err = store.UpsertQRSigningKey(ctx, domain.QRSigningKey{
		KeyID:        qrSvc.KeyID(),
		PublicKeyB64: qrSvc.PublicKeyB64(),
		Algorithm:    "Ed25519",
		Active:       true,
		CreatedAt:    time.Now().UTC(),
	})
	require.NoError(t, err)

	cfg := app.CatalogConfig{AllowPaidTickets: false}
	catalogUC := app.NewCatalogUseCase(store, store, cfg)
	regUC := app.NewRegistrationUseCase(store, store, qrSvc, cfg)
	checkInUC := app.NewCheckInUseCase(store, store, qrSvc)

	orgID := uuid.Must(uuid.NewV7()).String()
	staffID := uuid.Must(uuid.NewV7()).String()
	doorID := uuid.Must(uuid.NewV7()).String()
	eventA := uuid.Must(uuid.NewV7()).String()
	eventB := uuid.Must(uuid.NewV7()).String()
	now := time.Now().UTC()

	require.True(t, deliverInTx(t, ctx, pool, syncUC, mustEvent(t, "core.organization.created", orgID, map[string]any{
		"organization_id": orgID, "slug": "gdg-check", "name": "GDG Check", "verified": true, "created_at": now,
	})))
	require.True(t, deliverInTx(t, ctx, pool, syncUC, mustEvent(t, "core.organization.member_changed", orgID+":"+staffID, map[string]any{
		"organization_id": orgID, "user_id": staffID, "action": "added", "role": "staff", "changed_at": now,
	})))
	require.True(t, deliverInTx(t, ctx, pool, syncUC, mustEvent(t, "core.organization.member_changed", orgID+":"+doorID, map[string]any{
		"organization_id": orgID, "user_id": doorID, "action": "added", "role": "checkin", "changed_at": now,
	})))
	for i, eid := range []string{eventA, eventB} {
		require.True(t, deliverInTx(t, ctx, pool, syncUC, mustEvent(t, "core.event.published", eid, map[string]any{
			"event_id": eid, "organization_id": orgID, "slug": fmt.Sprintf("ev-ci-%d", i), "title": fmt.Sprintf("Event CI %d", i),
			"status": "published", "starts_at": now.Add(time.Hour), "ends_at": now.Add(4 * time.Hour),
			"timezone": "Africa/Addis_Ababa", "city": "Addis", "format": "in_person",
			"category_slug": nil, "categories": []string{}, "is_free": true, "published_at": now,
		})))
	}

	ttA, err := catalogUC.CreateTicketType(ctx, staffID, eventA, app.CreateTicketTypeInput{Name: "Pass A"})
	require.NoError(t, err)
	ttB, err := catalogUC.CreateTicketType(ctx, staffID, eventB, app.CreateTicketTypeInput{Name: "Pass B"})
	require.NoError(t, err)

	// 1. R6 (Double check-in race): 20 goroutines scan the same ticket simultaneously.
	t.Run("R6_20_goroutines_scan_same_ticket_once", func(t *testing.T) {
		attendeeID := uuid.Must(uuid.NewV7()).String()
		res, rErr := regUC.Register(ctx, attendeeID, eventA, app.CreateRegistrationInput{
			TicketTypeID:   ttA.ID,
			IdempotencyKey: "r6-seed",
			CorrelationID:  "corr-r6-seed",
			TokenName:      "R6 Runner",
		})
		require.NoError(t, rErr)
		require.NotNil(t, res.Ticket)

		const n = 20
		var wg sync.WaitGroup
		start := make(chan struct{})
		var accepted atomic.Int32
		var alreadyCheckedIn atomic.Int32

		for i := range n {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				dev := fmt.Sprintf("scanner-%d", idx)
				<-start
				_, cErr := checkInUC.CheckInOnline(ctx, doorID, eventA, res.Ticket.QRToken, &dev, "corr-r6")
				if cErr == nil {
					accepted.Add(1)
				} else {
					var ce *domain.ConflictError
					require.ErrorAs(t, cErr, &ce)
					require.Equal(t, "already_checked_in", ce.Code)
					alreadyCheckedIn.Add(1)
				}
			}(i)
		}
		close(start)
		wg.Wait()

		require.Equal(t, int32(1), accepted.Load())
		require.Equal(t, int32(19), alreadyCheckedIn.Load())

		var tkStatus string
		var outboxCount int
		require.NoError(t, pool.QueryRow(ctx, `SELECT status FROM tickets WHERE id = $1`, res.Ticket.ID).Scan(&tkStatus))
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM outbox_events WHERE event_type = 'ticketing.ticket.checked_in' AND subject = $1`, "ticket:"+res.Ticket.ID).Scan(&outboxCount))
		require.Equal(t, "used", tkStatus)
		require.Equal(t, 1, outboxCount)
	})

	// 2. R7 (Offline sync conflict earliest-timestamp-wins + idempotent retry + tampered/wrong-event/cancelled/manual).
	t.Run("R7_offline_conflict_idempotent_retry_and_manual", func(t *testing.T) {
		// Ticket 1: offline earliest-wins subject
		u1 := uuid.Must(uuid.NewV7()).String()
		r1, err := regUC.Register(ctx, u1, eventA, app.CreateRegistrationInput{
			TicketTypeID: ttA.ID, IdempotencyKey: "r7-t1", TokenName: "Door Victim",
		})
		require.NoError(t, err)
		t1 := r1.Ticket

		// Ticket 2: cancelled ticket (must land in rejected[])
		u2 := uuid.Must(uuid.NewV7()).String()
		r2, err := regUC.Register(ctx, u2, eventA, app.CreateRegistrationInput{
			TicketTypeID: ttA.ID, IdempotencyKey: "r7-t2", TokenName: "Cancelled User",
		})
		require.NoError(t, err)
		t2Cancelled := r2.Ticket
		require.NoError(t, regUC.CancelMyRegistration(ctx, u2, r2.Registration.ID, "corr-cancel-t2"))

		// Ticket 3: issued for Event B (must land in rejected[] with wrong_event when scanned at Event A)
		u3 := uuid.Must(uuid.NewV7()).String()
		r3, err := regUC.Register(ctx, u3, eventB, app.CreateRegistrationInput{
			TicketTypeID: ttB.ID, IdempotencyKey: "r7-t3", TokenName: "Wrong Event User",
		})
		require.NoError(t, err)
		t3WrongEvent := r3.Ticket

		// Ticket 4: manual check-in target
		u4 := uuid.Must(uuid.NewV7()).String()
		r4, err := regUC.Register(ctx, u4, eventA, app.CreateRegistrationInput{
			TicketTypeID: ttA.ID, IdempotencyKey: "r7-t4", TokenName: "Manual Guest",
		})
		require.NoError(t, err)

		// Device B (later timestamp = now + 2m) syncs first, along with tampered, cancelled, wrong_event, and future scans.
		tLate := t1.IssuedAt.Add(2 * time.Minute)
		tEarlier := t1.IssuedAt.Add(30 * time.Second)
		tLater := t1.IssuedAt.Add(4 * time.Minute)
		tFuture := time.Now().UTC().Add(30 * time.Minute)

		batchB, err := checkInUC.CheckInBatch(ctx, doorID, eventA, "device-B", []domain.OfflineScanInput{
			{QRToken: t1.QRToken, ScannedAt: tLate},
			{QRToken: "forged.payload", ScannedAt: tLate},
			{QRToken: t2Cancelled.QRToken, ScannedAt: tLate},
			{QRToken: t3WrongEvent.QRToken, ScannedAt: tLate},
			{QRToken: t1.QRToken, ScannedAt: tFuture},
		}, "corr-batch-B")
		require.NoError(t, err)
		require.Equal(t, 1, batchB.Accepted)
		require.Equal(t, 0, batchB.Conflicts)
		require.Len(t, batchB.Rejected, 4)
		require.Equal(t, "invalid_qr_token", batchB.Rejected[0].Reason)
		require.Equal(t, "ticket_cancelled", batchB.Rejected[1].Reason)
		require.Equal(t, "wrong_event", batchB.Rejected[2].Reason)
		require.Equal(t, "future_scanned_at", batchB.Rejected[3].Reason)

		// Device A (earlier timestamp = issued_at + 30s) syncs later -> MUST win as earliest valid timestamp!
		batchA, err := checkInUC.CheckInBatch(ctx, doorID, eventA, "device-A", []domain.OfflineScanInput{
			{QRToken: t1.QRToken, ScannedAt: tEarlier},
		}, "corr-batch-A")
		require.NoError(t, err)
		require.Equal(t, 0, batchA.Accepted)
		require.Equal(t, 1, batchA.Conflicts)

		var winnerAt time.Time
		var winnerDev string
		var conflictRes string
		var conflictCount int
		var outboxCount int
		require.NoError(t, pool.QueryRow(ctx, `SELECT checked_in_at, checkin_device_id FROM tickets WHERE id = $1`, t1.ID).Scan(&winnerAt, &winnerDev))
		require.True(t, winnerAt.UTC().Truncate(time.Microsecond).Equal(tEarlier.UTC().Truncate(time.Microsecond)), "earliest timestamp must win")
		require.Equal(t, "device-A", winnerDev)
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM checkin_conflicts WHERE ticket_id = $1`, t1.ID).Scan(&conflictCount))
		require.Equal(t, 1, conflictCount)
		require.NoError(t, pool.QueryRow(ctx, `SELECT resolution FROM checkin_conflicts WHERE ticket_id = $1`, t1.ID).Scan(&conflictRes))
		require.Equal(t, "replaced_with_earlier", conflictRes)
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM outbox_events WHERE event_type = 'ticketing.ticket.checked_in' AND subject = $1`, "ticket:"+t1.ID).Scan(&outboxCount))
		require.Equal(t, 1, outboxCount, "conflict reconciliation must not emit duplicate ticket.checked_in outbox event")

		// Re-posting Device A's batch is idempotent -> duplicates=1, conflicts=0, conflictCount stays 1.
		batchARetry, err := checkInUC.CheckInBatch(ctx, doorID, eventA, "device-A", []domain.OfflineScanInput{
			{QRToken: t1.QRToken, ScannedAt: tEarlier},
		}, "corr-batch-A-retry")
		require.NoError(t, err)
		require.Equal(t, 0, batchARetry.Accepted)
		require.Equal(t, 1, batchARetry.Duplicates)
		require.Equal(t, 0, batchARetry.Conflicts)
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM checkin_conflicts WHERE ticket_id = $1`, t1.ID).Scan(&conflictCount))
		require.Equal(t, 1, conflictCount)

		// Device C (later timestamp) keeps existing winner (Device A) and logs kept_existing.
		batchC, err := checkInUC.CheckInBatch(ctx, doorID, eventA, "device-C", []domain.OfflineScanInput{
			{QRToken: t1.QRToken, ScannedAt: tLater},
		}, "corr-batch-C")
		require.NoError(t, err)
		require.Equal(t, 1, batchC.Conflicts)
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM checkin_conflicts WHERE ticket_id = $1 AND resolution = 'kept_existing'`, t1.ID).Scan(&conflictCount))
		require.Equal(t, 1, conflictCount)
		require.NoError(t, pool.QueryRow(ctx, `SELECT checkin_device_id FROM tickets WHERE id = $1`, t1.ID).Scan(&winnerDev))
		require.Equal(t, "device-A", winnerDev)

		// Manual check-in works cleanly and rejects repeat check-in.
		manualDev := "desk-1"
		checkedT4, err := checkInUC.CheckInManual(ctx, doorID, eventA, r4.Ticket.ID, &manualDev, "corr-manual")
		require.NoError(t, err)
		require.Equal(t, domain.TicketUsed, checkedT4.Status)
		_, err = checkInUC.CheckInManual(ctx, doorID, eventA, r4.Ticket.ID, &manualDev, "corr-manual-2")
		var ce *domain.ConflictError
		require.ErrorAs(t, err, &ce)
		require.Equal(t, "already_checked_in", ce.Code)
	})
}
