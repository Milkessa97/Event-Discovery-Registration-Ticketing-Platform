package app_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"event-platform/services/ticketing/internal/app"
	"event-platform/services/ticketing/internal/domain"
)

type memTicketingRepo struct {
	orgs        map[string]domain.OrganizationRM
	members     map[string]domain.OrganizationMemberRM
	events      map[string]domain.EventRM
	users       map[string]domain.UserRM
	ticketTypes map[string]domain.TicketType
	settings    map[string]domain.RegistrationSettings
	questions   map[string][]domain.RegistrationQuestion
}

func newMemTicketingRepo() *memTicketingRepo {
	return &memTicketingRepo{
		orgs:        make(map[string]domain.OrganizationRM),
		members:     make(map[string]domain.OrganizationMemberRM),
		events:      make(map[string]domain.EventRM),
		users:       make(map[string]domain.UserRM),
		ticketTypes: make(map[string]domain.TicketType),
		settings:    make(map[string]domain.RegistrationSettings),
		questions:   make(map[string][]domain.RegistrationQuestion),
	}
}

func (m *memTicketingRepo) RunInTx(ctx context.Context, fn func(context.Context, app.CatalogRepo) error) error {
	return fn(ctx, m)
}

func (m *memTicketingRepo) UpsertOrganizationRM(_ context.Context, org domain.OrganizationRM) error {
	if cur, ok := m.orgs[org.OrganizationID]; ok && org.UpdatedAt.Before(cur.UpdatedAt) {
		return nil
	}
	m.orgs[org.OrganizationID] = org
	return nil
}

func (m *memTicketingRepo) GetOrganizationRMByID(_ context.Context, orgID string) (domain.OrganizationRM, error) {
	o, ok := m.orgs[orgID]
	if !ok {
		return domain.OrganizationRM{}, domain.ErrNotFound
	}
	return o, nil
}

func (m *memTicketingRepo) UpsertOrganizationMemberRM(_ context.Context, member domain.OrganizationMemberRM) error {
	k := member.OrganizationID + ":" + member.UserID
	if cur, ok := m.members[k]; ok && member.UpdatedAt.Before(cur.UpdatedAt) {
		return nil
	}
	m.members[k] = member
	return nil
}

func (m *memTicketingRepo) DeleteOrganizationMemberRM(_ context.Context, orgID, userID string, updatedAt time.Time) error {
	k := orgID + ":" + userID
	if cur, ok := m.members[k]; ok && !cur.UpdatedAt.After(updatedAt) {
		delete(m.members, k)
	}
	return nil
}

func (m *memTicketingRepo) GetOrganizationMemberRM(_ context.Context, orgID, userID string) (domain.OrganizationMemberRM, error) {
	mem, ok := m.members[orgID+":"+userID]
	if !ok {
		return domain.OrganizationMemberRM{}, domain.ErrNotFound
	}
	return mem, nil
}

func (m *memTicketingRepo) UpsertEventRM(_ context.Context, ev domain.EventRM) error {
	if cur, ok := m.events[ev.EventID]; ok && ev.UpdatedAt.Before(cur.UpdatedAt) {
		return nil
	}
	m.events[ev.EventID] = ev
	return nil
}

func (m *memTicketingRepo) UpsertEventRMStatus(_ context.Context, eventID, orgID, slug, title string, status domain.EventStatus, startsAt, updatedAt time.Time) error {
	if cur, ok := m.events[eventID]; ok {
		if updatedAt.Before(cur.UpdatedAt) {
			return nil
		}
		cur.Status = status
		cur.UpdatedAt = updatedAt
		m.events[eventID] = cur
		return nil
	}
	m.events[eventID] = domain.EventRM{
		EventID: eventID, OrganizationID: orgID, Slug: slug, Title: title,
		Status: status, StartsAt: startsAt, EndsAt: startsAt, Timezone: "Africa/Addis_Ababa", UpdatedAt: updatedAt,
	}
	return nil
}

func (m *memTicketingRepo) GetEventRMByID(_ context.Context, eventID string) (domain.EventRM, error) {
	ev, ok := m.events[eventID]
	if !ok {
		return domain.EventRM{}, domain.ErrNotFound
	}
	return ev, nil
}

func (m *memTicketingRepo) UpsertUserRM(_ context.Context, u domain.UserRM) error {
	m.users[u.UserID] = u
	return nil
}

func (m *memTicketingRepo) ListTicketTypesByEvent(_ context.Context, eventID string) ([]domain.TicketType, error) {
	var out []domain.TicketType
	for _, tt := range m.ticketTypes {
		if tt.EventID == eventID {
			out = append(out, tt)
		}
	}
	return out, nil
}

func (m *memTicketingRepo) GetTicketTypeByIDForUpdate(_ context.Context, ticketTypeID string) (domain.TicketType, error) {
	tt, ok := m.ticketTypes[ticketTypeID]
	if !ok {
		return domain.TicketType{}, domain.ErrNotFound
	}
	return tt, nil
}

func (m *memTicketingRepo) InsertTicketType(_ context.Context, tt domain.TicketType) (domain.TicketType, error) {
	m.ticketTypes[tt.ID] = tt
	return tt, nil
}

func (m *memTicketingRepo) UpdateTicketType(_ context.Context, tt domain.TicketType) (domain.TicketType, error) {
	m.ticketTypes[tt.ID] = tt
	return tt, nil
}

func (m *memTicketingRepo) DeleteTicketTypeIfUnused(_ context.Context, ticketTypeID string) (bool, error) {
	tt, ok := m.ticketTypes[ticketTypeID]
	if !ok || tt.SoldCount > 0 || tt.HeldCount > 0 {
		return false, nil
	}
	delete(m.ticketTypes, ticketTypeID)
	return true, nil
}

func (m *memTicketingRepo) GetRegistrationSettings(_ context.Context, eventID string) (domain.RegistrationSettings, error) {
	s, ok := m.settings[eventID]
	if !ok {
		return domain.RegistrationSettings{}, domain.ErrNotFound
	}
	return s, nil
}

func (m *memTicketingRepo) UpsertRegistrationSettings(_ context.Context, s domain.RegistrationSettings) (domain.RegistrationSettings, error) {
	m.settings[s.EventID] = s
	return s, nil
}

func (m *memTicketingRepo) ListRegistrationQuestions(_ context.Context, eventID string) ([]domain.RegistrationQuestion, error) {
	return m.questions[eventID], nil
}

func (m *memTicketingRepo) ReplaceRegistrationQuestions(_ context.Context, eventID string, questions []domain.RegistrationQuestion) ([]domain.RegistrationQuestion, error) {
	m.questions[eventID] = questions
	return questions, nil
}

func TestReadModelSyncAndCatalogRBAC(t *testing.T) {
	ctx := context.Background()
	repo := newMemTicketingRepo()
	syncUC := app.NewReadModelSyncUseCase(nil)
	catalogUC := app.NewCatalogUseCase(repo, repo, app.CatalogConfig{AllowPaidTickets: false})

	orgID := "11111111-1111-7111-8111-111111111111"
	staffID := "22222222-2222-7222-8222-222222222222"
	checkinID := "33333333-3333-7333-8333-333333333333"
	eventID := "44444444-4444-7444-8444-444444444444"
	t0 := time.Now().UTC()

	// Sync org + staff + checkin + draft event.
	mustSync := func(evtType string, payload any) {
		raw, _ := json.Marshal(payload)
		require.NoError(t, syncUC.HandleInTx(ctx, repo, app.IncomingEvent{
			ID:   "55555555-5555-7555-8555-555555555555",
			Type: evtType,
			Time: t0,
			Data: raw,
		}))
	}

	mustSync("core.organization.created", map[string]any{
		"organization_id": orgID, "slug": "csec", "name": "CSEC", "verified": false, "created_at": t0,
	})
	roleStaff := "staff"
	mustSync("core.organization.member_changed", map[string]any{
		"organization_id": orgID, "user_id": staffID, "action": "added", "role": roleStaff, "changed_at": t0,
	})
	roleCheckin := "checkin"
	mustSync("core.organization.member_changed", map[string]any{
		"organization_id": orgID, "user_id": checkinID, "action": "added", "role": roleCheckin, "changed_at": t0,
	})
	mustSync("core.event.created", map[string]any{
		"event_id": eventID, "organization_id": orgID, "slug": "go-lab", "title": "Go Lab",
		"status": "draft", "starts_at": t0.Add(24 * time.Hour), "ends_at": t0.Add(26 * time.Hour),
		"timezone": "Africa/Addis_Ababa", "created_at": t0,
	})

	// Check-in staff cannot create ticket types; staff can while still draft.
	_, err := catalogUC.CreateTicketType(ctx, checkinID, eventID, app.CreateTicketTypeInput{Name: "General"})
	require.ErrorIs(t, err, domain.ErrForbidden)

	cap20 := int32(20)
	tt, err := catalogUC.CreateTicketType(ctx, staffID, eventID, app.CreateTicketTypeInput{Name: "General", Capacity: &cap20})
	require.NoError(t, err)

	// Paid ticket types are rejected in P1 free-flow.
	paidAmt := int64(15000)
	_, err = catalogUC.CreateTicketType(ctx, staffID, eventID, app.CreateTicketTypeInput{Name: "VIP", PriceAmountMinor: &paidAmt})
	var cErr *domain.ConflictError
	require.ErrorAs(t, err, &cErr)
	require.Equal(t, "paid_tickets_disabled", cErr.Code)

	// Draft ticket types hidden from anonymous callers, visible to org members.
	_, _, err = catalogUC.ListPublicTicketTypes(ctx, "", eventID)
	require.ErrorIs(t, err, domain.ErrNotFound)

	items, _, err := catalogUC.ListPublicTicketTypes(ctx, staffID, eventID)
	require.NoError(t, err)
	require.Len(t, items, 1)

	// Removing staff member in core revokes organizer write access cleanly.
	mustSync("core.organization.member_changed", map[string]any{
		"organization_id": orgID, "user_id": staffID, "action": "removed", "changed_at": t0.Add(time.Minute),
	})
	_, err = catalogUC.CreateTicketType(ctx, staffID, eventID, app.CreateTicketTypeInput{Name: "Late Tier"})
	require.ErrorIs(t, err, domain.ErrForbidden)

	// Older re-add event at t0 - 1m must NOT revive removed membership or wipe newer re-add at t0 + 2m.
	mustSync("core.organization.member_changed", map[string]any{
		"organization_id": orgID, "user_id": staffID, "action": "added", "role": roleStaff, "changed_at": t0.Add(2 * time.Minute),
	})
	mustSync("core.organization.member_changed", map[string]any{
		"organization_id": orgID, "user_id": staffID, "action": "removed", "changed_at": t0.Add(-time.Minute),
	})
	_, err = catalogUC.PutRegistrationSettings(ctx, staffID, eventID, "approval", &cap20, true)
	require.NoError(t, err)

	// Delete blocked when ticket type has sold/held seats.
	stored := repo.ticketTypes[tt.ID]
	stored.SoldCount = 1
	repo.ticketTypes[tt.ID] = stored
	err = catalogUC.DeleteTicketType(ctx, staffID, tt.ID)
	require.ErrorAs(t, err, &cErr)
	require.Equal(t, "ticket_type_in_use", cErr.Code)
}
