package app_test

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"event-platform/libs/idempotency"
	"event-platform/services/ticketing/internal/app"
	"event-platform/services/ticketing/internal/domain"
)

type memRegStore struct {
	events       map[string]domain.EventRM
	members      map[string]domain.OrganizationMemberRM
	users        map[string]string
	tiers        map[string]domain.TicketType
	settings     map[string]domain.RegistrationSettings
	questions    map[string][]domain.RegistrationQuestion
	regs         map[string]domain.Registration
	answers      map[string][]domain.RegistrationAnswer
	tickets      map[string]domain.Ticket
	idem         map[string]idemEntry
	outbox       []app.OutboxMessage
}

type idemEntry struct {
	op     string
	hash   string
	status int
	body   json.RawMessage
}

func newMemRegStore() *memRegStore {
	return &memRegStore{
		events:    make(map[string]domain.EventRM),
		members:   make(map[string]domain.OrganizationMemberRM),
		users:     make(map[string]string),
		tiers:     make(map[string]domain.TicketType),
		settings:  make(map[string]domain.RegistrationSettings),
		questions: make(map[string][]domain.RegistrationQuestion),
		regs:      make(map[string]domain.Registration),
		answers:   make(map[string][]domain.RegistrationAnswer),
		tickets:   make(map[string]domain.Ticket),
		idem:      make(map[string]idemEntry),
	}
}

func (m *memRegStore) RunRegistrationTx(ctx context.Context, fn func(context.Context, app.RegistrationRepo) error) error {
	return fn(ctx, m)
}

func (m *memRegStore) GetOrganizationMemberRM(_ context.Context, orgID, userID string) (domain.OrganizationMemberRM, error) {
	v, ok := m.members[orgID+":"+userID]
	if !ok {
		return domain.OrganizationMemberRM{}, domain.ErrNotFound
	}
	return v, nil
}

func (m *memRegStore) GetEventRMByID(_ context.Context, eventID string) (domain.EventRM, error) {
	v, ok := m.events[eventID]
	if !ok {
		return domain.EventRM{}, domain.ErrNotFound
	}
	return v, nil
}

func (m *memRegStore) LockEventRMForUpdate(ctx context.Context, eventID string) (domain.EventRM, error) {
	return m.GetEventRMByID(ctx, eventID)
}

func (m *memRegStore) GetUserDisplayNameRM(_ context.Context, userID string) (string, error) {
	return m.users[userID], nil
}

func (m *memRegStore) GetTicketTypeByIDForUpdate(_ context.Context, ticketTypeID string) (domain.TicketType, error) {
	v, ok := m.tiers[ticketTypeID]
	if !ok {
		return domain.TicketType{}, domain.ErrNotFound
	}
	return v, nil
}

func (m *memRegStore) SumEventCommittedSeats(_ context.Context, eventID string) (int64, error) {
	var sum int64
	for _, tt := range m.tiers {
		if tt.EventID == eventID {
			sum += int64(tt.SoldCount + tt.HeldCount)
		}
	}
	return sum, nil
}

func (m *memRegStore) ReserveTicketTypeSeat(_ context.Context, ticketTypeID, eventID string, now time.Time) (domain.TicketType, error) {
	tt, ok := m.tiers[ticketTypeID]
	if !ok || tt.EventID != eventID {
		return domain.TicketType{}, domain.ErrNotFound
	}
	if tt.Capacity != nil && tt.SoldCount+tt.HeldCount+1 > *tt.Capacity {
		return domain.TicketType{}, &domain.ConflictError{Code: "sold_out", Message: "sold out"}
	}
	tt.SoldCount++
	tt.UpdatedAt = now
	m.tiers[ticketTypeID] = tt
	return tt, nil
}

func (m *memRegStore) ReleaseTicketTypeSeat(_ context.Context, ticketTypeID string, now time.Time) (bool, error) {
	tt, ok := m.tiers[ticketTypeID]
	if !ok || tt.SoldCount <= 0 {
		return false, nil
	}
	tt.SoldCount--
	tt.UpdatedAt = now
	m.tiers[ticketTypeID] = tt
	return true, nil
}

func (m *memRegStore) GetRegistrationSettings(_ context.Context, eventID string) (domain.RegistrationSettings, error) {
	s, ok := m.settings[eventID]
	if !ok {
		return domain.RegistrationSettings{}, domain.ErrNotFound
	}
	return s, nil
}

func (m *memRegStore) ListRegistrationQuestions(_ context.Context, eventID string) ([]domain.RegistrationQuestion, error) {
	return m.questions[eventID], nil
}

func (m *memRegStore) InsertRegistration(_ context.Context, reg domain.Registration) (domain.Registration, error) {
	for _, existing := range m.regs {
		if existing.EventID == reg.EventID && existing.UserID == reg.UserID &&
			(existing.Status == domain.RegSubmitted || existing.Status == domain.RegConfirmed || existing.Status == domain.RegWaitlisted) {
			return domain.Registration{}, &domain.ConflictError{Code: "already_registered", Message: "duplicate"}
		}
	}
	m.regs[reg.ID] = reg
	return reg, nil
}

func (m *memRegStore) GetRegistrationByID(_ context.Context, regID string) (domain.Registration, error) {
	r, ok := m.regs[regID]
	if !ok {
		return domain.Registration{}, domain.ErrNotFound
	}
	return r, nil
}

func (m *memRegStore) GetRegistrationByIDForUpdate(ctx context.Context, regID string) (domain.Registration, error) {
	return m.GetRegistrationByID(ctx, regID)
}

func (m *memRegStore) UpdateRegistrationDecision(_ context.Context, regID string, status domain.RegistrationStatus, decidedBy string, decidedAt time.Time) (domain.Registration, error) {
	r, ok := m.regs[regID]
	if !ok {
		return domain.Registration{}, domain.ErrNotFound
	}
	r.Status = status
	r.DecidedBy = &decidedBy
	r.DecidedAt = &decidedAt
	r.UpdatedAt = decidedAt
	m.regs[regID] = r
	return r, nil
}

func (m *memRegStore) CancelRegistration(_ context.Context, regID string, cancelledAt time.Time) (domain.Registration, error) {
	r, ok := m.regs[regID]
	if !ok {
		return domain.Registration{}, domain.ErrNotFound
	}
	r.Status = domain.RegCancelled
	r.CancelledAt = &cancelledAt
	r.UpdatedAt = cancelledAt
	m.regs[regID] = r
	return r, nil
}

func (m *memRegStore) InsertRegistrationAnswers(_ context.Context, answers []domain.RegistrationAnswer) error {
	for _, a := range answers {
		m.answers[a.RegistrationID] = append(m.answers[a.RegistrationID], a)
	}
	return nil
}

func (m *memRegStore) ListRegistrationAnswersByRegistrationID(_ context.Context, regID string) ([]domain.RegistrationAnswer, error) {
	return m.answers[regID], nil
}

func (m *memRegStore) ListRegistrationAnswersByRegistrationIDs(_ context.Context, regIDs []string) (map[string][]domain.RegistrationAnswer, error) {
	out := make(map[string][]domain.RegistrationAnswer)
	for _, id := range regIDs {
		out[id] = m.answers[id]
	}
	return out, nil
}

func (m *memRegStore) ListMyRegistrations(_ context.Context, userID string, eventID *string, _ *time.Time, _ string, _ int) ([]domain.Registration, error) {
	var out []domain.Registration
	for _, r := range m.regs {
		if r.UserID == userID && (eventID == nil || r.EventID == *eventID) {
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *memRegStore) ListEventRegistrations(_ context.Context, eventID string, status *domain.RegistrationStatus, _ *string, _ *time.Time, _ string, _ int) ([]domain.Registration, error) {
	var out []domain.Registration
	for _, r := range m.regs {
		if r.EventID == eventID && (status == nil || r.Status == *status) {
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *memRegStore) ListEventRegistrationsForExport(_ context.Context, eventID string, _ *domain.RegistrationStatus, _ *string) ([]domain.ExportRegistrationRow, error) {
	var out []domain.ExportRegistrationRow
	for _, r := range m.regs {
		if r.EventID != eventID {
			continue
		}
		var tkStatus *domain.TicketStatus
		if r.TicketID != nil {
			if tk, ok := m.tickets[*r.TicketID]; ok {
				st := tk.Status
				tkStatus = &st
			}
		}
		out = append(out, domain.ExportRegistrationRow{
			RegistrationID: r.ID,
			EventID:        r.EventID,
			TicketTypeID:   r.TicketTypeID,
			TicketTypeName: m.tiers[r.TicketTypeID].Name,
			UserID:         r.UserID,
			HolderName:     r.HolderName,
			Status:         r.Status,
			TicketID:       r.TicketID,
			TicketStatus:   tkStatus,
			CreatedAt:      r.CreatedAt,
		})
	}
	return out, nil
}

func (m *memRegStore) InsertTicket(_ context.Context, tk domain.Ticket) (domain.Ticket, error) {
	m.tickets[tk.ID] = tk
	r := m.regs[tk.RegistrationID]
	r.TicketID = &tk.ID
	m.regs[tk.RegistrationID] = r
	return tk, nil
}

func (m *memRegStore) GetTicketByID(_ context.Context, ticketID string) (domain.Ticket, error) {
	tk, ok := m.tickets[ticketID]
	if !ok {
		return domain.Ticket{}, domain.ErrNotFound
	}
	return tk, nil
}

func (m *memRegStore) GetTicketByRegistrationIDForUpdate(_ context.Context, regID string) (domain.Ticket, error) {
	for _, tk := range m.tickets {
		if tk.RegistrationID == regID {
			return tk, nil
		}
	}
	return domain.Ticket{}, domain.ErrNotFound
}

func (m *memRegStore) CancelTicketByRegistrationID(_ context.Context, regID string, cancelledAt time.Time) (bool, error) {
	for id, tk := range m.tickets {
		if tk.RegistrationID == regID && tk.Status == domain.TicketValid {
			tk.Status = domain.TicketCancelled
			tk.CancelledAt = &cancelledAt
			m.tickets[id] = tk
			return true, nil
		}
	}
	return false, nil
}

func (m *memRegStore) ListMyTickets(_ context.Context, userID string, _ *time.Time, _ string, _ int) ([]domain.Ticket, error) {
	var out []domain.Ticket
	for _, tk := range m.tickets {
		if tk.UserID == userID {
			out = append(out, tk)
		}
	}
	return out, nil
}

func (m *memRegStore) ListTicketsByRegistrationIDs(_ context.Context, regIDs []string) (map[string]domain.Ticket, error) {
	set := make(map[string]struct{}, len(regIDs))
	for _, id := range regIDs {
		set[id] = struct{}{}
	}
	out := make(map[string]domain.Ticket)
	for _, tk := range m.tickets {
		if _, ok := set[tk.RegistrationID]; ok {
			out[tk.RegistrationID] = tk
		}
	}
	return out, nil
}

func (m *memRegStore) BeginIdempotency(_ context.Context, scope, key, op, reqHash string) (app.IdempotencyClaim, error) {
	k := scope + "|" + key
	if existing, ok := m.idem[k]; ok {
		if existing.op != op || existing.hash != reqHash {
			return app.IdempotencyClaim{}, idempotency.ErrRequestMismatch
		}
		return app.IdempotencyClaim{
			Outcome:        idempotency.OutcomeReplay,
			ResponseStatus: existing.status,
			ResponseBody:   existing.body,
		}, nil
	}
	m.idem[k] = idemEntry{op: op, hash: reqHash}
	return app.IdempotencyClaim{Outcome: idempotency.OutcomeAcquired}, nil
}

func (m *memRegStore) CompleteIdempotency(_ context.Context, scope, key string, status int, body json.RawMessage) error {
	k := scope + "|" + key
	entry := m.idem[k]
	entry.status = status
	entry.body = body
	m.idem[k] = entry
	return nil
}

func (m *memRegStore) InsertOutbox(_ context.Context, msg app.OutboxMessage) error {
	m.outbox = append(m.outbox, msg)
	return nil
}

func TestRegistrationUseCase_OpenApprovalCancelRBACAndCSV(t *testing.T) {
	ctx := context.Background()
	st := newMemRegStore()
	uc := app.NewRegistrationUseCase(st, st, nil, app.CatalogConfig{AllowPaidTickets: false})
	now := time.Now().UTC()

	orgID := "11111111-1111-7111-8111-111111111111"
	staffID := "22222222-2222-7222-8222-222222222222"
	attendeeID := "33333333-3333-7333-8333-333333333333"
	outsiderID := "44444444-4444-7444-8444-444444444444"
	eventOpenID := "55555555-5555-7555-8555-555555555555"
	eventAppID := "66666666-6666-7666-8666-666666666666"
	tierOpenID := "77777777-7777-7777-8777-777777777777"
	tierAppID := "88888888-8888-7888-8888-888888888888"
	qID := "99999999-9999-7999-8999-999999999999"

	capOne := int32(2)
	st.members[orgID+":"+staffID] = domain.OrganizationMemberRM{OrganizationID: orgID, UserID: staffID, Role: domain.RoleStaff}
	st.users[attendeeID] = "Meron Tadesse"
	st.events[eventOpenID] = domain.EventRM{EventID: eventOpenID, OrganizationID: orgID, Slug: "open", Title: "Open Conf", Status: domain.EventPublished, StartsAt: now.Add(time.Hour), EndsAt: now.Add(2 * time.Hour), Timezone: "Africa/Addis_Ababa"}
	st.events[eventAppID] = domain.EventRM{EventID: eventAppID, OrganizationID: orgID, Slug: "app", Title: "Bootcamp", Status: domain.EventPublished, StartsAt: now.Add(time.Hour), EndsAt: now.Add(2 * time.Hour), Timezone: "Africa/Addis_Ababa"}
	st.tiers[tierOpenID] = domain.TicketType{ID: tierOpenID, EventID: eventOpenID, Name: "General", Price: domain.Money{AmountMinor: 0, Currency: "ETB"}, Capacity: &capOne}
	st.tiers[tierAppID] = domain.TicketType{ID: tierAppID, EventID: eventAppID, Name: "Seat", Price: domain.Money{AmountMinor: 0, Currency: "ETB"}, Capacity: &capOne}
	st.settings[eventAppID] = domain.RegistrationSettings{EventID: eventAppID, Mode: domain.ModeApproval}
	st.questions[eventAppID] = []domain.RegistrationQuestion{{ID: qID, EventID: eventAppID, Position: 0, Label: "Github", QuestionType: domain.QuestionShortText, Required: true}}

	// 1. Open mode instant confirmation + ticket + idempotent replay
	res, err := uc.Register(ctx, attendeeID, eventOpenID, app.CreateRegistrationInput{
		TicketTypeID:   tierOpenID,
		IdempotencyKey: "k-open-1",
		CorrelationID:  "corr-1",
	})
	require.NoError(t, err)
	require.Equal(t, domain.RegConfirmed, res.Registration.Status)
	require.NotNil(t, res.Ticket)
	require.Equal(t, int32(1), st.tiers[tierOpenID].SoldCount)

	replay, err := uc.Register(ctx, attendeeID, eventOpenID, app.CreateRegistrationInput{
		TicketTypeID:   tierOpenID,
		IdempotencyKey: "k-open-1",
	})
	require.NoError(t, err)
	require.True(t, replay.Replayed)
	require.Equal(t, res.Registration.ID, replay.Registration.ID)
	require.Equal(t, res.Ticket.ID, replay.Ticket.ID)

	// Outsider cannot view ticket or registration (REG-7)
	_, err = uc.GetTicket(ctx, outsiderID, res.Ticket.ID)
	require.ErrorIs(t, err, domain.ErrForbidden)
	_, err = uc.GetRegistration(ctx, outsiderID, res.Registration.ID)
	require.ErrorIs(t, err, domain.ErrForbidden)

	// Registrant cancels -> releases seat and voids ticket
	require.NoError(t, uc.CancelMyRegistration(ctx, attendeeID, res.Registration.ID, "corr-cancel"))
	require.Equal(t, int32(0), st.tiers[tierOpenID].SoldCount)
	require.Equal(t, domain.TicketCancelled, st.tickets[res.Ticket.ID].Status)

	// 2. Approval mode with formula-like answer -> submitted (no seat taken) -> bulk approve -> CSV sanitized
	holderInjection := "=cmd|calc"
	appRes, err := uc.Register(ctx, attendeeID, eventAppID, app.CreateRegistrationInput{
		TicketTypeID:   tierAppID,
		HolderName:     &holderInjection,
		Answers:        []domain.AnswerInput{{QuestionID: qID, Value: "+malicious"}},
		IdempotencyKey: "k-app-1",
	})
	require.NoError(t, err)
	require.Equal(t, domain.RegSubmitted, appRes.Registration.Status)
	require.Nil(t, appRes.Ticket)
	require.Equal(t, int32(0), st.tiers[tierAppID].SoldCount)

	// Non-staff bulk decide / export rejected (403)
	_, _, err = uc.BulkDecide(ctx, outsiderID, eventAppID, "approve", []string{appRes.Registration.ID}, "corr")
	require.ErrorIs(t, err, domain.ErrForbidden)
	_, err = uc.PrepareEventRegistrationsExport(ctx, outsiderID, eventAppID, nil, nil)
	require.ErrorIs(t, err, domain.ErrForbidden)

	// Cancelled event blocks approvals (prevents issuing tickets for cancelled events), while published succeeds
	cancelledEv := st.events[eventAppID]
	cancelledEv.Status = domain.EventCancelled
	st.events[eventAppID] = cancelledEv
	_, _, err = uc.BulkDecide(ctx, staffID, eventAppID, "approve", []string{appRes.Registration.ID}, "corr-cancel-approve")
	var ce *domain.ConflictError
	require.ErrorAs(t, err, &ce)
	require.Equal(t, "event_not_published", ce.Code)
	cancelledEv.Status = domain.EventPublished
	st.events[eventAppID] = cancelledEv

	// Staff bulk approve -> confirms & issues ticket
	regs, tks, err := uc.BulkDecide(ctx, staffID, eventAppID, "approve", []string{appRes.Registration.ID}, "corr-approve")
	require.NoError(t, err)
	require.Len(t, regs, 1)
	require.Equal(t, domain.RegConfirmed, regs[0].Status)
	require.Len(t, tks, 1)
	require.Equal(t, int32(1), st.tiers[tierAppID].SoldCount)

	// CSV stream neutralizes formula trigger prefixes
	writeFn, err := uc.PrepareEventRegistrationsExport(ctx, staffID, eventAppID, nil, nil)
	require.NoError(t, err)
	var buf bytes.Buffer
	require.NoError(t, writeFn(&buf))
	records, err := csv.NewReader(strings.NewReader(buf.String())).ReadAll()
	require.NoError(t, err)
	require.Len(t, records, 2)
	require.Equal(t, "'=cmd|calc", records[1][1])
	require.Equal(t, "'+malicious", records[1][9])
}

type stubRegLimiter struct {
	counts map[string]int
	err    error
}

func (s *stubRegLimiter) Allow(_ context.Context, route, subject string, limit int, window time.Duration) (bool, time.Duration, error) {
	if s.err != nil {
		return false, 0, s.err
	}
	if s.counts == nil {
		s.counts = make(map[string]int)
	}
	k := route + ":" + subject
	s.counts[k]++
	if s.counts[k] > limit {
		return false, window, nil
	}
	return true, 0, nil
}

func TestRegistrationUseCase_RateLimitAndFailOpen(t *testing.T) {
	ctx := context.Background()
	st := newMemRegStore()
	eventID := "11111111-1111-7111-8111-111111111111"
	orgID := "22222222-2222-7222-8222-222222222222"
	tierID := "33333333-3333-7333-8333-333333333333"
	userA := "44444444-4444-7444-8444-444444444444"
	userB := "55555555-5555-7555-8555-555555555555"

	now := time.Now().UTC()
	st.events[eventID] = domain.EventRM{EventID: eventID, OrganizationID: orgID, Status: domain.EventPublished, StartsAt: now.Add(time.Hour), EndsAt: now.Add(2 * time.Hour)}
	st.tiers[tierID] = domain.TicketType{ID: tierID, EventID: eventID, Name: "Free"}

	limiter := &stubRegLimiter{}
	uc := app.NewRegistrationUseCase(st, st, nil, app.CatalogConfig{
		Limiter:            limiter,
		RegisterUserLimit:  1,
		RegisterUserWindow: 45 * time.Second,
	})

	_, err := uc.Register(ctx, userA, eventID, app.CreateRegistrationInput{TicketTypeID: tierID, IdempotencyKey: "k-a1"})
	require.NoError(t, err)

	_, err = uc.Register(ctx, userA, eventID, app.CreateRegistrationInput{TicketTypeID: tierID, IdempotencyKey: "k-a2"})
	var rlErr *domain.RateLimitError
	require.ErrorAs(t, err, &rlErr)
	require.Equal(t, 45*time.Second, rlErr.RetryAfter)

	// Separate user is unaffected by userA's quota.
	_, err = uc.Register(ctx, userB, eventID, app.CreateRegistrationInput{TicketTypeID: tierID, IdempotencyKey: "k-b1"})
	require.NoError(t, err)

	// Transient Redis failure fails open cleanly.
	limiter.err = errors.New("redis unavailable")
	st2 := newMemRegStore()
	st2.events[eventID] = st.events[eventID]
	st2.tiers[tierID] = st.tiers[tierID]
	failOpenUC := app.NewRegistrationUseCase(st2, st2, nil, app.CatalogConfig{Limiter: limiter, RegisterUserLimit: 1})
	_, err = failOpenUC.Register(ctx, userA, eventID, app.CreateRegistrationInput{TicketTypeID: tierID, IdempotencyKey: "k-a3"})
	require.NoError(t, err)
}
