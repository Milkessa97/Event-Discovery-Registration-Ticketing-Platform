package postgres_test

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"event-platform/libs/events"
	pgadapter "event-platform/services/ticketing/internal/adapters/postgres"
	"event-platform/services/ticketing/internal/app"
	"event-platform/services/ticketing/internal/domain"
)

func TestTicketingRegistrations_PostgresR1R2ActiveUniquenessAndCSV(t *testing.T) {
	ctx := context.Background()
	pool := startTicketingPostgres(t)
	store := pgadapter.NewStore(pool)
	syncUC := app.NewReadModelSyncUseCase(nil)
	cfg := app.CatalogConfig{AllowPaidTickets: false}
	catalogUC := app.NewCatalogUseCase(store, store, cfg)
	regUC := app.NewRegistrationUseCase(store, store, app.NoopTicketTokenSigner{}, cfg)

	orgID := uuid.Must(uuid.NewV7()).String()
	staffID := uuid.Must(uuid.NewV7()).String()
	now := time.Now().UTC()

	// Seed org, staff member, and two events via inbox read-model sync.
	evOpenID := uuid.Must(uuid.NewV7()).String()
	evMultiCapID := uuid.Must(uuid.NewV7()).String()
	evApprovalID := uuid.Must(uuid.NewV7()).String()

	require.True(t, deliverInTx(t, ctx, pool, syncUC, mustEvent(t, "core.organization.created", orgID, map[string]any{
		"organization_id": orgID, "slug": "gdg", "name": "GDG", "verified": true, "created_at": now,
	})))
	require.True(t, deliverInTx(t, ctx, pool, syncUC, mustEvent(t, "core.organization.member_changed", orgID+":"+staffID, map[string]any{
		"organization_id": orgID, "user_id": staffID, "action": "added", "role": "staff", "changed_at": now,
	})))
	for i, eid := range []string{evOpenID, evMultiCapID, evApprovalID} {
		require.True(t, deliverInTx(t, ctx, pool, syncUC, mustEvent(t, "core.event.published", eid, map[string]any{
			"event_id": eid, "organization_id": orgID, "slug": fmt.Sprintf("ev-%d", i), "title": fmt.Sprintf("Event %d", i),
			"status": "published", "starts_at": now.Add(time.Hour), "ends_at": now.Add(3 * time.Hour),
			"timezone": "Africa/Addis_Ababa", "city": "Addis", "format": "in_person",
			"category_slug": nil, "categories": []string{}, "is_free": true, "published_at": now,
		})))
	}

	// 1. R1 (No overselling in open mode): 50 goroutines race for capacity=10.
	t.Run("R1_50_goroutines_race_for_10_seats", func(t *testing.T) {
		cap10 := int32(10)
		tt, err := catalogUC.CreateTicketType(ctx, staffID, evOpenID, app.CreateTicketTypeInput{
			Name: "Open Pass", Capacity: &cap10,
		})
		require.NoError(t, err)

		const n = 50
		var wg sync.WaitGroup
		start := make(chan struct{})
		var confirmed atomic.Int32
		var soldOut atomic.Int32

		for i := range n {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				uid := uuid.Must(uuid.NewV7()).String()
				<-start
				res, rErr := regUC.Register(ctx, uid, evOpenID, app.CreateRegistrationInput{
					TicketTypeID:   tt.ID,
					IdempotencyKey: fmt.Sprintf("r1-%d", idx),
					CorrelationID:  "corr-r1",
					TokenName:      fmt.Sprintf("User %d", idx),
				})
				if rErr == nil {
					require.Equal(t, domain.RegConfirmed, res.Registration.Status)
					require.NotNil(t, res.Ticket)
					confirmed.Add(1)
				} else {
					var ce *domain.ConflictError
					require.ErrorAs(t, rErr, &ce)
					require.Equal(t, "sold_out", ce.Code)
					soldOut.Add(1)
				}
			}(i)
		}
		close(start)
		wg.Wait()

		require.Equal(t, int32(10), confirmed.Load())
		require.Equal(t, int32(40), soldOut.Load())

		var soldCount, regCount, ticketCount int
		require.NoError(t, pool.QueryRow(ctx, `SELECT sold_count FROM ticket_types WHERE id = $1`, tt.ID).Scan(&soldCount))
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM registrations WHERE event_id = $1 AND status = 'confirmed'`, evOpenID).Scan(&regCount))
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM tickets WHERE event_id = $1 AND status = 'valid'`, evOpenID).Scan(&ticketCount))
		require.Equal(t, 10, soldCount)
		require.Equal(t, 10, regCount)
		require.Equal(t, 10, ticketCount)
	})

	// 2. R1 (Multi-tier event_capacity race): 20 goroutines across 2 unlimited tiers share event_capacity=5.
	t.Run("R1_multi_tier_event_capacity_cap", func(t *testing.T) {
		evCap := int32(5)
		_, err := catalogUC.PutRegistrationSettings(ctx, staffID, evMultiCapID, "open", &evCap, false)
		require.NoError(t, err)
		t1, err := catalogUC.CreateTicketType(ctx, staffID, evMultiCapID, app.CreateTicketTypeInput{Name: "Track A"})
		require.NoError(t, err)
		t2, err := catalogUC.CreateTicketType(ctx, staffID, evMultiCapID, app.CreateTicketTypeInput{Name: "Track B"})
		require.NoError(t, err)

		const n = 20
		var wg sync.WaitGroup
		start := make(chan struct{})
		var confirmed atomic.Int32
		for i := range n {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				uid := uuid.Must(uuid.NewV7()).String()
				tier := t1.ID
				if idx%2 == 1 {
					tier = t2.ID
				}
				<-start
				_, rErr := regUC.Register(ctx, uid, evMultiCapID, app.CreateRegistrationInput{
					TicketTypeID:   tier,
					IdempotencyKey: fmt.Sprintf("evcap-%d", idx),
					CorrelationID:  "corr-evcap",
					TokenName:      "Participant",
				})
				if rErr == nil {
					confirmed.Add(1)
				}
			}(i)
		}
		close(start)
		wg.Wait()
		require.Equal(t, int32(5), confirmed.Load())

		var sumSold int
		require.NoError(t, pool.QueryRow(ctx, `SELECT COALESCE(SUM(sold_count), 0) FROM ticket_types WHERE event_id = $1`, evMultiCapID).Scan(&sumSold))
		require.Equal(t, 5, sumSold)
	})

	// 3. R2 Idempotency-Key + One Active Registration per User + Approval Race + Cancellation + CSV Injection.
	t.Run("R2_active_uniqueness_approval_race_cancel_and_csv", func(t *testing.T) {
		cap5 := int32(5)
		_, err := catalogUC.PutRegistrationSettings(ctx, staffID, evApprovalID, "approval", nil, true)
		require.NoError(t, err)
		qs, err := catalogUC.PutRegistrationQuestions(ctx, staffID, evApprovalID, []domain.QuestionInput{
			{Label: "Motivation", QuestionType: "short_text", Required: true},
		})
		require.NoError(t, err)
		ttApp, err := catalogUC.CreateTicketType(ctx, staffID, evApprovalID, app.CreateTicketTypeInput{
			Name: "Applicant Seat", Capacity: &cap5,
		})
		require.NoError(t, err)

		// 3a. R2: 10 concurrent retries with the same Idempotency-Key produce 1 registration.
		userR2 := uuid.Must(uuid.NewV7()).String()
		var wgR2 sync.WaitGroup
		startR2 := make(chan struct{})
		regIDs := make([]string, 10)
		for i := range 10 {
			wgR2.Add(1)
			go func(idx int) {
				defer wgR2.Done()
				<-startR2
				res, rErr := regUC.Register(ctx, userR2, evApprovalID, app.CreateRegistrationInput{
					TicketTypeID:   ttApp.ID,
					Answers:        []domain.AnswerInput{{QuestionID: qs[0].ID, Value: "=HYPERLINK(\"http://bad\")"}},
					IdempotencyKey: "same-key-r2",
					TokenName:      "+EvilHolder",
				})
				if rErr == nil {
					regIDs[idx] = res.Registration.ID
				} else {
					var ce *domain.ConflictError
					require.ErrorAs(t, rErr, &ce)
					require.Contains(t, []string{"idempotency_in_progress"}, ce.Code)
				}
			}(i)
		}
		close(startR2)
		wgR2.Wait()

		firstID := ""
		for _, id := range regIDs {
			if id != "" {
				if firstID == "" {
					firstID = id
				}
				require.Equal(t, firstID, id)
			}
		}
		require.NotEmpty(t, firstID)

		// Retry after completion replays exact ID; different payload -> 409 idempotency_mismatch.
		rep, err := regUC.Register(ctx, userR2, evApprovalID, app.CreateRegistrationInput{
			TicketTypeID:   ttApp.ID,
			Answers:        []domain.AnswerInput{{QuestionID: qs[0].ID, Value: "=HYPERLINK(\"http://bad\")"}},
			IdempotencyKey: "same-key-r2",
			TokenName:      "+EvilHolder",
		})
		require.NoError(t, err)
		require.True(t, rep.Replayed)
		require.Equal(t, firstID, rep.Registration.ID)

		_, err = regUC.Register(ctx, userR2, evApprovalID, app.CreateRegistrationInput{
			TicketTypeID:   ttApp.ID,
			Answers:        []domain.AnswerInput{{QuestionID: qs[0].ID, Value: "different"}},
			IdempotencyKey: "same-key-r2",
			TokenName:      "+EvilHolder",
		})
		var mmErr *domain.ConflictError
		require.ErrorAs(t, err, &mmErr)
		require.Equal(t, "idempotency_mismatch", mmErr.Code)

		// Replacing registration questions after answers exist returns conflict (FK protection), not 500.
		_, err = catalogUC.PutRegistrationQuestions(ctx, staffID, evApprovalID, []domain.QuestionInput{
			{Label: "Changed", QuestionType: "short_text", Required: false},
		})
		var qErr *domain.ConflictError
		require.ErrorAs(t, err, &qErr)
		require.Equal(t, "questions_in_use", qErr.Code)

		// 3b. One active registration per user: 10 concurrent submits with distinct Idempotency-Keys succeed once.
		userDup := uuid.Must(uuid.NewV7()).String()
		var wgDup sync.WaitGroup
		startDup := make(chan struct{})
		var okDup atomic.Int32
		var dupRej atomic.Int32
		for i := range 10 {
			wgDup.Add(1)
			go func(idx int) {
				defer wgDup.Done()
				<-startDup
				_, rErr := regUC.Register(ctx, userDup, evApprovalID, app.CreateRegistrationInput{
					TicketTypeID:   ttApp.ID,
					Answers:        []domain.AnswerInput{{QuestionID: qs[0].ID, Value: "Build distributed systems"}},
					IdempotencyKey: fmt.Sprintf("distinct-key-%d", idx),
					TokenName:      "Dup Tester",
				})
				if rErr == nil {
					okDup.Add(1)
				} else {
					var ce *domain.ConflictError
					require.ErrorAs(t, rErr, &ce)
					require.Equal(t, "already_registered", ce.Code)
					dupRej.Add(1)
				}
			}(i)
		}
		close(startDup)
		wgDup.Wait()
		require.Equal(t, int32(1), okDup.Load())
		require.Equal(t, int32(9), dupRej.Load())

		// 3c. Approval race: submit 18 more applicants (20 total submitted) and race 20 approvals for cap=5.
		applicantIDs := make([]string, 0, 20)
		rows, _, _, err := regUC.ListEventRegistrations(ctx, staffID, evApprovalID, nil, nil, nil, "", 50)
		require.NoError(t, err)
		for _, r := range rows {
			applicantIDs = append(applicantIDs, r.Registration.ID)
		}
		for i := range 18 {
			uid := uuid.Must(uuid.NewV7()).String()
			res, rErr := regUC.Register(ctx, uid, evApprovalID, app.CreateRegistrationInput{
				TicketTypeID:   ttApp.ID,
				Answers:        []domain.AnswerInput{{QuestionID: qs[0].ID, Value: "Apply"}},
				IdempotencyKey: fmt.Sprintf("app-seed-%d", i),
				TokenName:      fmt.Sprintf("Applicant %d", i),
			})
			require.NoError(t, rErr)
			applicantIDs = append(applicantIDs, res.Registration.ID)
		}
		require.Len(t, applicantIDs, 20)

		var wgApp sync.WaitGroup
		startApp := make(chan struct{})
		var approved atomic.Int32
		var appSoldOut atomic.Int32
		for _, rid := range applicantIDs {
			wgApp.Add(1)
			go func(regID string) {
				defer wgApp.Done()
				<-startApp
				_, _, dErr := regUC.BulkDecide(ctx, staffID, evApprovalID, "approve", []string{regID}, "corr-app-race")
				if dErr == nil {
					approved.Add(1)
				} else {
					var ce *domain.ConflictError
					require.ErrorAs(t, dErr, &ce)
					require.Equal(t, "sold_out", ce.Code)
					appSoldOut.Add(1)
				}
			}(rid)
		}
		close(startApp)
		wgApp.Wait()

		require.Equal(t, int32(5), approved.Load())
		require.Equal(t, int32(15), appSoldOut.Load())

		var soldAfterApp int
		require.NoError(t, pool.QueryRow(ctx, `SELECT sold_count FROM ticket_types WHERE id = $1`, ttApp.ID).Scan(&soldAfterApp))
		require.Equal(t, 5, soldAfterApp)

		// 3d. Self-cancellation on a confirmed registration releases sold_count and voids ticket.
		confirmedList, _, _, err := regUC.ListEventRegistrations(ctx, staffID, evApprovalID, ptrStatus(domain.RegConfirmed), nil, nil, "", 10)
		require.NoError(t, err)
		require.Len(t, confirmedList, 5)
		victim := confirmedList[0].Registration
		require.NoError(t, regUC.CancelMyRegistration(ctx, victim.UserID, victim.ID, "corr-cancel"))

		var soldAfterCancel int
		var tkStatus string
		require.NoError(t, pool.QueryRow(ctx, `SELECT sold_count FROM ticket_types WHERE id = $1`, ttApp.ID).Scan(&soldAfterCancel))
		require.NoError(t, pool.QueryRow(ctx, `SELECT status FROM tickets WHERE registration_id = $1`, victim.ID).Scan(&tkStatus))
		require.Equal(t, 4, soldAfterCancel)
		require.Equal(t, "cancelled", tkStatus)

		// User can re-register cleanly after cancellation.
		reReg, err := regUC.Register(ctx, victim.UserID, evApprovalID, app.CreateRegistrationInput{
			TicketTypeID:   ttApp.ID,
			Answers:        []domain.AnswerInput{{QuestionID: qs[0].ID, Value: "Second try"}},
			IdempotencyKey: "re-reg-1",
			TokenName:      "Back Again",
		})
		require.NoError(t, err)
		require.Equal(t, domain.RegSubmitted, reReg.Registration.Status)

		// 3e. CSV export formula neutralization + outbox persistence verification.
		streamFn, err := regUC.PrepareEventRegistrationsExport(ctx, staffID, evApprovalID, nil, nil)
		require.NoError(t, err)
		var buf bytes.Buffer
		require.NoError(t, streamFn(&buf))
		records, err := csv.NewReader(strings.NewReader(buf.String())).ReadAll()
		require.NoError(t, err)
		foundEvil := false
		for _, rec := range records[1:] {
			if rec[0] == firstID {
				foundEvil = true
				require.Equal(t, "'+EvilHolder", rec[1])
				require.Equal(t, `'=HYPERLINK("http://bad")`, rec[9])
			}
		}
		require.True(t, foundEvil)

		var outboxCount int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM outbox_events WHERE event_type LIKE 'ticketing.%'`).Scan(&outboxCount))
		require.Greater(t, outboxCount, 20)
	})

}

func ptrStatus(s domain.RegistrationStatus) *domain.RegistrationStatus {
	return &s
}

func mustEvent(t *testing.T, eventType, subject string, payload any) events.Envelope {
	t.Helper()
	raw, err := json.Marshal(payload)
	require.NoError(t, err)
	return events.Envelope{
		ID:            uuid.Must(uuid.NewV7()).String(),
		Type:          eventType,
		Source:        "core-test",
		Time:          time.Now().UTC(),
		Subject:       subject,
		SchemaVersion: 1,
		CorrelationID: "corr-test",
		Data:          raw,
	}
}
