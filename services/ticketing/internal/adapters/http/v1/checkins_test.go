package v1_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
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
	"event-platform/libs/logging"
	httpv1 "event-platform/services/ticketing/internal/adapters/http/v1"
	"event-platform/services/ticketing/internal/adapters/qr"
	"event-platform/services/ticketing/internal/app"
	"event-platform/services/ticketing/internal/domain"
)

type httpCheckInMemRepo struct {
	*httpRegMemRepo
	keys      map[string]domain.QRSigningKey
	conflicts []domain.CheckInConflict
}

func newHTTPCheckInMemRepo() *httpCheckInMemRepo {
	return &httpCheckInMemRepo{
		httpRegMemRepo: newHTTPRegMemRepo(),
		keys:           make(map[string]domain.QRSigningKey),
	}
}

func (m *httpCheckInMemRepo) RunCheckInTx(ctx context.Context, fn func(context.Context, app.CheckInRepo) error) error {
	return fn(ctx, m)
}

func (m *httpCheckInMemRepo) HasAnyCheckInRole(_ context.Context, userID string) (bool, error) {
	for _, member := range m.members {
		if member.UserID == userID && domain.HasMinRole(member.Role, domain.RoleCheckin) {
			return true, nil
		}
	}
	return false, nil
}

func (m *httpCheckInMemRepo) UpsertQRSigningKey(_ context.Context, key domain.QRSigningKey) (domain.QRSigningKey, error) {
	m.keys[key.KeyID] = key
	return key, nil
}

func (m *httpCheckInMemRepo) ListQRSigningKeys(_ context.Context) ([]domain.QRSigningKey, error) {
	out := make([]domain.QRSigningKey, 0, len(m.keys))
	for _, k := range m.keys {
		out = append(out, k)
	}
	return out, nil
}

func (m *httpCheckInMemRepo) ListOfflineManifestTickets(_ context.Context, eventID string) ([]domain.ManifestTicket, error) {
	var out []domain.ManifestTicket
	for _, tk := range m.tickets {
		if tk.EventID != eventID {
			continue
		}
		out = append(out, domain.ManifestTicket{
			ID:             tk.ID,
			RegistrationID: tk.RegistrationID,
			TicketTypeID:   tk.TicketTypeID,
			TicketTypeName: m.ticketTypes[tk.TicketTypeID].Name,
			HolderName:     tk.HolderName,
			Status:         tk.Status,
			CheckedInAt:    tk.CheckedInAt,
			UpdatedAt:      tk.UpdatedAt,
		})
	}
	return out, nil
}

func (m *httpCheckInMemRepo) CheckInTicketOnline(_ context.Context, ticketID, eventID string, at time.Time, byUserID, deviceID string) (domain.Ticket, error) {
	tk, ok := m.tickets[ticketID]
	if !ok || tk.EventID != eventID || tk.Status != domain.TicketValid || tk.CheckedInAt != nil {
		return domain.Ticket{}, domain.ErrNotFound
	}
	utc := at.UTC()
	tk.Status = domain.TicketUsed
	tk.CheckedInAt = &utc
	tk.CheckedInBy = &byUserID
	tk.CheckinDeviceID = &deviceID
	tk.UpdatedAt = utc
	m.tickets[ticketID] = tk
	return tk, nil
}

func (m *httpCheckInMemRepo) GetTicketByIDForUpdate(_ context.Context, ticketID string) (domain.Ticket, error) {
	tk, ok := m.tickets[ticketID]
	if !ok {
		return domain.Ticket{}, domain.ErrNotFound
	}
	return tk, nil
}

func (m *httpCheckInMemRepo) ReplaceEarlierCheckIn(_ context.Context, ticketID, eventID string, newAt time.Time, byUserID, deviceID string, now time.Time) (domain.Ticket, error) {
	tk, ok := m.tickets[ticketID]
	if !ok || tk.EventID != eventID || tk.CheckedInAt == nil || !newAt.Before(*tk.CheckedInAt) {
		return domain.Ticket{}, domain.ErrConflict
	}
	utc := newAt.UTC()
	tk.CheckedInAt = &utc
	tk.CheckedInBy = &byUserID
	tk.CheckinDeviceID = &deviceID
	tk.UpdatedAt = now.UTC()
	m.tickets[ticketID] = tk
	return tk, nil
}

func (m *httpCheckInMemRepo) InsertCheckInConflict(_ context.Context, conflict domain.CheckInConflict) error {
	m.conflicts = append(m.conflicts, conflict)
	return nil
}

func TestTicketingHandler_CheckInsQRManifestRBACAndETag(t *testing.T) {
	gin.SetMode(gin.TestMode)
	logger := logging.NewWithWriter(io.Discard, "ticketing-test", "error")

	jwtPub, jwtPriv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	verifier := authn.NewStaticVerifier(authn.DefaultIssuer, authn.DefaultAudience, map[string]ed25519.PublicKey{"test-k1": jwtPub})

	qrSvc, err := qr.NewService("qr-k1", "", true)
	require.NoError(t, err)

	repo := newHTTPCheckInMemRepo()
	_, err = repo.UpsertQRSigningKey(context.Background(), domain.QRSigningKey{
		KeyID:        qrSvc.KeyID(),
		PublicKeyB64: qrSvc.PublicKeyB64(),
		Algorithm:    "Ed25519",
		Active:       true,
		CreatedAt:    time.Now().UTC(),
	})
	require.NoError(t, err)

	orgID := "11111111-1111-7111-8111-111111111111"
	eventID := "22222222-2222-7222-8222-222222222222"
	otherEventID := "99999999-9999-7999-8999-999999999999"
	tierID := "33333333-3333-7333-8333-333333333333"
	doorID := "44444444-4444-7444-8444-444444444444"
	buyerID := "55555555-5555-7555-8555-555555555555"
	now := time.Now().UTC()
	capTen := int32(10)

	repo.members[orgID+":"+doorID] = domain.OrganizationMemberRM{OrganizationID: orgID, UserID: doorID, Role: domain.RoleCheckin}
	staffID := "77777777-7777-7777-8777-777777777777"
	repo.members[orgID+":"+staffID] = domain.OrganizationMemberRM{OrganizationID: orgID, UserID: staffID, Role: domain.RoleStaff}
	repo.events[eventID] = domain.EventRM{EventID: eventID, OrganizationID: orgID, Slug: "eth-dev", Title: "Eth Dev", Status: domain.EventPublished, StartsAt: now.Add(time.Hour), EndsAt: now.Add(2 * time.Hour), Timezone: "Africa/Addis_Ababa"}
	repo.events[otherEventID] = domain.EventRM{EventID: otherEventID, OrganizationID: orgID, Slug: "other", Title: "Other", Status: domain.EventPublished, StartsAt: now.Add(time.Hour), EndsAt: now.Add(2 * time.Hour), Timezone: "Africa/Addis_Ababa"}
	repo.ticketTypes[tierID] = domain.TicketType{ID: tierID, EventID: eventID, Name: "General", Capacity: &capTen}

	doorTok := signTestJWT(t, jwtPriv, doorID)
	staffTok := signTestJWT(t, jwtPriv, staffID)
	buyerTok := signTestJWT(t, jwtPriv, buyerID)

	cfg := app.CatalogConfig{AllowPaidTickets: false}
	catalogUC := app.NewCatalogUseCase(repo.httpMemRepo, repo.httpMemRepo, cfg)
	regsUC := app.NewRegistrationUseCase(repo.httpRegMemRepo, repo.httpRegMemRepo, qrSvc, cfg)
	checkInUC := app.NewCheckInUseCase(repo, repo, qrSvc)

	router := gin.New()
	router.Use(httpx.CorrelationID())
	ticketingv1.RegisterHandlersWithOptions(router, httpv1.NewTicketingHandler(catalogUC, regsUC, checkInUC, logger), ticketingv1.GinServerOptions{
		Middlewares:  []ticketingv1.MiddlewareFunc{ticketingv1.MiddlewareFunc(authn.OptionalAuth(verifier))},
		ErrorHandler: httpx.ParamErrorHandler(),
	})

	// 1. Register attendee to mint a real signed qr_token.
	wReg := httptest.NewRecorder()
	rReg := httptest.NewRequest(http.MethodPost, "/v1/events/"+eventID+"/registrations", strings.NewReader(`{"ticket_type_id":"`+tierID+`","holder_name":"Hanna"}`))
	rReg.Header.Set("Content-Type", "application/json")
	rReg.Header.Set("Authorization", "Bearer "+buyerTok)
	rReg.Header.Set("Idempotency-Key", "idem-qr-1")
	router.ServeHTTP(wReg, rReg)
	require.Equal(t, http.StatusCreated, wReg.Code)
	var regResp ticketingv1.CreateRegistrationResponse
	require.NoError(t, json.Unmarshal(wReg.Body.Bytes(), &regResp))
	require.NotNil(t, regResp.Ticket)
	require.NotEmpty(t, regResp.Ticket.QrToken)

	// 2. Non-checkin attendee gets 403 on /v1/checkin/keys and manifest.
	wKeys403 := httptest.NewRecorder()
	rKeys403 := httptest.NewRequest(http.MethodGet, "/v1/checkin/keys", nil)
	rKeys403.Header.Set("Authorization", "Bearer "+buyerTok)
	router.ServeHTTP(wKeys403, rKeys403)
	require.Equal(t, http.StatusForbidden, wKeys403.Code)

	// 3. Check-in staff gets /v1/checkin/keys with ETag & 304 support.
	wKeys := httptest.NewRecorder()
	rKeys := httptest.NewRequest(http.MethodGet, "/v1/checkin/keys", nil)
	rKeys.Header.Set("Authorization", "Bearer "+doorTok)
	router.ServeHTTP(wKeys, rKeys)
	require.Equal(t, http.StatusOK, wKeys.Code)
	var keyResp ticketingv1.QRKeyListResponse
	require.NoError(t, json.Unmarshal(wKeys.Body.Bytes(), &keyResp))
	require.Len(t, keyResp.Keys, 1)
	require.Equal(t, "qr-k1", keyResp.Keys[0].KeyId)

	wKeys304 := httptest.NewRecorder()
	rKeys304 := httptest.NewRequest(http.MethodGet, "/v1/checkin/keys", nil)
	rKeys304.Header.Set("Authorization", "Bearer "+doorTok)
	rKeys304.Header.Set("If-None-Match", wKeys.Header().Get("ETag"))
	router.ServeHTTP(wKeys304, rKeys304)
	require.Equal(t, http.StatusNotModified, wKeys304.Code)

	// 4. Signed offline manifest verifies with Ed25519 public key and supports 304.
	wMan := httptest.NewRecorder()
	rMan := httptest.NewRequest(http.MethodGet, "/v1/events/"+eventID+"/checkin/manifest", nil)
	rMan.Header.Set("Authorization", "Bearer "+doorTok)
	router.ServeHTTP(wMan, rMan)
	require.Equal(t, http.StatusOK, wMan.Code)
	var manResp ticketingv1.CheckInManifestResponse
	require.NoError(t, json.Unmarshal(wMan.Body.Bytes(), &manResp))
	require.Len(t, manResp.Tickets, 1)
	require.NotEmpty(t, manResp.Signature)

	pubBytes, err := base64.StdEncoding.DecodeString(keyResp.Keys[0].PublicKeyB64)
	require.NoError(t, err)
	canonicalMan, err := json.Marshal(struct {
		EventID     string                       `json:"event_id"`
		EventStatus string                       `json:"event_status"`
		Tickets     []ticketingv1.ManifestTicket `json:"tickets"`
	}{
		EventID:     manResp.EventId.String(),
		EventStatus: manResp.EventStatus,
		Tickets:     manResp.Tickets,
	})
	require.NoError(t, err)
	sigBytes, err := base64.RawURLEncoding.DecodeString(manResp.Signature)
	require.NoError(t, err)
	require.Len(t, pubBytes, ed25519.PublicKeySize)
	require.Len(t, sigBytes, ed25519.SignatureSize)
	require.True(t, ed25519.Verify(ed25519.PublicKey(pubBytes), canonicalMan, sigBytes), "HTTP manifest payload signature must verify directly")

	// Staff event registration list must redact attendee qr_token (holder-only credential).
	wOrgRegs := httptest.NewRecorder()
	rOrgRegs := httptest.NewRequest(http.MethodGet, "/v1/events/"+eventID+"/registrations", nil)
	rOrgRegs.Header.Set("Authorization", "Bearer "+staffTok)
	router.ServeHTTP(wOrgRegs, rOrgRegs)
	require.Equal(t, http.StatusOK, wOrgRegs.Code)
	var orgRegList ticketingv1.EventRegistrationListResponse
	require.NoError(t, json.Unmarshal(wOrgRegs.Body.Bytes(), &orgRegList))
	require.Len(t, orgRegList.Items, 1)
	require.NotNil(t, orgRegList.Items[0].Ticket)
	require.Empty(t, orgRegList.Items[0].Ticket.QrToken, "organizer list must never expose attendee qr_token")

	// 5. Wrong event scan rejected (409); tampered token rejected (422); valid online scan succeeds (200); repeat scan -> 409.
	wWrong := httptest.NewRecorder()
	rWrong := httptest.NewRequest(http.MethodPost, "/v1/events/"+otherEventID+"/checkins", strings.NewReader(`{"qr_token":"`+regResp.Ticket.QrToken+`"}`))
	rWrong.Header.Set("Content-Type", "application/json")
	rWrong.Header.Set("Authorization", "Bearer "+doorTok)
	router.ServeHTTP(wWrong, rWrong)
	require.Equal(t, http.StatusConflict, wWrong.Code)

	wTamper := httptest.NewRecorder()
	rTamper := httptest.NewRequest(http.MethodPost, "/v1/events/"+eventID+"/checkins", strings.NewReader(`{"qr_token":"tampered.token"}`))
	rTamper.Header.Set("Content-Type", "application/json")
	rTamper.Header.Set("Authorization", "Bearer "+doorTok)
	router.ServeHTTP(wTamper, rTamper)
	require.Equal(t, http.StatusUnprocessableEntity, wTamper.Code)

	wScan := httptest.NewRecorder()
	rScan := httptest.NewRequest(http.MethodPost, "/v1/events/"+eventID+"/checkins", strings.NewReader(`{"qr_token":"`+regResp.Ticket.QrToken+`","device_id":"gate-1"}`))
	rScan.Header.Set("Content-Type", "application/json")
	rScan.Header.Set("Authorization", "Bearer "+doorTok)
	router.ServeHTTP(wScan, rScan)
	require.Equal(t, http.StatusOK, wScan.Code)
	var scanResp ticketingv1.CheckInResultResponse
	require.NoError(t, json.Unmarshal(wScan.Body.Bytes(), &scanResp))
	require.Equal(t, ticketingv1.TicketStatusUsed, scanResp.Ticket.Status)
	require.NotNil(t, scanResp.Ticket.CheckedInAt)
	require.Empty(t, scanResp.Ticket.QrToken, "checkin response must not return attendee qr_token to scanner")

	wDup := httptest.NewRecorder()
	rDup := httptest.NewRequest(http.MethodPost, "/v1/events/"+eventID+"/checkins", strings.NewReader(`{"qr_token":"`+regResp.Ticket.QrToken+`","device_id":"gate-2"}`))
	rDup.Header.Set("Content-Type", "application/json")
	rDup.Header.Set("Authorization", "Bearer "+doorTok)
	router.ServeHTTP(wDup, rDup)
	require.Equal(t, http.StatusConflict, wDup.Code)
}
