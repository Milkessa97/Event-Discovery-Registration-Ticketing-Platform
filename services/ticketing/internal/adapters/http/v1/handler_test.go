package v1_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"

	ticketingv1 "event-platform/gen/openapi/ticketing/v1"
	"event-platform/libs/authn"
	"event-platform/libs/httpx"
	"event-platform/libs/logging"
	httpv1 "event-platform/services/ticketing/internal/adapters/http/v1"
	"event-platform/services/ticketing/internal/app"
	"event-platform/services/ticketing/internal/domain"
)

type httpMemRepo struct {
	orgs        map[string]domain.OrganizationRM
	members     map[string]domain.OrganizationMemberRM
	events      map[string]domain.EventRM
	ticketTypes map[string]domain.TicketType
	settings    map[string]domain.RegistrationSettings
	questions   map[string][]domain.RegistrationQuestion
}

func newHTTPMemRepo() *httpMemRepo {
	return &httpMemRepo{
		orgs:        make(map[string]domain.OrganizationRM),
		members:     make(map[string]domain.OrganizationMemberRM),
		events:      make(map[string]domain.EventRM),
		ticketTypes: make(map[string]domain.TicketType),
		settings:    make(map[string]domain.RegistrationSettings),
		questions:   make(map[string][]domain.RegistrationQuestion),
	}
}

func (m *httpMemRepo) RunInTx(ctx context.Context, fn func(context.Context, app.CatalogRepo) error) error {
	return fn(ctx, m)
}

func (m *httpMemRepo) GetOrganizationRMByID(_ context.Context, orgID string) (domain.OrganizationRM, error) {
	o, ok := m.orgs[orgID]
	if !ok {
		return domain.OrganizationRM{}, domain.ErrNotFound
	}
	return o, nil
}

func (m *httpMemRepo) GetOrganizationMemberRM(_ context.Context, orgID, userID string) (domain.OrganizationMemberRM, error) {
	mem, ok := m.members[orgID+":"+userID]
	if !ok {
		return domain.OrganizationMemberRM{}, domain.ErrNotFound
	}
	return mem, nil
}

func (m *httpMemRepo) GetEventRMByID(_ context.Context, eventID string) (domain.EventRM, error) {
	ev, ok := m.events[eventID]
	if !ok {
		return domain.EventRM{}, domain.ErrNotFound
	}
	return ev, nil
}

func (m *httpMemRepo) ListTicketTypesByEvent(_ context.Context, eventID string) ([]domain.TicketType, error) {
	var out []domain.TicketType
	for _, tt := range m.ticketTypes {
		if tt.EventID == eventID {
			out = append(out, tt)
		}
	}
	return out, nil
}

func (m *httpMemRepo) GetTicketTypeByIDForUpdate(_ context.Context, id string) (domain.TicketType, error) {
	tt, ok := m.ticketTypes[id]
	if !ok {
		return domain.TicketType{}, domain.ErrNotFound
	}
	return tt, nil
}

func (m *httpMemRepo) InsertTicketType(_ context.Context, tt domain.TicketType) (domain.TicketType, error) {
	m.ticketTypes[tt.ID] = tt
	return tt, nil
}

func (m *httpMemRepo) UpdateTicketType(_ context.Context, tt domain.TicketType) (domain.TicketType, error) {
	m.ticketTypes[tt.ID] = tt
	return tt, nil
}

func (m *httpMemRepo) DeleteTicketTypeIfUnused(_ context.Context, id string) (bool, error) {
	tt, ok := m.ticketTypes[id]
	if !ok || tt.SoldCount > 0 || tt.HeldCount > 0 {
		return false, nil
	}
	delete(m.ticketTypes, id)
	return true, nil
}

func (m *httpMemRepo) GetRegistrationSettings(_ context.Context, eventID string) (domain.RegistrationSettings, error) {
	s, ok := m.settings[eventID]
	if !ok {
		return domain.RegistrationSettings{}, domain.ErrNotFound
	}
	return s, nil
}

func (m *httpMemRepo) UpsertRegistrationSettings(_ context.Context, s domain.RegistrationSettings) (domain.RegistrationSettings, error) {
	m.settings[s.EventID] = s
	return s, nil
}

func (m *httpMemRepo) ListRegistrationQuestions(_ context.Context, eventID string) ([]domain.RegistrationQuestion, error) {
	return m.questions[eventID], nil
}

func (m *httpMemRepo) ReplaceRegistrationQuestions(_ context.Context, eventID string, qs []domain.RegistrationQuestion) ([]domain.RegistrationQuestion, error) {
	m.questions[eventID] = qs
	return qs, nil
}

func signTestJWT(t *testing.T, priv ed25519.PrivateKey, userID string) string {
	t.Helper()
	now := time.Now().UTC()
	claims := authn.Claims{
		Name: "Test User",
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    authn.DefaultIssuer,
			Subject:   userID,
			Audience:  jwt.ClaimStrings{authn.DefaultAudience},
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(15 * time.Minute)),
		},
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims)
	tok.Header["kid"] = "test-k1"
	signed, err := tok.SignedString(priv)
	require.NoError(t, err)
	return signed
}

func TestTicketingHandler_CatalogRBACEtagAndNoRawCountsLeak(t *testing.T) {
	gin.SetMode(gin.TestMode)
	logger := logging.NewWithWriter(io.Discard, "ticketing-test", "error")

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	verifier := authn.NewStaticVerifier(authn.DefaultIssuer, authn.DefaultAudience, map[string]ed25519.PublicKey{"test-k1": pub})

	repo := newHTTPMemRepo()
	orgID := "11111111-1111-7111-8111-111111111111"
	eventID := "22222222-2222-7222-8222-222222222222"
	staffID := "33333333-3333-7333-8333-333333333333"
	outsiderID := "44444444-4444-7444-8444-444444444444"
	now := time.Now().UTC()

	repo.orgs[orgID] = domain.OrganizationRM{OrganizationID: orgID, Slug: "astu", Name: "ASTU", UpdatedAt: now}
	repo.members[orgID+":"+staffID] = domain.OrganizationMemberRM{OrganizationID: orgID, UserID: staffID, Role: domain.RoleStaff, UpdatedAt: now}
	repo.events[eventID] = domain.EventRM{
		EventID: eventID, OrganizationID: orgID, Slug: "go-day", Title: "Go Day",
		Status: domain.EventPublished, StartsAt: now.Add(24 * time.Hour), EndsAt: now.Add(28 * time.Hour),
		Timezone: "Africa/Addis_Ababa", UpdatedAt: now,
	}

	staffTok := signTestJWT(t, priv, staffID)
	outsiderTok := signTestJWT(t, priv, outsiderID)

	catalogUC := app.NewCatalogUseCase(repo, repo, app.CatalogConfig{AllowPaidTickets: false})
	router := gin.New()
	router.Use(httpx.CorrelationID())
	ticketingv1.RegisterHandlersWithOptions(router, httpv1.NewTicketingHandler(catalogUC, nil, nil, logger), ticketingv1.GinServerOptions{
		Middlewares:  []ticketingv1.MiddlewareFunc{ticketingv1.MiddlewareFunc(authn.OptionalAuth(verifier))},
		ErrorHandler: httpx.ParamErrorHandler(),
	})

	// 1. Unauthenticated / non-member POST -> 401 / 403; staff POST -> 201.
	w401 := httptest.NewRecorder()
	router.ServeHTTP(w401, httptest.NewRequest(http.MethodPost, "/v1/events/"+eventID+"/ticket-types", strings.NewReader(`{"name":"VIP"}`)))
	require.Equal(t, http.StatusUnauthorized, w401.Code)

	w403 := httptest.NewRecorder()
	r403 := httptest.NewRequest(http.MethodPost, "/v1/events/"+eventID+"/ticket-types", strings.NewReader(`{"name":"Student","capacity":4}`))
	r403.Header.Set("Content-Type", "application/json")
	r403.Header.Set("Authorization", "Bearer "+outsiderTok)
	router.ServeHTTP(w403, r403)
	require.Equal(t, http.StatusForbidden, w403.Code)

	wCreate := httptest.NewRecorder()
	rCreate := httptest.NewRequest(http.MethodPost, "/v1/events/"+eventID+"/ticket-types", strings.NewReader(`{"name":"Student","capacity":4}`))
	rCreate.Header.Set("Content-Type", "application/json")
	rCreate.Header.Set("Authorization", "Bearer "+staffTok)
	router.ServeHTTP(wCreate, rCreate)
	require.Equal(t, http.StatusCreated, wCreate.Code)

	// 2. Public GET returns availability bucket ("few_left" for cap=4) without exposing raw counts, plus ETag / 304.
	wList := httptest.NewRecorder()
	router.ServeHTTP(wList, httptest.NewRequest(http.MethodGet, "/v1/events/"+eventID+"/ticket-types", nil))
	require.Equal(t, http.StatusOK, wList.Code)
	body := wList.Body.String()
	require.Contains(t, body, `"few_left"`)
	require.NotContains(t, body, `"capacity"`, "public ticket-types response must never leak raw capacity")
	require.NotContains(t, body, `"sold_count"`, "public ticket-types response must never leak raw sold_count")
	require.NotContains(t, body, `"held_count"`, "public ticket-types response must never leak raw held_count")

	etag := wList.Header().Get("ETag")
	require.NotEmpty(t, etag)
	w304 := httptest.NewRecorder()
	r304 := httptest.NewRequest(http.MethodGet, "/v1/events/"+eventID+"/ticket-types", nil)
	r304.Header.Set("If-None-Match", etag)
	router.ServeHTTP(w304, r304)
	require.Equal(t, http.StatusNotModified, w304.Code)

	// 3. Settings + questions update and public read.
	wSet := httptest.NewRecorder()
	rSet := httptest.NewRequest(http.MethodPut, "/v1/events/"+eventID+"/registration-settings", strings.NewReader(`{"mode":"approval","event_capacity":50,"waitlist_enabled":true}`))
	rSet.Header.Set("Content-Type", "application/json")
	rSet.Header.Set("Authorization", "Bearer "+staffTok)
	router.ServeHTTP(wSet, rSet)
	require.Equal(t, http.StatusOK, wSet.Code)

	wQ := httptest.NewRecorder()
	rQ := httptest.NewRequest(http.MethodPut, "/v1/events/"+eventID+"/registration-questions", strings.NewReader(`{"questions":[{"label":"Major","question_type":"single_choice","required":true,"options":["CSE","SE"]}]}`))
	rQ.Header.Set("Content-Type", "application/json")
	rQ.Header.Set("Authorization", "Bearer "+staffTok)
	router.ServeHTTP(wQ, rQ)
	require.Equal(t, http.StatusOK, wQ.Code)

	wQPub := httptest.NewRecorder()
	router.ServeHTTP(wQPub, httptest.NewRequest(http.MethodGet, "/v1/events/"+eventID+"/registration-questions", nil))
	require.Equal(t, http.StatusOK, wQPub.Code)
	var qResp ticketingv1.RegistrationQuestionListResponse
	require.NoError(t, json.Unmarshal(wQPub.Body.Bytes(), &qResp))
	require.Len(t, qResp.Items, 1)
	require.Equal(t, "Major", qResp.Items[0].Label)
}
