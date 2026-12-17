package v1_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	corev1 "event-platform/gen/openapi/core/v1"
	"event-platform/libs/authn"
	"event-platform/libs/httpx"
	authadapter "event-platform/services/core/internal/adapters/auth"
	httpv1 "event-platform/services/core/internal/adapters/http/v1"
	"event-platform/services/core/internal/app"
	"event-platform/services/core/internal/domain"
)

type testMemState struct {
	usersByID    map[string]domain.User
	usersByEmail map[string]string
	identities   map[string]string
	codes        []domain.EmailLoginCode
	refresh      map[string]domain.RefreshToken
	outbox       []app.OutboxEvent
}

type testMemRepo struct {
	st *testMemState
}

func newTestMemRepo() *testMemRepo {
	return &testMemRepo{
		st: &testMemState{
			usersByID:    make(map[string]domain.User),
			usersByEmail: make(map[string]string),
			identities:   make(map[string]string),
			refresh:      make(map[string]domain.RefreshToken),
		},
	}
}

func (m *testMemRepo) RunInTx(ctx context.Context, fn func(context.Context, app.AuthRepo) error) error {
	return fn(ctx, m)
}

func (m *testMemRepo) GetUserByID(_ context.Context, id string) (domain.User, error) {
	u, ok := m.st.usersByID[id]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return u, nil
}

func (m *testMemRepo) GetUserByEmail(_ context.Context, email string) (domain.User, error) {
	id, ok := m.st.usersByEmail[email]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return m.st.usersByID[id], nil
}

func (m *testMemRepo) GetUserByIdentity(_ context.Context, provider domain.AuthProvider, subject string) (domain.User, error) {
	id, ok := m.st.identities[string(provider)+":"+subject]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return m.st.usersByID[id], nil
}

func (m *testMemRepo) InsertUser(_ context.Context, user domain.User) (domain.User, error) {
	m.st.usersByID[user.ID] = user
	m.st.usersByEmail[user.Email] = user.ID
	return user, nil
}

func (m *testMemRepo) UpdateUserProfile(_ context.Context, userID, name string, city *string, language string, phone *string, updatedAt time.Time) (domain.User, error) {
	u, ok := m.st.usersByID[userID]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	u.Name = name
	u.City = city
	u.Language = language
	u.Phone = phone
	u.UpdatedAt = updatedAt
	m.st.usersByID[userID] = u
	return u, nil
}

func (m *testMemRepo) InsertAuthIdentity(_ context.Context, id domain.AuthIdentity) error {
	key := string(id.Provider) + ":" + id.ProviderSubject
	if _, exists := m.st.identities[key]; !exists {
		m.st.identities[key] = id.UserID
	}
	return nil
}

func (m *testMemRepo) InvalidateActiveLoginCodes(_ context.Context, email string, now time.Time) error {
	for i := range m.st.codes {
		if m.st.codes[i].Email == email && m.st.codes[i].ConsumedAt == nil {
			t := now
			m.st.codes[i].ConsumedAt = &t
		}
	}
	return nil
}

func (m *testMemRepo) InsertEmailLoginCode(_ context.Context, code domain.EmailLoginCode) error {
	m.st.codes = append(m.st.codes, code)
	return nil
}

func (m *testMemRepo) LockLatestActiveLoginCode(_ context.Context, email string) (domain.EmailLoginCode, error) {
	for i := len(m.st.codes) - 1; i >= 0; i-- {
		if m.st.codes[i].Email == email && m.st.codes[i].ConsumedAt == nil {
			return m.st.codes[i], nil
		}
	}
	return domain.EmailLoginCode{}, domain.ErrNotFound
}

func (m *testMemRepo) IncrementLoginCodeAttempts(_ context.Context, codeID string, exhaustedAt *time.Time) error {
	for i := range m.st.codes {
		if m.st.codes[i].ID == codeID {
			m.st.codes[i].Attempts++
			if exhaustedAt != nil {
				t := *exhaustedAt
				m.st.codes[i].ConsumedAt = &t
			}
			return nil
		}
	}
	return domain.ErrNotFound
}

func (m *testMemRepo) ConsumeLoginCode(_ context.Context, codeID string, now time.Time) (bool, error) {
	for i := range m.st.codes {
		if m.st.codes[i].ID == codeID && m.st.codes[i].ConsumedAt == nil {
			t := now
			m.st.codes[i].ConsumedAt = &t
			return true, nil
		}
	}
	return false, nil
}

func (m *testMemRepo) InsertRefreshToken(_ context.Context, rt domain.RefreshToken) error {
	m.st.refresh[rt.TokenHash] = rt
	return nil
}

func (m *testMemRepo) LockRefreshTokenByHash(_ context.Context, tokenHash string) (domain.RefreshToken, error) {
	rt, ok := m.st.refresh[tokenHash]
	if !ok {
		return domain.RefreshToken{}, domain.ErrNotFound
	}
	return rt, nil
}

func (m *testMemRepo) MarkRefreshTokenRotated(_ context.Context, tokenID string, now time.Time) (bool, error) {
	for k, rt := range m.st.refresh {
		if rt.ID == tokenID && rt.RotatedAt == nil && rt.RevokedAt == nil {
			t := now
			rt.RotatedAt = &t
			m.st.refresh[k] = rt
			return true, nil
		}
	}
	return false, nil
}

func (m *testMemRepo) RevokeRefreshTokenFamily(_ context.Context, familyID string, now time.Time) error {
	for k, rt := range m.st.refresh {
		if rt.FamilyID == familyID && rt.RevokedAt == nil {
			t := now
			rt.RevokedAt = &t
			m.st.refresh[k] = rt
		}
	}
	return nil
}

func (m *testMemRepo) RevokeRefreshTokenByHash(_ context.Context, userID, tokenHash string, now time.Time) error {
	if rt, ok := m.st.refresh[tokenHash]; ok && rt.UserID == userID && rt.RevokedAt == nil {
		t := now
		rt.RevokedAt = &t
		m.st.refresh[tokenHash] = rt
	}
	return nil
}

func (m *testMemRepo) SaveOutboxEvent(_ context.Context, evt app.OutboxEvent) error {
	m.st.outbox = append(m.st.outbox, evt)
	return nil
}

type captureMailer struct {
	codes map[string]string
}

func (c *captureMailer) SendLoginCode(_ context.Context, toEmail, code string, _ time.Duration) error {
	if c.codes == nil {
		c.codes = make(map[string]string)
	}
	c.codes[toEmail] = code
	return nil
}

type stubGoogle struct{}

func (stubGoogle) VerifyIDToken(context.Context, string) (app.GoogleIdentity, error) {
	return app.GoogleIdentity{}, errors.New("unused")
}

func TestAuthHandler_HTTPFlowJWKSVerificationAndLogSafety(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))

	repo := newTestMemRepo()
	mailer := &captureMailer{}
	tokenSvc, err := authadapter.NewEdDSATokenService("local", "core-k1", "", authadapter.DefaultAccessTokenTTL)
	require.NoError(t, err)

	uc := app.NewAuthUseCase(repo, repo, mailer, stubGoogle{}, tokenSvc, nil, app.AuthConfig{
		SecretPepper: "test-pepper",
	})
	verifier := authn.NewStaticVerifier(authn.DefaultIssuer, authn.DefaultAudience, tokenSvc.PublicKeys())

	router := gin.New()
	router.Use(httpx.CorrelationID())
	router.Use(httpx.RequestLogger(logger))
	router.Use(httpx.MaxBodyBytes(1 << 20))
	corev1.RegisterHandlersWithOptions(
		router,
		httpv1.NewCoreHandler(httpv1.NewAuthHandler(uc, logger, false, []string{"http://localhost:3000"}), nil, nil),
		corev1.GinServerOptions{
			Middlewares: []corev1.MiddlewareFunc{
				corev1.MiddlewareFunc(authn.OptionalAuth(verifier)),
			},
		},
	)

	// Expose core over httptest.Server so libs/authn.JWKSVerifier validates via /.well-known/jwks.json.
	ts := httptest.NewServer(router)
	defer ts.Close()

	// 1. Uniform 202 response for unknown email
	reqBody := `{"email":"selam@example.com"}`
	w1 := httptest.NewRecorder()
	r1 := httptest.NewRequest(http.MethodPost, "/v1/auth/login-codes", strings.NewReader(reqBody))
	r1.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w1, r1)
	require.Equal(t, http.StatusAccepted, w1.Code)
	require.JSONEq(t, `{"status":"sent","expires_in_seconds":600}`, w1.Body.String())

	code := mailer.codes["selam@example.com"]
	require.Len(t, code, 6)

	// 2. Verify code -> returns Bearer JWT + HttpOnly refresh cookie
	verifyBody, err := json.Marshal(map[string]string{
		"email": "selam@example.com",
		"code":  code,
	})
	require.NoError(t, err)
	w2 := httptest.NewRecorder()
	r2 := httptest.NewRequest(http.MethodPost, "/v1/auth/login-codes/verify", bytes.NewReader(verifyBody))
	r2.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w2, r2)
	require.Equal(t, http.StatusOK, w2.Code)
	require.Equal(t, "no-store", w2.Header().Get("Cache-Control"))

	var sess corev1.AuthSessionResponse
	require.NoError(t, json.Unmarshal(w2.Body.Bytes(), &sess))
	require.Equal(t, "Bearer", sess.TokenType)
	require.NotEmpty(t, sess.AccessToken)
	require.Equal(t, openapi_types_check(t, sess), "selam@example.com")

	var refreshCookie *http.Cookie
	for _, ck := range w2.Result().Cookies() {
		if ck.Name == "refresh_token" {
			refreshCookie = ck
		}
	}
	require.NotNil(t, refreshCookie)
	require.True(t, refreshCookie.HttpOnly)
	require.Equal(t, "/v1/auth", refreshCookie.Path)

	// 3. Downstream-style verification using libs/authn.JWKSVerifier against /.well-known/jwks.json
	jwksVerifier := authn.NewJWKSVerifier(ts.URL+"/.well-known/jwks.json", authn.DefaultIssuer, authn.DefaultAudience)
	principal, err := jwksVerifier.Verify(context.Background(), sess.AccessToken)
	require.NoError(t, err)
	require.Equal(t, sess.User.Id.String(), principal.UserID)

	// 4. GET /v1/me requires valid JWT; PATCH /v1/me updates fields
	w4a := httptest.NewRecorder()
	router.ServeHTTP(w4a, httptest.NewRequest(http.MethodGet, "/v1/me", nil))
	require.Equal(t, http.StatusUnauthorized, w4a.Code)

	w4b := httptest.NewRecorder()
	r4b := httptest.NewRequest(http.MethodPatch, "/v1/me", strings.NewReader(`{"name":"Selam T.","city":"Adama"}`))
	r4b.Header.Set("Content-Type", "application/json")
	r4b.Header.Set("Authorization", "Bearer "+sess.AccessToken)
	router.ServeHTTP(w4b, r4b)
	require.Equal(t, http.StatusOK, w4b.Code)
	require.Contains(t, w4b.Body.String(), `"name":"Selam T."`)
	require.Contains(t, w4b.Body.String(), `"city":"Adama"`)

	// 5a. CSRF protection rejects cross-site Sec-Fetch-Site and disallowed Origin on refresh.
	wCSRF1 := httptest.NewRecorder()
	rCSRF1 := httptest.NewRequest(http.MethodPost, "/v1/auth/refresh", nil)
	rCSRF1.Header.Set("Sec-Fetch-Site", "cross-site")
	rCSRF1.AddCookie(refreshCookie)
	router.ServeHTTP(wCSRF1, rCSRF1)
	require.Equal(t, http.StatusForbidden, wCSRF1.Code)

	wCSRF2 := httptest.NewRecorder()
	rCSRF2 := httptest.NewRequest(http.MethodPost, "/v1/auth/refresh", nil)
	rCSRF2.Header.Set("Origin", "https://evil.example")
	rCSRF2.AddCookie(refreshCookie)
	router.ServeHTTP(wCSRF2, rCSRF2)
	require.Equal(t, http.StatusForbidden, wCSRF2.Code)

	// 5b. Refresh rotates cookie with allowed Origin, and Logout revokes & clears it.
	w5 := httptest.NewRecorder()
	r5 := httptest.NewRequest(http.MethodPost, "/v1/auth/refresh", nil)
	r5.Header.Set("Origin", "http://localhost:3000")
	r5.AddCookie(refreshCookie)
	router.ServeHTTP(w5, r5)
	require.Equal(t, http.StatusOK, w5.Code)
	require.Equal(t, "no-store", w5.Header().Get("Cache-Control"))

	var rotatedCookie *http.Cookie
	for _, ck := range w5.Result().Cookies() {
		if ck.Name == "refresh_token" {
			rotatedCookie = ck
		}
	}
	require.NotNil(t, rotatedCookie)
	require.NotEqual(t, refreshCookie.Value, rotatedCookie.Value)

	w6 := httptest.NewRecorder()
	r6 := httptest.NewRequest(http.MethodPost, "/v1/auth/logout", nil)
	r6.Header.Set("Authorization", "Bearer "+sess.AccessToken)
	r6.AddCookie(rotatedCookie)
	router.ServeHTTP(w6, r6)
	require.Equal(t, http.StatusNoContent, w6.Code)

	// Oversized JSON body returns 413 payload_too_large cleanly.
	hugeBody := `{"email":"` + strings.Repeat("a", (1<<20)+128) + `@example.com"}`
	wBig := httptest.NewRecorder()
	rBig := httptest.NewRequest(http.MethodPost, "/v1/auth/login-codes", strings.NewReader(hugeBody))
	rBig.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(wBig, rBig)
	require.Equal(t, http.StatusRequestEntityTooLarge, wBig.Code)

	// Logged output must never leak login codes, emails, or refresh tokens.
	logs := logBuf.String()
	require.NotContains(t, logs, code)
	require.NotContains(t, logs, "selam@example.com")
	require.NotContains(t, logs, refreshCookie.Value)
}

func openapi_types_check(t *testing.T, sess corev1.AuthSessionResponse) string {
	t.Helper()
	return string(sess.User.Email)
}
