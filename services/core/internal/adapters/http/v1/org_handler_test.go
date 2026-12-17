package v1_test

import (
	"bytes"
	"context"
	"encoding/json"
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

type testOrgMemState struct {
	users       map[string]domain.User
	usersEmail  map[string]string
	orgs        map[string]domain.Organization
	slugs       map[string]string
	members     map[string]domain.OrganizationMember
	invitations map[string]domain.OrganizationInvitation
	follows     map[string]time.Time
	outbox      []app.OutboxEvent
}

type testOrgMemRepo struct {
	st *testOrgMemState
}

func newTestOrgMemRepo() *testOrgMemRepo {
	return &testOrgMemRepo{
		st: &testOrgMemState{
			users:       make(map[string]domain.User),
			usersEmail:  make(map[string]string),
			orgs:        make(map[string]domain.Organization),
			slugs:       make(map[string]string),
			members:     make(map[string]domain.OrganizationMember),
			invitations: make(map[string]domain.OrganizationInvitation),
			follows:     make(map[string]time.Time),
		},
	}
}

func (m *testOrgMemRepo) RunInTx(ctx context.Context, fn func(context.Context, app.OrgRepo) error) error {
	return fn(ctx, m)
}

func (m *testOrgMemRepo) seedUser(id, email, name string) {
	m.st.users[id] = domain.User{ID: id, Email: email, Name: name}
	m.st.usersEmail[email] = id
}

func (m *testOrgMemRepo) GetUserByID(_ context.Context, id string) (domain.User, error) {
	u, ok := m.st.users[id]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return u, nil
}

func (m *testOrgMemRepo) GetUserByEmail(_ context.Context, email string) (domain.User, error) {
	id, ok := m.st.usersEmail[email]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return m.st.users[id], nil
}

func (m *testOrgMemRepo) InsertOrganization(_ context.Context, org domain.Organization) (domain.Organization, error) {
	if _, exists := m.st.slugs[org.Slug]; exists {
		return domain.Organization{}, &domain.ConflictError{Code: "slug_taken", Message: "slug exists"}
	}
	m.st.orgs[org.ID] = org
	m.st.slugs[org.Slug] = org.ID
	return org, nil
}

func (m *testOrgMemRepo) GetOrganizationByID(_ context.Context, id string) (domain.Organization, error) {
	org, ok := m.st.orgs[id]
	if !ok {
		return domain.Organization{}, domain.ErrNotFound
	}
	return org, nil
}

func (m *testOrgMemRepo) GetOrganizationByIDForUpdate(ctx context.Context, id string) (domain.Organization, error) {
	return m.GetOrganizationByID(ctx, id)
}

func (m *testOrgMemRepo) GetOrganizationBySlug(_ context.Context, slug string) (domain.Organization, error) {
	id, ok := m.st.slugs[slug]
	if !ok {
		return domain.Organization{}, domain.ErrNotFound
	}
	return m.st.orgs[id], nil
}

func (m *testOrgMemRepo) UpdateOrganization(_ context.Context, orgID, slug, name, description string, logoURL *string, updatedAt time.Time) (domain.Organization, error) {
	org, ok := m.st.orgs[orgID]
	if !ok {
		return domain.Organization{}, domain.ErrNotFound
	}
	delete(m.st.slugs, org.Slug)
	org.Slug = slug
	org.Name = name
	org.Description = description
	org.LogoURL = logoURL
	org.UpdatedAt = updatedAt
	m.st.orgs[orgID] = org
	m.st.slugs[slug] = orgID
	return org, nil
}

func (m *testOrgMemRepo) CountOrganizationFollowers(_ context.Context, orgID string) (int64, error) {
	var c int64
	for k := range m.st.follows {
		if strings.HasSuffix(k, ":"+orgID) {
			c++
		}
	}
	return c, nil
}

func (m *testOrgMemRepo) CountOrganizationUpcomingPublishedEvents(_ context.Context, _ string, _ time.Time) (int64, error) {
	return 0, nil
}

func (m *testOrgMemRepo) GetOrganizationFeaturedEvent(_ context.Context, _ string, _ time.Time) (*domain.EventSummary, error) {
	return nil, domain.ErrNotFound
}

func (m *testOrgMemRepo) IsUserFollowingOrganization(_ context.Context, userID, orgID string) (bool, error) {
	_, ok := m.st.follows[userID+":"+orgID]
	return ok, nil
}

func (m *testOrgMemRepo) InsertOrganizationMember(_ context.Context, mem domain.OrganizationMember) error {
	m.st.members[mem.OrganizationID+":"+mem.UserID] = mem
	return nil
}

func (m *testOrgMemRepo) GetOrganizationMember(_ context.Context, orgID, userID string) (domain.OrganizationMember, error) {
	mem, ok := m.st.members[orgID+":"+userID]
	if !ok {
		return domain.OrganizationMember{}, domain.ErrNotFound
	}
	return mem, nil
}

func (m *testOrgMemRepo) ListMyOrganizations(_ context.Context, userID, _ string, _ int) ([]domain.MyOrganization, error) {
	var out []domain.MyOrganization
	for _, mem := range m.st.members {
		if mem.UserID == userID {
			out = append(out, domain.MyOrganization{Organization: m.st.orgs[mem.OrganizationID], Role: mem.Role})
		}
	}
	return out, nil
}

func (m *testOrgMemRepo) ListOrganizationMembers(_ context.Context, orgID string) ([]domain.MemberDetails, error) {
	var out []domain.MemberDetails
	for _, mem := range m.st.members {
		if mem.OrganizationID == orgID {
			u := m.st.users[mem.UserID]
			out = append(out, domain.MemberDetails{UserID: u.ID, Email: u.Email, Name: u.Name, Role: mem.Role, CreatedAt: mem.CreatedAt})
		}
	}
	return out, nil
}

func (m *testOrgMemRepo) CountOrganizationOwners(_ context.Context, orgID string) (int64, error) {
	var c int64
	for _, mem := range m.st.members {
		if mem.OrganizationID == orgID && mem.Role == domain.RoleOwner {
			c++
		}
	}
	return c, nil
}

func (m *testOrgMemRepo) DeleteOrganizationMember(_ context.Context, orgID, userID string) (bool, error) {
	key := orgID + ":" + userID
	if _, ok := m.st.members[key]; !ok {
		return false, nil
	}
	delete(m.st.members, key)
	return true, nil
}

func (m *testOrgMemRepo) InsertOrganizationInvitation(_ context.Context, inv domain.OrganizationInvitation) (domain.OrganizationInvitation, error) {
	m.st.invitations[inv.ID] = inv
	return inv, nil
}

func (m *testOrgMemRepo) RevokeExpiredInvitationsForEmail(_ context.Context, orgID, email string, now time.Time) error {
	for id, inv := range m.st.invitations {
		if inv.OrganizationID == orgID && inv.Email == email && inv.AcceptedAt == nil && inv.RevokedAt == nil && !inv.ExpiresAt.After(now) {
			t := now
			inv.RevokedAt = &t
			m.st.invitations[id] = inv
		}
	}
	return nil
}

func (m *testOrgMemRepo) ListPendingOrganizationInvitations(_ context.Context, orgID string, now time.Time) ([]domain.OrganizationInvitation, error) {
	var out []domain.OrganizationInvitation
	for _, inv := range m.st.invitations {
		if inv.OrganizationID == orgID && domain.ClassifyInvitationStatus(inv.ExpiresAt, inv.AcceptedAt, inv.RevokedAt, now) == domain.InvitationPending {
			out = append(out, inv)
		}
	}
	return out, nil
}

func (m *testOrgMemRepo) RevokeOrganizationInvitation(_ context.Context, invitationID, orgID string, now time.Time) (bool, error) {
	inv, ok := m.st.invitations[invitationID]
	if !ok || inv.OrganizationID != orgID || inv.AcceptedAt != nil || inv.RevokedAt != nil {
		return false, nil
	}
	inv.RevokedAt = &now
	m.st.invitations[invitationID] = inv
	return true, nil
}

func (m *testOrgMemRepo) GetInvitationPreviewByTokenHash(_ context.Context, tokenHash string, now time.Time) (domain.InvitationPreview, error) {
	for _, inv := range m.st.invitations {
		if inv.TokenHash == tokenHash {
			return domain.InvitationPreview{
				ID:           inv.ID,
				Organization: m.st.orgs[inv.OrganizationID],
				Role:         inv.Role,
				Status:       domain.ClassifyInvitationStatus(inv.ExpiresAt, inv.AcceptedAt, inv.RevokedAt, now),
				ExpiresAt:    inv.ExpiresAt,
			}, nil
		}
	}
	return domain.InvitationPreview{}, domain.ErrNotFound
}

func (m *testOrgMemRepo) LockInvitationByTokenHash(_ context.Context, tokenHash string) (domain.OrganizationInvitation, error) {
	for _, inv := range m.st.invitations {
		if inv.TokenHash == tokenHash {
			return inv, nil
		}
	}
	return domain.OrganizationInvitation{}, domain.ErrNotFound
}

func (m *testOrgMemRepo) MarkInvitationAccepted(_ context.Context, invitationID string, now time.Time) (bool, error) {
	inv, ok := m.st.invitations[invitationID]
	if !ok || inv.AcceptedAt != nil || inv.RevokedAt != nil {
		return false, nil
	}
	inv.AcceptedAt = &now
	m.st.invitations[invitationID] = inv
	return true, nil
}

func (m *testOrgMemRepo) InsertOrganizationFollow(_ context.Context, userID, orgID string, now time.Time) (bool, error) {
	key := userID + ":" + orgID
	if _, ok := m.st.follows[key]; ok {
		return false, nil
	}
	m.st.follows[key] = now
	return true, nil
}

func (m *testOrgMemRepo) DeleteOrganizationFollow(_ context.Context, userID, orgID string) (bool, error) {
	key := userID + ":" + orgID
	if _, ok := m.st.follows[key]; !ok {
		return false, nil
	}
	delete(m.st.follows, key)
	return true, nil
}

func (m *testOrgMemRepo) ListMyFollowingOrganizations(_ context.Context, userID, _ string, _ int) ([]domain.FollowedOrganization, error) {
	var out []domain.FollowedOrganization
	for k, followedAt := range m.st.follows {
		if strings.HasPrefix(k, userID+":") {
			orgID := strings.TrimPrefix(k, userID+":")
			out = append(out, domain.FollowedOrganization{Organization: m.st.orgs[orgID], FollowedAt: followedAt})
		}
	}
	return out, nil
}

func (m *testOrgMemRepo) SaveOutboxEvent(_ context.Context, evt app.OutboxEvent) error {
	m.st.outbox = append(m.st.outbox, evt)
	return nil
}

type captureOrgMailer struct {
	inviteURL string
}

func (c *captureOrgMailer) SendOrganizationInvitation(_ context.Context, _, _ string, _ domain.OrgRole, inviteURL string, _ time.Time) error {
	c.inviteURL = inviteURL
	return nil
}

func TestOrgHandler_HTTPAuthorizationETagAndInvitePrivacy(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))

	repo := newTestOrgMemRepo()
	ownerID := "11111111-1111-7111-8111-111111111111"
	staffID := "22222222-2222-7222-8222-222222222222"
	outsiderID := "33333333-3333-7333-8333-333333333333"
	repo.seedUser(ownerID, "owner@example.com", "Owner")
	repo.seedUser(staffID, "staff@example.com", "Staff")
	repo.seedUser(outsiderID, "outsider@example.com", "Outsider")

	mailer := &captureOrgMailer{}
	orgUC := app.NewOrgUseCase(repo, repo, mailer, nil, app.OrgConfig{
		SecretPepper: "http-org-pepper",
		AppBaseURL:   "http://localhost:3000",
	})
	org, err := orgUC.CreateOrganization(context.Background(), "c0", ownerID, "CSEC ASTU", "csec-astu")
	require.NoError(t, err)

	tokenSvc, err := authadapter.NewEdDSATokenService("local", "org-k1", "", authadapter.DefaultAccessTokenTTL)
	require.NoError(t, err)
	ownerTok, _, err := tokenSvc.IssueAccessToken(domain.User{ID: ownerID, Name: "Owner"})
	require.NoError(t, err)
	staffTok, _, err := tokenSvc.IssueAccessToken(domain.User{ID: staffID, Name: "Staff"})
	require.NoError(t, err)
	outsiderTok, _, err := tokenSvc.IssueAccessToken(domain.User{ID: outsiderID, Name: "Outsider"})
	require.NoError(t, err)

	verifier := authn.NewStaticVerifier(authn.DefaultIssuer, authn.DefaultAudience, tokenSvc.PublicKeys())
	router := gin.New()
	router.Use(httpx.CorrelationID())
	router.Use(httpx.RequestLogger(logger))
	corev1.RegisterHandlersWithOptions(
		router,
		httpv1.NewCoreHandler(nil, httpv1.NewOrgHandler(orgUC, logger), nil),
		corev1.GinServerOptions{
			Middlewares: []corev1.MiddlewareFunc{
				corev1.MiddlewareFunc(authn.OptionalAuth(verifier)),
			},
			ErrorHandler: httpx.ParamErrorHandler(),
		},
	)

	// 1. Public org page returns 200 with ETag, and 304 on If-None-Match.
	wPub := httptest.NewRecorder()
	router.ServeHTTP(wPub, httptest.NewRequest(http.MethodGet, "/v1/organizations/csec-astu", nil))
	require.Equal(t, http.StatusOK, wPub.Code)
	etag := wPub.Header().Get("ETag")
	require.NotEmpty(t, etag)
	require.Contains(t, wPub.Header().Get("Cache-Control"), "public")

	w304 := httptest.NewRecorder()
	r304 := httptest.NewRequest(http.MethodGet, "/v1/organizations/csec-astu", nil)
	r304.Header.Set("If-None-Match", etag)
	router.ServeHTTP(w304, r304)
	require.Equal(t, http.StatusNotModified, w304.Code)

	// 2. Unauthenticated -> 401; Outsider -> 403.
	w401 := httptest.NewRecorder()
	router.ServeHTTP(w401, httptest.NewRequest(http.MethodGet, "/v1/organizations/"+org.ID+"/members", nil))
	require.Equal(t, http.StatusUnauthorized, w401.Code)

	w403 := httptest.NewRecorder()
	r403 := httptest.NewRequest(http.MethodPatch, "/v1/organizations/"+org.ID, strings.NewReader(`{"name":"Hijacked"}`))
	r403.Header.Set("Content-Type", "application/json")
	r403.Header.Set("Authorization", "Bearer "+outsiderTok)
	router.ServeHTTP(w403, r403)
	require.Equal(t, http.StatusForbidden, w403.Code)

	// 3. Owner creates invite -> public preview hides email PII; staff accepts; staff gets 403 on owner routes.
	wInv := httptest.NewRecorder()
	rInv := httptest.NewRequest(http.MethodPost, "/v1/organizations/"+org.ID+"/invitations", strings.NewReader(`{"email":"staff@example.com","role":"staff"}`))
	rInv.Header.Set("Content-Type", "application/json")
	rInv.Header.Set("Authorization", "Bearer "+ownerTok)
	router.ServeHTTP(wInv, rInv)
	require.Equal(t, http.StatusCreated, wInv.Code)
	rawToken := strings.TrimPrefix(mailer.inviteURL, "http://localhost:3000/invitations/")
	require.NotEmpty(t, rawToken)

	wPreview := httptest.NewRecorder()
	router.ServeHTTP(wPreview, httptest.NewRequest(http.MethodGet, "/v1/invitations/"+rawToken, nil))
	require.Equal(t, http.StatusOK, wPreview.Code)
	require.NotContains(t, wPreview.Body.String(), "staff@example.com", "public invite preview must not leak invitee email")

	wAcc := httptest.NewRecorder()
	rAcc := httptest.NewRequest(http.MethodPost, "/v1/invitations/"+rawToken+"/accept", nil)
	rAcc.Header.Set("Authorization", "Bearer "+staffTok)
	router.ServeHTTP(wAcc, rAcc)
	require.Equal(t, http.StatusOK, wAcc.Code)

	wStaffDenied := httptest.NewRecorder()
	rStaffDenied := httptest.NewRequest(http.MethodGet, "/v1/organizations/"+org.ID+"/members", nil)
	rStaffDenied.Header.Set("Authorization", "Bearer "+staffTok)
	router.ServeHTTP(wStaffDenied, rStaffDenied)
	require.Equal(t, http.StatusForbidden, wStaffDenied.Code)

	// 4. Last owner cannot delete self -> 409 last_owner.
	wLast := httptest.NewRecorder()
	rLast := httptest.NewRequest(http.MethodDelete, "/v1/organizations/"+org.ID+"/members/me", nil)
	rLast.Header.Set("Authorization", "Bearer "+ownerTok)
	router.ServeHTTP(wLast, rLast)
	require.Equal(t, http.StatusConflict, wLast.Code)
	var prob httpx.ProblemError
	require.NoError(t, json.Unmarshal(wLast.Body.Bytes(), &prob))
	require.Equal(t, "last_owner", prob.Type)

	// 5. Follow & unfollow work idempotently and private Vary header protects authenticated org view.
	wFollow := httptest.NewRecorder()
	rFollow := httptest.NewRequest(http.MethodPut, "/v1/organizations/"+org.ID+"/follow", nil)
	rFollow.Header.Set("Authorization", "Bearer "+outsiderTok)
	router.ServeHTTP(wFollow, rFollow)
	require.Equal(t, http.StatusOK, wFollow.Code)
	require.Contains(t, wFollow.Body.String(), `"follower_count":1`)

	wAuthPage := httptest.NewRecorder()
	rAuthPage := httptest.NewRequest(http.MethodGet, "/v1/organizations/csec-astu", nil)
	rAuthPage.Header.Set("Authorization", "Bearer "+outsiderTok)
	router.ServeHTTP(wAuthPage, rAuthPage)
	require.Equal(t, http.StatusOK, wAuthPage.Code)
	require.Contains(t, wAuthPage.Header().Get("Cache-Control"), "private")
	require.Contains(t, wAuthPage.Body.String(), `"my_follow":true`)

	// 6. Invalid UUID path parameter returns standard ProblemError via ParamErrorHandler and logs stay token-free.
	wBadID := httptest.NewRecorder()
	rBadID := httptest.NewRequest(http.MethodGet, "/v1/organizations/not-a-uuid/members", nil)
	rBadID.Header.Set("Authorization", "Bearer "+ownerTok)
	router.ServeHTTP(wBadID, rBadID)
	require.Equal(t, http.StatusBadRequest, wBadID.Code)
	require.Contains(t, wBadID.Header().Get("Cache-Control"), "no-store")
	var badProb httpx.ProblemError
	require.NoError(t, json.Unmarshal(wBadID.Body.Bytes(), &badProb))
	require.Equal(t, "validation_error", badProb.Type)
	require.NotEmpty(t, badProb.CorrelationID)

	require.NotContains(t, logBuf.String(), rawToken, "raw invitation token must never be logged")
}
