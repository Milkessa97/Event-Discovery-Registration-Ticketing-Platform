package app_test

import (
	"context"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"event-platform/services/core/internal/app"
	"event-platform/services/core/internal/domain"
)

type memEventRepo struct {
	*memOrgRepo
	categories map[string]domain.Category
	tags       map[string]domain.Tag
	events     map[string]domain.Event
	eventSlug  map[string]string
	eventTags  map[string][]string
}

func newMemEventRepo() *memEventRepo {
	return &memEventRepo{
		memOrgRepo: &memOrgRepo{st: newMemOrgState()},
		categories: make(map[string]domain.Category),
		tags:       make(map[string]domain.Tag),
		events:     make(map[string]domain.Event),
		eventSlug:  make(map[string]string),
		eventTags:  make(map[string][]string),
	}
}

func (m *memEventRepo) RunInTx(ctx context.Context, fn func(context.Context, app.EventRepo) error) error {
	return fn(ctx, m)
}

func (m *memEventRepo) addAdmin(id, email, name string) {
	m.st.users[id] = domain.User{ID: id, Email: email, Name: name, IsAdmin: true}
	m.st.usersEmail[email] = id
}

func (m *memEventRepo) ListCategories(_ context.Context) ([]domain.Category, error) {
	out := make([]domain.Category, 0, len(m.categories))
	for _, c := range m.categories {
		out = append(out, c)
	}
	return out, nil
}

func (m *memEventRepo) GetCategoryByID(_ context.Context, id string) (domain.Category, error) {
	c, ok := m.categories[id]
	if !ok {
		return domain.Category{}, domain.ErrNotFound
	}
	return c, nil
}

func (m *memEventRepo) ListPopularTags(_ context.Context, _ int) ([]domain.Tag, error) {
	out := make([]domain.Tag, 0, len(m.tags))
	for _, t := range m.tags {
		out = append(out, t)
	}
	return out, nil
}

func (m *memEventRepo) UpsertTag(_ context.Context, tag domain.Tag) (domain.Tag, error) {
	for _, existing := range m.tags {
		if existing.Slug == tag.Slug {
			return existing, nil
		}
	}
	m.tags[tag.ID] = tag
	return tag, nil
}

func (m *memEventRepo) DeleteEventTags(_ context.Context, eventID string) error {
	delete(m.eventTags, eventID)
	return nil
}

func (m *memEventRepo) InsertEventTag(_ context.Context, eventID, tagID string) error {
	m.eventTags[eventID] = append(m.eventTags[eventID], tagID)
	return nil
}

func (m *memEventRepo) ListEventTags(_ context.Context, eventID string) ([]domain.Tag, error) {
	ids := m.eventTags[eventID]
	out := make([]domain.Tag, 0, len(ids))
	for _, tid := range ids {
		if t, ok := m.tags[tid]; ok {
			out = append(out, t)
		}
	}
	return out, nil
}

func (m *memEventRepo) ListUserWritableOrganizations(_ context.Context, userID string) ([]string, error) {
	var out []string
	for _, mem := range m.st.members {
		if mem.UserID == userID && (mem.Role == domain.RoleOwner || mem.Role == domain.RoleStaff) {
			out = append(out, mem.OrganizationID)
		}
	}
	sort.Strings(out)
	return out, nil
}

func (m *memEventRepo) InsertEvent(_ context.Context, ev domain.Event) (domain.Event, error) {
	if _, taken := m.eventSlug[ev.Slug]; taken {
		return domain.Event{}, &domain.ConflictError{Code: "slug_taken", Message: "event slug is already taken"}
	}
	m.events[ev.ID] = ev
	m.eventSlug[ev.Slug] = ev.ID
	return ev, nil
}

func (m *memEventRepo) GetEventByID(_ context.Context, id string) (domain.EventDetails, error) {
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
		Event:        ev,
		Organization: m.st.orgs[ev.OrganizationID],
		Category:     cat,
		Tags:         tags,
		PriceSummary: domain.PriceSummary{IsFree: true},
	}, nil
}

func (m *memEventRepo) GetEventBySlug(ctx context.Context, slug string) (domain.EventDetails, error) {
	id, ok := m.eventSlug[slug]
	if !ok {
		return domain.EventDetails{}, domain.ErrNotFound
	}
	return m.GetEventByID(ctx, id)
}

func (m *memEventRepo) GetEventByIDForUpdate(_ context.Context, id string) (domain.Event, error) {
	ev, ok := m.events[id]
	if !ok {
		return domain.Event{}, domain.ErrNotFound
	}
	return ev, nil
}

func (m *memEventRepo) UpdateEvent(_ context.Context, ev domain.Event) (domain.Event, error) {
	cur, ok := m.events[ev.ID]
	if !ok {
		return domain.Event{}, domain.ErrNotFound
	}
	if otherID, taken := m.eventSlug[ev.Slug]; taken && otherID != ev.ID {
		return domain.Event{}, &domain.ConflictError{Code: "slug_taken", Message: "event slug is already taken"}
	}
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

func (m *memEventRepo) UpdateEventStatus(
	_ context.Context,
	eventID string,
	status domain.EventStatus,
	everPublished bool,
	publishedAt, unpublishedByAdminAt *time.Time,
	updatedAt time.Time,
) (domain.Event, error) {
	cur, ok := m.events[eventID]
	if !ok {
		return domain.Event{}, domain.ErrNotFound
	}
	cur.Status = status
	cur.EverPublished = everPublished
	cur.PublishedAt = publishedAt
	cur.UnpublishedByAdminAt = unpublishedByAdminAt
	cur.UpdatedAt = updatedAt
	m.events[eventID] = cur
	return cur, nil
}

func (m *memEventRepo) DeleteDraftEvent(_ context.Context, eventID string) (bool, error) {
	cur, ok := m.events[eventID]
	if !ok || !domain.CanDeleteEvent(cur.Status, cur.EverPublished) {
		return false, nil
	}
	delete(m.eventSlug, cur.Slug)
	delete(m.events, eventID)
	return true, nil
}

func (m *memEventRepo) ListOrganizationUpcomingEvents(_ context.Context, orgID string, now time.Time, statuses []domain.EventStatus, _ *time.Time, _ string, limit int) ([]domain.EventSummary, error) {
	allowed := make(map[domain.EventStatus]bool, len(statuses))
	for _, s := range statuses {
		allowed[s] = true
	}
	var out []domain.EventSummary
	for _, ev := range m.events {
		if ev.OrganizationID == orgID && !ev.EndsAt.Before(now) && allowed[ev.Status] {
			out = append(out, domain.EventSummary{
				ID: ev.ID, Slug: ev.Slug, Title: ev.Title, Status: ev.Status,
				StartsAt: ev.StartsAt, EndsAt: ev.EndsAt, Timezone: ev.Timezone,
				City: ev.City, Format: ev.Format, Organization: m.st.orgs[orgID],
				PriceSummary: domain.PriceSummary{IsFree: true},
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StartsAt.Before(out[j].StartsAt) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *memEventRepo) ListOrganizationPastEvents(_ context.Context, orgID string, now time.Time, statuses []domain.EventStatus, _ *time.Time, _ string, limit int) ([]domain.EventSummary, error) {
	allowed := make(map[domain.EventStatus]bool, len(statuses))
	for _, s := range statuses {
		allowed[s] = true
	}
	var out []domain.EventSummary
	for _, ev := range m.events {
		if ev.OrganizationID == orgID && ev.EndsAt.Before(now) && allowed[ev.Status] {
			out = append(out, domain.EventSummary{
				ID: ev.ID, Slug: ev.Slug, Title: ev.Title, Status: ev.Status,
				StartsAt: ev.StartsAt, EndsAt: ev.EndsAt, Timezone: ev.Timezone,
				City: ev.City, Format: ev.Format, Organization: m.st.orgs[orgID],
				PriceSummary: domain.PriceSummary{IsFree: true},
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StartsAt.After(out[j].StartsAt) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *memEventRepo) ListAdminEvents(_ context.Context, statusFilter *domain.EventStatus, _ *time.Time, _ string, limit int) ([]domain.AdminEventItem, error) {
	var out []domain.AdminEventItem
	for _, ev := range m.events {
		if statusFilter != nil && ev.Status != *statusFilter {
			continue
		}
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
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *memEventRepo) ListAdminUsers(_ context.Context, query *string, _ string, limit int) ([]domain.User, error) {
	var out []domain.User
	for _, u := range m.st.users {
		if query != nil && *query != "" {
			q := strings.ToLower(*query)
			if !strings.Contains(strings.ToLower(u.Email), q) && !strings.Contains(strings.ToLower(u.Name), q) {
				continue
			}
		}
		out = append(out, u)
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

type stubPresignStorage struct{}

func (stubPresignStorage) PresignPut(_ context.Context, objectKey, contentType string, _ int64, expiresAt time.Time) (app.PresignedUpload, error) {
	url := "http://localhost:8080/v1/uploads/local/" + objectKey
	return app.PresignedUpload{
		UploadURL:  url + "?sig=stub",
		Method:     "PUT",
		Headers:    map[string]string{"Content-Type": contentType},
		ExpiresAt:  expiresAt,
		CoverImage: domain.CoverImage{Thumb: url, Card: url, Full: url},
	}, nil
}

func TestEventUseCase_FirstEventOrgCreationLifecycleAdminAndUploads(t *testing.T) {
	ctx := context.Background()
	repo := newMemEventRepo()

	ownerID := "11111111-1111-7111-8111-111111111111"
	outsiderID := "22222222-2222-7222-8222-222222222222"
	adminID := "33333333-3333-7333-8333-333333333333"
	repo.addUser(ownerID, "owner@example.com", "Hanna")
	repo.addUser(outsiderID, "outsider@example.com", "Outsider")
	repo.addAdmin(adminID, "admin@example.com", "Admin")

	orgUC := app.NewOrgUseCase(repo.memOrgRepo, repo, nil, nil, app.OrgConfig{SecretPepper: "pepper"})
	eventUC := app.NewEventUseCase(repo, repo, orgUC, app.EventConfig{AppBaseURL: "http://localhost:3000"})

	start := time.Now().UTC().Add(24 * time.Hour)
	joinLink := "https://meet.example.com/room-1"
	orgHint := "Addis Go Community"

	// 1. First event with nil organization_id auto-creates org + owner role + draft event atomically.
	details, err := eventUC.CreateEvent(ctx, "corr-1", ownerID, app.CreateEventInput{
		OrganizationName: &orgHint,
		Title:            "Go Backend Meetup",
		Format:           "hybrid",
		StartsAt:         start,
		EndsAt:           start.Add(3 * time.Hour),
		OnlineURL:        &joinLink,
		Tags:             []string{"Go", "Backend"},
	})
	require.NoError(t, err)
	require.Equal(t, domain.EventDraft, details.Event.Status)
	require.Equal(t, "Addis Go Community", details.Organization.Name)
	require.Len(t, details.Tags, 2)
	require.Len(t, repo.st.outbox, 3, "org create + owner member_changed + event.created emitted")

	// 2. Draft is hidden from non-members; online_url hidden from non-members after publish.
	_, err = eventUC.GetEvent(ctx, outsiderID, details.Event.Slug)
	require.ErrorIs(t, err, domain.ErrNotFound)

	pub, err := eventUC.PublishEvent(ctx, "corr-pub", ownerID, details.Event.ID)
	require.NoError(t, err)
	require.Equal(t, domain.EventPublished, pub.Event.Status)
	require.True(t, pub.Event.EverPublished)

	pubView, err := eventUC.GetEvent(ctx, outsiderID, pub.Event.Slug)
	require.NoError(t, err)
	require.Nil(t, pubView.Event.OnlineURL, "non-members must not see secret online_url")

	memberView, err := eventUC.GetEvent(ctx, ownerID, pub.Event.Slug)
	require.NoError(t, err)
	require.NotNil(t, memberView.Event.OnlineURL)

	// 3. Non-admin cannot access admin unpublish; admin unpublish preserves ever_published & blocks delete.
	_, err = eventUC.AdminUnpublishEvent(ctx, "corr-adm-deny", outsiderID, pub.Event.ID)
	require.ErrorIs(t, err, domain.ErrForbidden)

	takenDown, err := eventUC.AdminUnpublishEvent(ctx, "corr-adm-ok", adminID, pub.Event.ID)
	require.NoError(t, err)
	require.Equal(t, domain.EventDraft, takenDown.Event.Status)
	require.True(t, takenDown.Event.EverPublished)
	require.NotNil(t, takenDown.Event.UnpublishedByAdminAt)

	err = eventUC.DeleteDraftEvent(ctx, ownerID, pub.Event.ID)
	var conflictErr *domain.ConflictError
	require.ErrorAs(t, err, &conflictErr)
	require.Equal(t, "event_not_deletable", conflictErr.Code)

	// 4. Draft that was never published can be deleted cleanly by owner.
	neverPub, err := eventUC.CreateEvent(ctx, "corr-2", ownerID, app.CreateEventInput{
		Title:    "Temporary Draft",
		Format:   "in_person",
		StartsAt: start.Add(48 * time.Hour),
		EndsAt:   start.Add(50 * time.Hour),
	})
	require.NoError(t, err)
	require.NoError(t, eventUC.DeleteDraftEvent(ctx, ownerID, neverPub.Event.ID))

	// 5. Multiple writable orgs require explicit organization_id when omitted.
	_, err = orgUC.CreateOrganization(ctx, "corr-org2", ownerID, "Second Club", "second-club")
	require.NoError(t, err)
	_, err = eventUC.CreateEvent(ctx, "corr-multi", ownerID, app.CreateEventInput{
		Title:    "Ambiguous Org Event",
		Format:   "in_person",
		StartsAt: start,
		EndsAt:   start.Add(time.Hour),
	})
	require.ErrorIs(t, err, domain.ErrValidation)

	// 6. UploadUseCase validates MIME & respects per-user rate limits cleanly.
	limiter := &stubOrgLimiter{}
	uploadUC := app.NewUploadUseCase(stubPresignStorage{}, limiter, app.UploadConfig{UserLimit: 1})
	p, err := uploadUC.Presign(ctx, ownerID, "image/jpeg", 2048)
	require.NoError(t, err)
	require.Equal(t, "PUT", p.Method)

	var rlErr *domain.RateLimitError
	_, err = uploadUC.Presign(ctx, ownerID, "image/jpeg", 2048)
	require.ErrorAs(t, err, &rlErr)

	// 7. CreateEvent enforces per-user rate limits cleanly without breaking other users.
	limitedEventUC := app.NewEventUseCase(repo, repo, orgUC, app.EventConfig{
		AppBaseURL:       "http://localhost:3000",
		Limiter:          limiter,
		CreateUserLimit:  1,
		CreateUserWindow: time.Hour,
	})
	otherUserID := "44444444-4444-7444-8444-444444444444"
	repo.addUser(otherUserID, "other@example.com", "Other")
	_, err = limitedEventUC.CreateEvent(ctx, "corr-rl-1", otherUserID, app.CreateEventInput{
		Title:    "First Allowed Event",
		Format:   "in_person",
		StartsAt: start,
		EndsAt:   start.Add(time.Hour),
	})
	require.NoError(t, err)
	_, err = limitedEventUC.CreateEvent(ctx, "corr-rl-2", otherUserID, app.CreateEventInput{
		Title:    "Second Blocked Event",
		Format:   "in_person",
		StartsAt: start,
		EndsAt:   start.Add(time.Hour),
	})
	require.ErrorAs(t, err, &rlErr)
	require.Positive(t, rlErr.RetryAfter)
}
