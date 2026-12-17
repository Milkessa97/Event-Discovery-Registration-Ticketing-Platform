package v1_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	corev1 "event-platform/gen/openapi/core/v1"
	"event-platform/libs/authn"
	"event-platform/libs/httpx"
	"event-platform/libs/logging"
	authadapter "event-platform/services/core/internal/adapters/auth"
	httpv1 "event-platform/services/core/internal/adapters/http/v1"
	"event-platform/services/core/internal/adapters/storage"
	"event-platform/services/core/internal/app"
	"event-platform/services/core/internal/domain"
)

type testEventMemRepo struct {
	*testOrgMemRepo
	categories map[string]domain.Category
	tags       map[string]domain.Tag
	events     map[string]domain.Event
	eventSlug  map[string]string
	eventTags  map[string][]string
}

func newTestEventMemRepo() *testEventMemRepo {
	return &testEventMemRepo{
		testOrgMemRepo: newTestOrgMemRepo(),
		categories:     make(map[string]domain.Category),
		tags:           make(map[string]domain.Tag),
		events:         make(map[string]domain.Event),
		eventSlug:      make(map[string]string),
		eventTags:      make(map[string][]string),
	}
}

func (m *testEventMemRepo) RunInTx(ctx context.Context, fn func(context.Context, app.EventRepo) error) error {
	return fn(ctx, m)
}

func (m *testEventMemRepo) seedAdmin(id, email, name string) {
	m.st.users[id] = domain.User{ID: id, Email: email, Name: name, IsAdmin: true}
	m.st.usersEmail[email] = id
}

func (m *testEventMemRepo) CountOrganizationUpcomingPublishedEvents(_ context.Context, orgID string, now time.Time) (int64, error) {
	var c int64
	for _, ev := range m.events {
		if ev.OrganizationID == orgID && ev.Status == domain.EventPublished && !ev.EndsAt.Before(now) {
			c++
		}
	}
	return c, nil
}

func (m *testEventMemRepo) GetOrganizationFeaturedEvent(_ context.Context, orgID string, now time.Time) (*domain.EventSummary, error) {
	var candidates []domain.Event
	for _, ev := range m.events {
		if ev.OrganizationID == orgID && ev.Status == domain.EventPublished {
			candidates = append(candidates, ev)
		}
	}
	if len(candidates) == 0 {
		return nil, domain.ErrNotFound
	}
	sort.Slice(candidates, func(i, j int) bool {
		upI := !candidates[i].EndsAt.Before(now)
		upJ := !candidates[j].EndsAt.Before(now)
		if upI != upJ {
			return upI
		}
		if upI {
			return candidates[i].StartsAt.Before(candidates[j].StartsAt)
		}
		return candidates[i].StartsAt.After(candidates[j].StartsAt)
	})
	best := candidates[0]
	return &domain.EventSummary{
		ID: best.ID, Slug: best.Slug, Title: best.Title, Status: best.Status,
		StartsAt: best.StartsAt, EndsAt: best.EndsAt, Timezone: best.Timezone,
		City: best.City, Format: best.Format, CoverImage: best.CoverImage,
		PriceSummary: domain.PriceSummary{IsFree: true},
		Organization: m.st.orgs[orgID],
	}, nil
}

func (m *testEventMemRepo) ListCategories(_ context.Context) ([]domain.Category, error) {
	out := make([]domain.Category, 0, len(m.categories))
	for _, c := range m.categories {
		out = append(out, c)
	}
	return out, nil
}

func (m *testEventMemRepo) GetCategoryByID(_ context.Context, id string) (domain.Category, error) {
	c, ok := m.categories[id]
	if !ok {
		return domain.Category{}, domain.ErrNotFound
	}
	return c, nil
}

func (m *testEventMemRepo) ListPopularTags(_ context.Context, _ int) ([]domain.Tag, error) {
	out := make([]domain.Tag, 0, len(m.tags))
	for _, t := range m.tags {
		out = append(out, t)
	}
	return out, nil
}

func (m *testEventMemRepo) UpsertTag(_ context.Context, tag domain.Tag) (domain.Tag, error) {
	for _, t := range m.tags {
		if t.Slug == tag.Slug {
			return t, nil
		}
	}
	m.tags[tag.ID] = tag
	return tag, nil
}

func (m *testEventMemRepo) DeleteEventTags(_ context.Context, eventID string) error {
	delete(m.eventTags, eventID)
	return nil
}

func (m *testEventMemRepo) InsertEventTag(_ context.Context, eventID, tagID string) error {
	m.eventTags[eventID] = append(m.eventTags[eventID], tagID)
	return nil
}

func (m *testEventMemRepo) ListEventTags(_ context.Context, eventID string) ([]domain.Tag, error) {
	var out []domain.Tag
	for _, tid := range m.eventTags[eventID] {
		if t, ok := m.tags[tid]; ok {
			out = append(out, t)
		}
	}
	return out, nil
}

func (m *testEventMemRepo) ListUserWritableOrganizations(_ context.Context, userID string) ([]string, error) {
	var out []string
	for _, mem := range m.st.members {
		if mem.UserID == userID && (mem.Role == domain.RoleOwner || mem.Role == domain.RoleStaff) {
			out = append(out, mem.OrganizationID)
		}
	}
	return out, nil
}

func (m *testEventMemRepo) InsertEvent(_ context.Context, ev domain.Event) (domain.Event, error) {
	m.events[ev.ID] = ev
	m.eventSlug[ev.Slug] = ev.ID
	return ev, nil
}

func (m *testEventMemRepo) GetEventByID(_ context.Context, id string) (domain.EventDetails, error) {
	ev, ok := m.events[id]
	if !ok {
		return domain.EventDetails{}, domain.ErrNotFound
	}
	var cat *domain.Category
	if ev.CategoryID != nil {
		c := m.categories[*ev.CategoryID]
		cat = &c
	}
	tags, _ := m.ListEventTags(context.Background(), id)
	return domain.EventDetails{
		Event: ev, Organization: m.st.orgs[ev.OrganizationID],
		Category: cat, Tags: tags, PriceSummary: domain.PriceSummary{IsFree: true},
	}, nil
}

func (m *testEventMemRepo) GetEventBySlug(ctx context.Context, slug string) (domain.EventDetails, error) {
	id, ok := m.eventSlug[slug]
	if !ok {
		return domain.EventDetails{}, domain.ErrNotFound
	}
	return m.GetEventByID(ctx, id)
}

func (m *testEventMemRepo) GetEventByIDForUpdate(_ context.Context, id string) (domain.Event, error) {
	ev, ok := m.events[id]
	if !ok {
		return domain.Event{}, domain.ErrNotFound
	}
	return ev, nil
}

func (m *testEventMemRepo) UpdateEvent(_ context.Context, ev domain.Event) (domain.Event, error) {
	cur := m.events[ev.ID]
	delete(m.eventSlug, cur.Slug)
	cur.Slug = ev.Slug
	cur.Title = ev.Title
	cur.Description = ev.Description
	cur.CategoryID = ev.CategoryID
	cur.StartsAt = ev.StartsAt
	cur.EndsAt = ev.EndsAt
	cur.Timezone = ev.Timezone
	cur.City = ev.City
	cur.Format = ev.Format
	cur.VenueName = ev.VenueName
	cur.VenueAddress = ev.VenueAddress
	cur.OnlineURL = ev.OnlineURL
	cur.CoverImage = ev.CoverImage
	cur.UpdatedAt = ev.UpdatedAt
	m.events[cur.ID] = cur
	m.eventSlug[cur.Slug] = cur.ID
	return cur, nil
}

func (m *testEventMemRepo) UpdateEventStatus(_ context.Context, eventID string, status domain.EventStatus, everPublished bool, publishedAt, unpublishedByAdminAt *time.Time, updatedAt time.Time) (domain.Event, error) {
	cur := m.events[eventID]
	cur.Status = status
	cur.EverPublished = everPublished
	cur.PublishedAt = publishedAt
	cur.UnpublishedByAdminAt = unpublishedByAdminAt
	cur.UpdatedAt = updatedAt
	m.events[eventID] = cur
	return cur, nil
}

func (m *testEventMemRepo) DeleteDraftEvent(_ context.Context, eventID string) (bool, error) {
	cur := m.events[eventID]
	delete(m.eventSlug, cur.Slug)
	delete(m.events, eventID)
	return true, nil
}

func (m *testEventMemRepo) ListOrganizationUpcomingEvents(_ context.Context, orgID string, now time.Time, statuses []domain.EventStatus, _ *time.Time, _ string, limit int) ([]domain.EventSummary, error) {
	allowed := make(map[domain.EventStatus]bool)
	for _, s := range statuses {
		allowed[s] = true
	}
	var out []domain.EventSummary
	for _, ev := range m.events {
		if ev.OrganizationID == orgID && !ev.EndsAt.Before(now) && allowed[ev.Status] {
			out = append(out, domain.EventSummary{
				ID: ev.ID, Slug: ev.Slug, Title: ev.Title, Status: ev.Status,
				StartsAt: ev.StartsAt, EndsAt: ev.EndsAt, Timezone: ev.Timezone,
				City: ev.City, Format: ev.Format, CoverImage: ev.CoverImage,
				PriceSummary: domain.PriceSummary{IsFree: true},
				Organization: m.st.orgs[orgID],
			})
		}
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *testEventMemRepo) ListOrganizationPastEvents(_ context.Context, _ string, _ time.Time, _ []domain.EventStatus, _ *time.Time, _ string, _ int) ([]domain.EventSummary, error) {
	return nil, nil
}

func (m *testEventMemRepo) ListAdminEvents(_ context.Context, _ *domain.EventStatus, _ *time.Time, _ string, _ int) ([]domain.AdminEventItem, error) {
	var out []domain.AdminEventItem
	for _, ev := range m.events {
		out = append(out, domain.AdminEventItem{
			Event: domain.EventSummary{
				ID: ev.ID, Slug: ev.Slug, Title: ev.Title, Status: ev.Status,
				StartsAt: ev.StartsAt, EndsAt: ev.EndsAt, Timezone: ev.Timezone,
				City: ev.City, Format: ev.Format, Organization: m.st.orgs[ev.OrganizationID],
			},
			EverPublished: ev.EverPublished, PublishedAt: ev.PublishedAt,
			UnpublishedByAdminAt: ev.UnpublishedByAdminAt, CreatedAt: ev.CreatedAt,
		})
	}
	return out, nil
}

func (m *testEventMemRepo) ListAdminUsers(_ context.Context, _ *string, _ string, _ int) ([]domain.User, error) {
	out := make([]domain.User, 0, len(m.st.users))
	for _, u := range m.st.users {
		out = append(out, u)
	}
	return out, nil
}

func TestEventHandler_HTTPLifecycleUploadsETagICSAndAdmin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	logger := logging.NewWithWriter(io.Discard, "core-test", "error")

	repo := newTestEventMemRepo()
	ownerID := "11111111-1111-7111-8111-111111111111"
	outsiderID := "22222222-2222-7222-8222-222222222222"
	adminID := "33333333-3333-7333-8333-333333333333"
	catID := "44444444-4444-7444-8444-444444444444"
	repo.seedUser(ownerID, "owner@example.com", "Selam")
	repo.seedUser(outsiderID, "outsider@example.com", "Outsider")
	repo.seedAdmin(adminID, "admin@example.com", "Admin")
	repo.categories[catID] = domain.Category{ID: catID, Slug: "tech", Name: "Tech"}

	orgUC := app.NewOrgUseCase(repo.testOrgMemRepo, repo, nil, nil, app.OrgConfig{SecretPepper: "pepper"})
	eventUC := app.NewEventUseCase(repo, repo, orgUC, app.EventConfig{AppBaseURL: "http://localhost:3000"})
	localStorage := storage.NewLocalPresignStorage(t.TempDir(), "http://localhost:8080", "upload-secret")
	uploadUC := app.NewUploadUseCase(localStorage, nil, app.UploadConfig{})

	tokenSvc, err := authadapter.NewEdDSATokenService("local", "evt-k1", "", authadapter.DefaultAccessTokenTTL)
	require.NoError(t, err)
	ownerTok, _, err := tokenSvc.IssueAccessToken(domain.User{ID: ownerID, Name: "Selam"})
	require.NoError(t, err)
	outsiderTok, _, err := tokenSvc.IssueAccessToken(domain.User{ID: outsiderID, Name: "Outsider"})
	require.NoError(t, err)
	adminTok, _, err := tokenSvc.IssueAccessToken(domain.User{ID: adminID, Name: "Admin", IsAdmin: true})
	require.NoError(t, err)

	verifier := authn.NewStaticVerifier(authn.DefaultIssuer, authn.DefaultAudience, tokenSvc.PublicKeys())
	router := gin.New()
	router.Use(httpx.CorrelationID())
	corev1.RegisterHandlersWithOptions(
		router,
		httpv1.NewCoreHandler(nil, httpv1.NewOrgHandler(orgUC, logger), httpv1.NewEventHandler(eventUC, uploadUC, localStorage, logger)),
		corev1.GinServerOptions{
			Middlewares:  []corev1.MiddlewareFunc{corev1.MiddlewareFunc(authn.OptionalAuth(verifier))},
			ErrorHandler: httpx.ParamErrorHandler(),
		},
	)

	// 1. Presign + signed local PUT + GET cover image.
	wPresign := httptest.NewRecorder()
	rPresign := httptest.NewRequest(http.MethodPost, "/v1/uploads/presign", strings.NewReader(`{"content_type":"image/png","content_length":16}`))
	rPresign.Header.Set("Content-Type", "application/json")
	rPresign.Header.Set("Authorization", "Bearer "+ownerTok)
	router.ServeHTTP(wPresign, rPresign)
	require.Equal(t, http.StatusOK, wPresign.Code)

	var presignResp corev1.PresignUploadResponse
	require.NoError(t, json.Unmarshal(wPresign.Body.Bytes(), &presignResp))
	u, err := url.Parse(presignResp.UploadUrl)
	require.NoError(t, err)

	pngBytes := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	wPut := httptest.NewRecorder()
	rPut := httptest.NewRequest(http.MethodPut, u.RequestURI(), bytes.NewReader(pngBytes))
	router.ServeHTTP(wPut, rPut)
	require.Equal(t, http.StatusOK, wPut.Code)

	getU, err := url.Parse(presignResp.CoverImage.Full)
	require.NoError(t, err)
	wGetImg := httptest.NewRecorder()
	router.ServeHTTP(wGetImg, httptest.NewRequest(http.MethodGet, getU.Path, nil))
	require.Equal(t, http.StatusOK, wGetImg.Code)
	require.Equal(t, "nosniff", wGetImg.Header().Get("X-Content-Type-Options"))

	// 2. Create draft event -> private to owner; public gets 404.
	start := time.Now().UTC().Add(48 * time.Hour).Truncate(time.Second)
	createBody, _ := json.Marshal(map[string]any{
		"title":       "ASTU Systems Day",
		"slug":        "astu-systems-day",
		"category_id": catID,
		"starts_at":   start.Format(time.RFC3339),
		"ends_at":     start.Add(4 * time.Hour).Format(time.RFC3339),
		"city":        "Adama",
		"format":      "hybrid",
		"online_url":  "https://meet.example.com/sys",
		"cover_image": presignResp.CoverImage,
	})
	wCreate := httptest.NewRecorder()
	rCreate := httptest.NewRequest(http.MethodPost, "/v1/events", bytes.NewReader(createBody))
	rCreate.Header.Set("Content-Type", "application/json")
	rCreate.Header.Set("Authorization", "Bearer "+ownerTok)
	router.ServeHTTP(wCreate, rCreate)
	require.Equal(t, http.StatusCreated, wCreate.Code)
	var created corev1.EventDetailResponse
	require.NoError(t, json.Unmarshal(wCreate.Body.Bytes(), &created))

	wDraftAnon := httptest.NewRecorder()
	router.ServeHTTP(wDraftAnon, httptest.NewRequest(http.MethodGet, "/v1/events/astu-systems-day", nil))
	require.Equal(t, http.StatusNotFound, wDraftAnon.Code)

	// 3. Publish -> public GET returns ETag & hides online_url; If-None-Match returns 304.
	wPub := httptest.NewRecorder()
	rPub := httptest.NewRequest(http.MethodPost, "/v1/events/"+created.Id.String()+"/publish", nil)
	rPub.Header.Set("Authorization", "Bearer "+ownerTok)
	router.ServeHTTP(wPub, rPub)
	require.Equal(t, http.StatusOK, wPub.Code)

	wPublic := httptest.NewRecorder()
	router.ServeHTTP(wPublic, httptest.NewRequest(http.MethodGet, "/v1/events/astu-systems-day", nil))
	require.Equal(t, http.StatusOK, wPublic.Code)
	etag := wPublic.Header().Get("ETag")
	require.NotEmpty(t, etag)
	var pubDetail corev1.EventDetailResponse
	require.NoError(t, json.Unmarshal(wPublic.Body.Bytes(), &pubDetail))
	require.Nil(t, pubDetail.OnlineUrl)

	w304 := httptest.NewRecorder()
	r304 := httptest.NewRequest(http.MethodGet, "/v1/events/astu-systems-day", nil)
	r304.Header.Set("If-None-Match", etag)
	router.ServeHTTP(w304, r304)
	require.Equal(t, http.StatusNotModified, w304.Code)

	// 4. Organization home page now returns real featured_event and upcoming_count.
	wOrg := httptest.NewRecorder()
	router.ServeHTTP(wOrg, httptest.NewRequest(http.MethodGet, "/v1/organizations/"+created.Organization.Slug, nil))
	require.Equal(t, http.StatusOK, wOrg.Code)
	var orgPage corev1.OrganizationPageResponse
	require.NoError(t, json.Unmarshal(wOrg.Body.Bytes(), &orgPage))
	require.Equal(t, int64(1), orgPage.UpcomingCount)
	require.NotNil(t, orgPage.FeaturedEvent)
	require.Equal(t, "astu-systems-day", orgPage.FeaturedEvent.Slug)

	// 5. .ics endpoint returns valid iCalendar.
	wICS := httptest.NewRecorder()
	router.ServeHTTP(wICS, httptest.NewRequest(http.MethodGet, "/v1/events/"+created.Id.String()+"/calendar.ics", nil))
	require.Equal(t, http.StatusOK, wICS.Code)
	require.Contains(t, wICS.Header().Get("Content-Type"), "text/calendar")
	require.Contains(t, wICS.Body.String(), "SUMMARY:ASTU Systems Day")

	// 6. Categories list works.
	wCats := httptest.NewRecorder()
	router.ServeHTTP(wCats, httptest.NewRequest(http.MethodGet, "/v1/categories", nil))
	require.Equal(t, http.StatusOK, wCats.Code)
	require.Contains(t, wCats.Body.String(), `"tech"`)

	// 7. Admin endpoints reject non-admin and allow admin unpublish -> delete returns 409 event_not_deletable.
	wAdmDeny := httptest.NewRecorder()
	rAdmDeny := httptest.NewRequest(http.MethodGet, "/v1/admin/events", nil)
	rAdmDeny.Header.Set("Authorization", "Bearer "+outsiderTok)
	router.ServeHTTP(wAdmDeny, rAdmDeny)
	require.Equal(t, http.StatusForbidden, wAdmDeny.Code)

	wUnpub := httptest.NewRecorder()
	rUnpub := httptest.NewRequest(http.MethodPost, "/v1/admin/events/"+created.Id.String()+"/unpublish", nil)
	rUnpub.Header.Set("Authorization", "Bearer "+adminTok)
	router.ServeHTTP(wUnpub, rUnpub)
	require.Equal(t, http.StatusOK, wUnpub.Code)

	wDelBlocked := httptest.NewRecorder()
	rDelBlocked := httptest.NewRequest(http.MethodDelete, "/v1/events/"+created.Id.String(), nil)
	rDelBlocked.Header.Set("Authorization", "Bearer "+ownerTok)
	router.ServeHTTP(wDelBlocked, rDelBlocked)
	require.Equal(t, http.StatusConflict, wDelBlocked.Code)
	require.Contains(t, wDelBlocked.Body.String(), "event_not_deletable")

	wUsers := httptest.NewRecorder()
	rUsers := httptest.NewRequest(http.MethodGet, "/v1/admin/users?q=selam", nil)
	rUsers.Header.Set("Authorization", "Bearer "+adminTok)
	router.ServeHTTP(wUsers, rUsers)
	require.Equal(t, http.StatusOK, wUsers.Code)
}
