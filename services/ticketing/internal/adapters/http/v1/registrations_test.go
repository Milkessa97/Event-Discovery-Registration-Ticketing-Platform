package v1_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/csv"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	ticketingv1 "event-platform/gen/openapi/ticketing/v1"
	"event-platform/libs/authn"
	"event-platform/libs/httpx"
	"event-platform/libs/idempotency"
	"event-platform/libs/logging"
	httpv1 "event-platform/services/ticketing/internal/adapters/http/v1"
	"event-platform/services/ticketing/internal/app"
	"event-platform/services/ticketing/internal/domain"
)

type httpRegMemRepo struct {
	*httpMemRepo
	regs    map[string]domain.Registration
	answers map[string][]domain.RegistrationAnswer
	tickets map[string]domain.Ticket
	idem    map[string]httpIdemEntry
}

type httpIdemEntry struct {
	op     string
	hash   string
	status int
	body   json.RawMessage
}

func newHTTPRegMemRepo() *httpRegMemRepo {
	return &httpRegMemRepo{
		httpMemRepo: newHTTPMemRepo(),
		regs:        make(map[string]domain.Registration),
		answers:     make(map[string][]domain.RegistrationAnswer),
		tickets:     make(map[string]domain.Ticket),
		idem:        make(map[string]httpIdemEntry),
	}
}

func (m *httpRegMemRepo) RunRegistrationTx(ctx context.Context, fn func(context.Context, app.RegistrationRepo) error) error {
	return fn(ctx, m)
}

func (m *httpRegMemRepo) LockEventRMForUpdate(ctx context.Context, eventID string) (domain.EventRM, error) {
	return m.GetEventRMByID(ctx, eventID)
}

func (m *httpRegMemRepo) GetUserDisplayNameRM(_ context.Context, _ string) (string, error) {
	return "HTTP Attendee", nil
}

func (m *httpRegMemRepo) GetTicketTypeByIDForUpdate(_ context.Context, id string) (domain.TicketType, error) {
	tt, ok := m.ticketTypes[id]
	if !ok {
		return domain.TicketType{}, domain.ErrNotFound
	}
	return tt, nil
}

func (m *httpRegMemRepo) SumEventCommittedSeats(_ context.Context, eventID string) (int64, error) {
	var total int64
	for _, tt := range m.ticketTypes {
		if tt.EventID == eventID {
			total += int64(tt.SoldCount + tt.HeldCount)
		}
	}
	return total, nil
}

func (m *httpRegMemRepo) ReserveTicketTypeSeat(_ context.Context, ttID, eventID string, now time.Time) (domain.TicketType, error) {
	tt, ok := m.ticketTypes[ttID]
	if !ok || tt.EventID != eventID {
		return domain.TicketType{}, domain.ErrNotFound
	}
	if tt.Capacity != nil && tt.SoldCount+tt.HeldCount+1 > *tt.Capacity {
		return domain.TicketType{}, &domain.ConflictError{Code: "sold_out", Message: "sold out"}
	}
	tt.SoldCount++
	tt.UpdatedAt = now
	m.ticketTypes[ttID] = tt
	return tt, nil
}

func (m *httpRegMemRepo) ReleaseTicketTypeSeat(_ context.Context, ttID string, now time.Time) (bool, error) {
	tt, ok := m.ticketTypes[ttID]
	if !ok || tt.SoldCount <= 0 {
		return false, nil
	}
	tt.SoldCount--
	tt.UpdatedAt = now
	m.ticketTypes[ttID] = tt
	return true, nil
}

func (m *httpRegMemRepo) InsertRegistration(_ context.Context, reg domain.Registration) (domain.Registration, error) {
	m.regs[reg.ID] = reg
	return reg, nil
}

func (m *httpRegMemRepo) GetRegistrationByID(_ context.Context, id string) (domain.Registration, error) {
	r, ok := m.regs[id]
	if !ok {
		return domain.Registration{}, domain.ErrNotFound
	}
	return r, nil
}

func (m *httpRegMemRepo) GetRegistrationByIDForUpdate(ctx context.Context, id string) (domain.Registration, error) {
	return m.GetRegistrationByID(ctx, id)
}

func (m *httpRegMemRepo) UpdateRegistrationDecision(_ context.Context, id string, st domain.RegistrationStatus, by string, at time.Time) (domain.Registration, error) {
	r := m.regs[id]
	r.Status = st
	r.DecidedBy = &by
	r.DecidedAt = &at
	r.UpdatedAt = at
	m.regs[id] = r
	return r, nil
}

func (m *httpRegMemRepo) CancelRegistration(_ context.Context, id string, at time.Time) (domain.Registration, error) {
	r := m.regs[id]
	r.Status = domain.RegCancelled
	r.CancelledAt = &at
	r.UpdatedAt = at
	m.regs[id] = r
	return r, nil
}

func (m *httpRegMemRepo) InsertRegistrationAnswers(_ context.Context, ans []domain.RegistrationAnswer) error {
	for _, a := range ans {
		m.answers[a.RegistrationID] = append(m.answers[a.RegistrationID], a)
	}
	return nil
}

func (m *httpRegMemRepo) ListRegistrationAnswersByRegistrationID(_ context.Context, regID string) ([]domain.RegistrationAnswer, error) {
	return m.answers[regID], nil
}

func (m *httpRegMemRepo) ListRegistrationAnswersByRegistrationIDs(_ context.Context, regIDs []string) (map[string][]domain.RegistrationAnswer, error) {
	out := make(map[string][]domain.RegistrationAnswer)
	for _, id := range regIDs {
		out[id] = m.answers[id]
	}
	return out, nil
}

func (m *httpRegMemRepo) ListMyRegistrations(_ context.Context, userID string, _ *string, _ *time.Time, _ string, _ int) ([]domain.Registration, error) {
	var out []domain.Registration
	for _, r := range m.regs {
		if r.UserID == userID {
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *httpRegMemRepo) ListEventRegistrations(_ context.Context, eventID string, _ *domain.RegistrationStatus, _ *string, _ *time.Time, _ string, _ int) ([]domain.Registration, error) {
	var out []domain.Registration
	for _, r := range m.regs {
		if r.EventID == eventID {
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *httpRegMemRepo) ListEventRegistrationsForExport(_ context.Context, eventID string, _ *domain.RegistrationStatus, _ *string) ([]domain.ExportRegistrationRow, error) {
	var out []domain.ExportRegistrationRow
	for _, r := range m.regs {
		if r.EventID != eventID {
			continue
		}
		out = append(out, domain.ExportRegistrationRow{
			RegistrationID: r.ID,
			EventID:        r.EventID,
			TicketTypeID:   r.TicketTypeID,
			TicketTypeName: m.ticketTypes[r.TicketTypeID].Name,
			UserID:         r.UserID,
			HolderName:     r.HolderName,
			Status:         r.Status,
			CreatedAt:      r.CreatedAt,
		})
	}
	return out, nil
}

func (m *httpRegMemRepo) InsertTicket(_ context.Context, tk domain.Ticket) (domain.Ticket, error) {
	m.tickets[tk.ID] = tk
	r := m.regs[tk.RegistrationID]
	r.TicketID = &tk.ID
	m.regs[tk.RegistrationID] = r
	return tk, nil
}

func (m *httpRegMemRepo) GetTicketByID(_ context.Context, id string) (domain.Ticket, error) {
	tk, ok := m.tickets[id]
	if !ok {
		return domain.Ticket{}, domain.ErrNotFound
	}
	return tk, nil
}

func (m *httpRegMemRepo) GetTicketByRegistrationIDForUpdate(_ context.Context, regID string) (domain.Ticket, error) {
	for _, tk := range m.tickets {
		if tk.RegistrationID == regID {
			return tk, nil
		}
	}
	return domain.Ticket{}, domain.ErrNotFound
}

func (m *httpRegMemRepo) CancelTicketByRegistrationID(_ context.Context, regID string, at time.Time) (bool, error) {
	for id, tk := range m.tickets {
		if tk.RegistrationID == regID {
			tk.Status = domain.TicketCancelled
			tk.CancelledAt = &at
			m.tickets[id] = tk
			return true, nil
		}
	}
	return false, nil
}

func (m *httpRegMemRepo) ListMyTickets(_ context.Context, userID string, _ *time.Time, _ string, _ int) ([]domain.Ticket, error) {
	var out []domain.Ticket
	for _, tk := range m.tickets {
		if tk.UserID == userID {
			out = append(out, tk)
		}
	}
	return out, nil
}

func (m *httpRegMemRepo) ListTicketsByRegistrationIDs(_ context.Context, regIDs []string) (map[string]domain.Ticket, error) {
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

func (m *httpRegMemRepo) BeginIdempotency(_ context.Context, scope, key, op, hash string) (app.IdempotencyClaim, error) {
	k := scope + "|" + key
	if existing, ok := m.idem[k]; ok {
		if existing.op != op || existing.hash != hash {
			return app.IdempotencyClaim{}, idempotency.ErrRequestMismatch
		}
		return app.IdempotencyClaim{
			Outcome:        idempotency.OutcomeReplay,
			ResponseStatus: existing.status,
			ResponseBody:   existing.body,
		}, nil
	}
	m.idem[k] = httpIdemEntry{op: op, hash: hash}
	return app.IdempotencyClaim{Outcome: idempotency.OutcomeAcquired}, nil
}

func (m *httpRegMemRepo) CompleteIdempotency(_ context.Context, scope, key string, status int, body json.RawMessage) error {
	k := scope + "|" + key
	entry := m.idem[k]
	entry.status = status
	entry.body = body
	m.idem[k] = entry
	return nil
}

func (m *httpRegMemRepo) InsertOutbox(_ context.Context, _ app.OutboxMessage) error {
	return nil
}

func TestTicketingHandler_RegistrationsIdempotencyCSVAndHolderPrivacy(t *testing.T) {
	gin.SetMode(gin.TestMode)
	logger := logging.NewWithWriter(io.Discard, "ticketing-test", "error")

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	verifier := authn.NewStaticVerifier(authn.DefaultIssuer, authn.DefaultAudience, map[string]ed25519.PublicKey{"test-k1": pub})

	repo := newHTTPRegMemRepo()
	orgID := "11111111-1111-7111-8111-111111111111"
	eventID := "22222222-2222-7222-8222-222222222222"
	tierID := "33333333-3333-7333-8333-333333333333"
	staffID := "44444444-4444-7444-8444-444444444444"
	buyerID := "55555555-5555-7555-8555-555555555555"
	outsiderID := "66666666-6666-7666-8666-666666666666"
	now := time.Now().UTC()
	capTen := int32(10)

	repo.members[orgID+":"+staffID] = domain.OrganizationMemberRM{OrganizationID: orgID, UserID: staffID, Role: domain.RoleStaff}
	repo.events[eventID] = domain.EventRM{EventID: eventID, OrganizationID: orgID, Slug: "eth-dev", Title: "Eth Dev", Status: domain.EventPublished, StartsAt: now.Add(time.Hour), EndsAt: now.Add(2 * time.Hour), Timezone: "Africa/Addis_Ababa"}
	repo.ticketTypes[tierID] = domain.TicketType{ID: tierID, EventID: eventID, Name: "Free Pass", Capacity: &capTen}

	staffTok := signTestJWT(t, priv, staffID)
	buyerTok := signTestJWT(t, priv, buyerID)
	outsiderTok := signTestJWT(t, priv, outsiderID)

	cfg := app.CatalogConfig{AllowPaidTickets: false}
	catalogUC := app.NewCatalogUseCase(repo.httpMemRepo, repo.httpMemRepo, cfg)
	regsUC := app.NewRegistrationUseCase(repo, repo, nil, cfg)
	router := gin.New()
	router.Use(httpx.CorrelationID())
	ticketingv1.RegisterHandlersWithOptions(router, httpv1.NewTicketingHandler(catalogUC, regsUC, nil, logger), ticketingv1.GinServerOptions{
		Middlewares:  []ticketingv1.MiddlewareFunc{ticketingv1.MiddlewareFunc(authn.OptionalAuth(verifier))},
		ErrorHandler: httpx.ParamErrorHandler(),
	})

	// 1. Missing Idempotency-Key -> 400
	wMissingKey := httptest.NewRecorder()
	reqMissing := httptest.NewRequest(http.MethodPost, "/v1/events/"+eventID+"/registrations", strings.NewReader(`{"ticket_type_id":"`+tierID+`"}`))
	reqMissing.Header.Set("Content-Type", "application/json")
	reqMissing.Header.Set("Authorization", "Bearer "+buyerTok)
	router.ServeHTTP(wMissingKey, reqMissing)
	require.Equal(t, http.StatusBadRequest, wMissingKey.Code)

	// 2. Open registration with formula-injected holder name creates registration + ticket, and replays identically
	reqBody := `{"ticket_type_id":"` + tierID + `","holder_name":"=SUM(A1)"}`
	w1 := httptest.NewRecorder()
	r1 := httptest.NewRequest(http.MethodPost, "/v1/events/"+eventID+"/registrations", strings.NewReader(reqBody))
	r1.Header.Set("Content-Type", "application/json")
	r1.Header.Set("Authorization", "Bearer "+buyerTok)
	r1.Header.Set("Idempotency-Key", "idem-http-1")
	router.ServeHTTP(w1, r1)
	require.Equal(t, http.StatusCreated, w1.Code)
	require.Equal(t, "no-store", w1.Header().Get("Cache-Control"))

	var resp1 ticketingv1.CreateRegistrationResponse
	require.NoError(t, json.Unmarshal(w1.Body.Bytes(), &resp1))
	require.Equal(t, ticketingv1.RegistrationStatusConfirmed, resp1.Registration.Status)
	require.NotNil(t, resp1.Ticket)

	wReplay := httptest.NewRecorder()
	rReplay := httptest.NewRequest(http.MethodPost, "/v1/events/"+eventID+"/registrations", strings.NewReader(reqBody))
	rReplay.Header.Set("Content-Type", "application/json")
	rReplay.Header.Set("Authorization", "Bearer "+buyerTok)
	rReplay.Header.Set("Idempotency-Key", "idem-http-1")
	router.ServeHTTP(wReplay, rReplay)
	require.Equal(t, http.StatusCreated, wReplay.Code)
	var respReplay ticketingv1.CreateRegistrationResponse
	require.NoError(t, json.Unmarshal(wReplay.Body.Bytes(), &respReplay))
	require.Equal(t, resp1.Registration.Id, respReplay.Registration.Id)
	require.Equal(t, resp1.Ticket.Id, respReplay.Ticket.Id)

	// 3. Different payload on same Idempotency-Key -> 409
	wMismatch := httptest.NewRecorder()
	rMismatch := httptest.NewRequest(http.MethodPost, "/v1/events/"+eventID+"/registrations", strings.NewReader(`{"ticket_type_id":"`+tierID+`","holder_name":"Other"}`))
	rMismatch.Header.Set("Content-Type", "application/json")
	rMismatch.Header.Set("Authorization", "Bearer "+buyerTok)
	rMismatch.Header.Set("Idempotency-Key", "idem-http-1")
	router.ServeHTTP(wMismatch, rMismatch)
	require.Equal(t, http.StatusConflict, wMismatch.Code)

	// 4. Non-holder cannot read ticket (403)
	wTicket403 := httptest.NewRecorder()
	rTicket403 := httptest.NewRequest(http.MethodGet, "/v1/tickets/"+resp1.Ticket.Id.String(), nil)
	rTicket403.Header.Set("Authorization", "Bearer "+outsiderTok)
	router.ServeHTTP(wTicket403, rTicket403)
	require.Equal(t, http.StatusForbidden, wTicket403.Code)

	// 5. Export CSV rejects non-staff (403) and sanitizes formula cells for staff (200)
	wExport403 := httptest.NewRecorder()
	rExport403 := httptest.NewRequest(http.MethodGet, "/v1/events/"+eventID+"/registrations/export", nil)
	rExport403.Header.Set("Authorization", "Bearer "+buyerTok)
	router.ServeHTTP(wExport403, rExport403)
	require.Equal(t, http.StatusForbidden, wExport403.Code)

	wExport := httptest.NewRecorder()
	rExport := httptest.NewRequest(http.MethodGet, "/v1/events/"+eventID+"/registrations/export", nil)
	rExport.Header.Set("Authorization", "Bearer "+staffTok)
	router.ServeHTTP(wExport, rExport)
	require.Equal(t, http.StatusOK, wExport.Code)
	require.Contains(t, wExport.Header().Get("Content-Type"), "text/csv")
	require.Equal(t, "no-store", wExport.Header().Get("Cache-Control"))
	records, err := csv.NewReader(strings.NewReader(wExport.Body.String())).ReadAll()
	require.NoError(t, err)
	require.Len(t, records, 2)
	require.Equal(t, "'=SUM(A1)", records[1][1])

	// 6. Malformed JSON does not leak internal Go type/struct names.
	wBadJSON := httptest.NewRecorder()
	rBadJSON := httptest.NewRequest(http.MethodPost, "/v1/events/"+eventID+"/registrations", strings.NewReader(`{"ticket_type_id":123}`))
	rBadJSON.Header.Set("Content-Type", "application/json")
	rBadJSON.Header.Set("Authorization", "Bearer "+buyerTok)
	rBadJSON.Header.Set("Idempotency-Key", "idem-bad-json")
	router.ServeHTTP(wBadJSON, rBadJSON)
	require.Equal(t, http.StatusBadRequest, wBadJSON.Code)
	require.Contains(t, wBadJSON.Body.String(), "Request body could not be parsed")
	require.NotContains(t, wBadJSON.Body.String(), "Go struct")

	// 7. Staff read of draft event ticket-types uses Cache-Control: no-store.
	draftEv := repo.events[eventID]
	draftEv.Status = domain.EventDraft
	repo.events[eventID] = draftEv
	wDraft := httptest.NewRecorder()
	rDraft := httptest.NewRequest(http.MethodGet, "/v1/events/"+eventID+"/ticket-types", nil)
	rDraft.Header.Set("Authorization", "Bearer "+staffTok)
	router.ServeHTTP(wDraft, rDraft)
	require.Equal(t, http.StatusOK, wDraft.Code)
	require.Equal(t, "no-store", wDraft.Header().Get("Cache-Control"))
}

type fixedDenyLimiter struct{}

func (fixedDenyLimiter) Allow(context.Context, string, string, int, time.Duration) (bool, time.Duration, error) {
	return false, 30 * time.Second, nil
}

func TestTicketingHandler_RateLimitAndCORS(t *testing.T) {
	gin.SetMode(gin.TestMode)
	logger := logging.NewWithWriter(io.Discard, "ticketing-test", "error")

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	verifier := authn.NewStaticVerifier(authn.DefaultIssuer, authn.DefaultAudience, map[string]ed25519.PublicKey{"test-k1": pub})

	repo := newHTTPRegMemRepo()
	eventID := "22222222-2222-7222-8222-222222222222"
	tierID := "33333333-3333-7333-8333-333333333333"
	buyerID := "55555555-5555-7555-8555-555555555555"
	buyerTok := signTestJWT(t, priv, buyerID)

	cfg := app.CatalogConfig{
		AllowPaidTickets:  false,
		Limiter:           fixedDenyLimiter{},
		RegisterUserLimit: 1,
	}
	catalogUC := app.NewCatalogUseCase(repo.httpMemRepo, repo.httpMemRepo, cfg)
	regsUC := app.NewRegistrationUseCase(repo, repo, nil, cfg)

	router := gin.New()
	router.Use(httpx.CorrelationID())
	router.Use(httpx.CORS([]string{"http://localhost:3000"}))
	ticketingv1.RegisterHandlersWithOptions(router, httpv1.NewTicketingHandler(catalogUC, regsUC, nil, logger), ticketingv1.GinServerOptions{
		Middlewares:  []ticketingv1.MiddlewareFunc{ticketingv1.MiddlewareFunc(authn.OptionalAuth(verifier))},
		ErrorHandler: httpx.ParamErrorHandler(),
	})

	// 1. Disallowed CORS preflight returns 403.
	wBadCORS := httptest.NewRecorder()
	rBadCORS := httptest.NewRequest(http.MethodOptions, "/v1/events/"+eventID+"/registrations", nil)
	rBadCORS.Header.Set("Origin", "https://evil.example")
	router.ServeHTTP(wBadCORS, rBadCORS)
	require.Equal(t, http.StatusForbidden, wBadCORS.Code)

	// 2. Allowed CORS preflight returns 204 with Idempotency-Key allowed.
	wOKCORS := httptest.NewRecorder()
	rOKCORS := httptest.NewRequest(http.MethodOptions, "/v1/events/"+eventID+"/registrations", nil)
	rOKCORS.Header.Set("Origin", "http://localhost:3000")
	router.ServeHTTP(wOKCORS, rOKCORS)
	require.Equal(t, http.StatusNoContent, wOKCORS.Code)
	require.Contains(t, wOKCORS.Header().Get("Access-Control-Allow-Headers"), "Idempotency-Key")

	// 3. Rate-limited registration returns 429 rate_limited + Retry-After + CORS header.
	wRL := httptest.NewRecorder()
	rRL := httptest.NewRequest(http.MethodPost, "/v1/events/"+eventID+"/registrations", strings.NewReader(`{"ticket_type_id":"`+tierID+`"}`))
	rRL.Header.Set("Origin", "http://localhost:3000")
	rRL.Header.Set("Content-Type", "application/json")
	rRL.Header.Set("Authorization", "Bearer "+buyerTok)
	rRL.Header.Set("Idempotency-Key", "idem-rl-1")
	router.ServeHTTP(wRL, rRL)
	require.Equal(t, http.StatusTooManyRequests, wRL.Code)
	require.Equal(t, "30", wRL.Header().Get("Retry-After"))
	require.Equal(t, "http://localhost:3000", wRL.Header().Get("Access-Control-Allow-Origin"))
	require.Contains(t, wRL.Body.String(), `"type":"rate_limited"`)
}
