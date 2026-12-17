package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"event-platform/services/core/internal/app"
	"event-platform/services/core/internal/domain"
)

type memOrgState struct {
	users       map[string]domain.User
	usersEmail  map[string]string
	orgs        map[string]domain.Organization
	slugs       map[string]string
	members     map[string]domain.OrganizationMember // orgID:userID
	invitations map[string]domain.OrganizationInvitation
	follows     map[string]time.Time // userID:orgID
	outbox      []app.OutboxEvent
}

func newMemOrgState() *memOrgState {
	return &memOrgState{
		users:       make(map[string]domain.User),
		usersEmail:  make(map[string]string),
		orgs:        make(map[string]domain.Organization),
		slugs:       make(map[string]string),
		members:     make(map[string]domain.OrganizationMember),
		invitations: make(map[string]domain.OrganizationInvitation),
		follows:     make(map[string]time.Time),
	}
}

type memOrgRepo struct {
	st *memOrgState
}

func (m *memOrgRepo) RunInTx(ctx context.Context, fn func(context.Context, app.OrgRepo) error) error {
	return fn(ctx, m)
}

func (m *memOrgRepo) addUser(id, email, name string) {
	m.st.users[id] = domain.User{ID: id, Email: email, Name: name}
	m.st.usersEmail[email] = id
}

func (m *memOrgRepo) GetUserByID(_ context.Context, id string) (domain.User, error) {
	u, ok := m.st.users[id]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return u, nil
}

func (m *memOrgRepo) GetUserByEmail(_ context.Context, email string) (domain.User, error) {
	id, ok := m.st.usersEmail[email]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return m.st.users[id], nil
}

func (m *memOrgRepo) InsertOrganization(_ context.Context, org domain.Organization) (domain.Organization, error) {
	if _, exists := m.st.slugs[org.Slug]; exists {
		return domain.Organization{}, &domain.ConflictError{Code: "slug_taken", Message: "slug exists"}
	}
	m.st.orgs[org.ID] = org
	m.st.slugs[org.Slug] = org.ID
	return org, nil
}

func (m *memOrgRepo) GetOrganizationByID(_ context.Context, id string) (domain.Organization, error) {
	org, ok := m.st.orgs[id]
	if !ok {
		return domain.Organization{}, domain.ErrNotFound
	}
	return org, nil
}

func (m *memOrgRepo) GetOrganizationByIDForUpdate(ctx context.Context, id string) (domain.Organization, error) {
	return m.GetOrganizationByID(ctx, id)
}

func (m *memOrgRepo) GetOrganizationBySlug(_ context.Context, slug string) (domain.Organization, error) {
	id, ok := m.st.slugs[slug]
	if !ok {
		return domain.Organization{}, domain.ErrNotFound
	}
	return m.st.orgs[id], nil
}

func (m *memOrgRepo) UpdateOrganization(_ context.Context, orgID, slug, name, description string, logoURL *string, updatedAt time.Time) (domain.Organization, error) {
	org, ok := m.st.orgs[orgID]
	if !ok {
		return domain.Organization{}, domain.ErrNotFound
	}
	if existingID, taken := m.st.slugs[slug]; taken && existingID != orgID {
		return domain.Organization{}, &domain.ConflictError{Code: "slug_taken", Message: "slug exists"}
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

func (m *memOrgRepo) CountOrganizationFollowers(_ context.Context, orgID string) (int64, error) {
	var count int64
	for k := range m.st.follows {
		if strings.HasSuffix(k, ":"+orgID) {
			count++
		}
	}
	return count, nil
}

func (m *memOrgRepo) CountOrganizationUpcomingPublishedEvents(_ context.Context, _ string, _ time.Time) (int64, error) {
	return 0, nil
}

func (m *memOrgRepo) GetOrganizationFeaturedEvent(_ context.Context, _ string, _ time.Time) (*domain.EventSummary, error) {
	return nil, domain.ErrNotFound
}

func (m *memOrgRepo) IsUserFollowingOrganization(_ context.Context, userID, orgID string) (bool, error) {
	_, ok := m.st.follows[userID+":"+orgID]
	return ok, nil
}

func (m *memOrgRepo) InsertOrganizationMember(_ context.Context, mem domain.OrganizationMember) error {
	m.st.members[mem.OrganizationID+":"+mem.UserID] = mem
	return nil
}

func (m *memOrgRepo) GetOrganizationMember(_ context.Context, orgID, userID string) (domain.OrganizationMember, error) {
	mem, ok := m.st.members[orgID+":"+userID]
	if !ok {
		return domain.OrganizationMember{}, domain.ErrNotFound
	}
	return mem, nil
}

func (m *memOrgRepo) ListMyOrganizations(_ context.Context, userID, _ string, _ int) ([]domain.MyOrganization, error) {
	var out []domain.MyOrganization
	for _, mem := range m.st.members {
		if mem.UserID == userID {
			out = append(out, domain.MyOrganization{Organization: m.st.orgs[mem.OrganizationID], Role: mem.Role})
		}
	}
	return out, nil
}

func (m *memOrgRepo) ListOrganizationMembers(_ context.Context, orgID string) ([]domain.MemberDetails, error) {
	var out []domain.MemberDetails
	for _, mem := range m.st.members {
		if mem.OrganizationID == orgID {
			u := m.st.users[mem.UserID]
			out = append(out, domain.MemberDetails{UserID: u.ID, Email: u.Email, Name: u.Name, Role: mem.Role, CreatedAt: mem.CreatedAt})
		}
	}
	return out, nil
}

func (m *memOrgRepo) CountOrganizationOwners(_ context.Context, orgID string) (int64, error) {
	var c int64
	for _, mem := range m.st.members {
		if mem.OrganizationID == orgID && mem.Role == domain.RoleOwner {
			c++
		}
	}
	return c, nil
}

func (m *memOrgRepo) DeleteOrganizationMember(_ context.Context, orgID, userID string) (bool, error) {
	key := orgID + ":" + userID
	if _, ok := m.st.members[key]; !ok {
		return false, nil
	}
	delete(m.st.members, key)
	return true, nil
}

func (m *memOrgRepo) InsertOrganizationInvitation(_ context.Context, inv domain.OrganizationInvitation) (domain.OrganizationInvitation, error) {
	m.st.invitations[inv.ID] = inv
	return inv, nil
}

func (m *memOrgRepo) RevokeExpiredInvitationsForEmail(_ context.Context, orgID, email string, now time.Time) error {
	for id, inv := range m.st.invitations {
		if inv.OrganizationID == orgID && inv.Email == email && inv.AcceptedAt == nil && inv.RevokedAt == nil && !inv.ExpiresAt.After(now) {
			t := now
			inv.RevokedAt = &t
			m.st.invitations[id] = inv
		}
	}
	return nil
}

func (m *memOrgRepo) ListPendingOrganizationInvitations(_ context.Context, orgID string, now time.Time) ([]domain.OrganizationInvitation, error) {
	var out []domain.OrganizationInvitation
	for _, inv := range m.st.invitations {
		if inv.OrganizationID == orgID && domain.ClassifyInvitationStatus(inv.ExpiresAt, inv.AcceptedAt, inv.RevokedAt, now) == domain.InvitationPending {
			out = append(out, inv)
		}
	}
	return out, nil
}

func (m *memOrgRepo) RevokeOrganizationInvitation(_ context.Context, invitationID, orgID string, now time.Time) (bool, error) {
	inv, ok := m.st.invitations[invitationID]
	if !ok || inv.OrganizationID != orgID || inv.AcceptedAt != nil || inv.RevokedAt != nil {
		return false, nil
	}
	inv.RevokedAt = &now
	m.st.invitations[invitationID] = inv
	return true, nil
}

func (m *memOrgRepo) GetInvitationPreviewByTokenHash(_ context.Context, tokenHash string, now time.Time) (domain.InvitationPreview, error) {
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

func (m *memOrgRepo) LockInvitationByTokenHash(_ context.Context, tokenHash string) (domain.OrganizationInvitation, error) {
	for _, inv := range m.st.invitations {
		if inv.TokenHash == tokenHash {
			return inv, nil
		}
	}
	return domain.OrganizationInvitation{}, domain.ErrNotFound
}

func (m *memOrgRepo) MarkInvitationAccepted(_ context.Context, invitationID string, now time.Time) (bool, error) {
	inv, ok := m.st.invitations[invitationID]
	if !ok || inv.AcceptedAt != nil || inv.RevokedAt != nil {
		return false, nil
	}
	inv.AcceptedAt = &now
	m.st.invitations[invitationID] = inv
	return true, nil
}

func (m *memOrgRepo) InsertOrganizationFollow(_ context.Context, userID, orgID string, now time.Time) (bool, error) {
	key := userID + ":" + orgID
	if _, exists := m.st.follows[key]; exists {
		return false, nil
	}
	m.st.follows[key] = now
	return true, nil
}

func (m *memOrgRepo) DeleteOrganizationFollow(_ context.Context, userID, orgID string) (bool, error) {
	key := userID + ":" + orgID
	if _, exists := m.st.follows[key]; !exists {
		return false, nil
	}
	delete(m.st.follows, key)
	return true, nil
}

func (m *memOrgRepo) ListMyFollowingOrganizations(_ context.Context, userID, _ string, _ int) ([]domain.FollowedOrganization, error) {
	var out []domain.FollowedOrganization
	for k, followedAt := range m.st.follows {
		if strings.HasPrefix(k, userID+":") {
			orgID := strings.TrimPrefix(k, userID+":")
			out = append(out, domain.FollowedOrganization{Organization: m.st.orgs[orgID], FollowedAt: followedAt})
		}
	}
	return out, nil
}

func (m *memOrgRepo) SaveOutboxEvent(_ context.Context, evt app.OutboxEvent) error {
	m.st.outbox = append(m.st.outbox, evt)
	return nil
}

type fakeInviteMailer struct {
	err  error
	sent []struct {
		to        string
		inviteURL string
	}
}

func (f *fakeInviteMailer) SendOrganizationInvitation(_ context.Context, toEmail, _ string, _ domain.OrgRole, inviteURL string, _ time.Time) error {
	if f.err != nil {
		return f.err
	}
	f.sent = append(f.sent, struct {
		to        string
		inviteURL string
	}{to: toEmail, inviteURL: inviteURL})
	return nil
}

type stubOrgLimiter struct {
	err    error
	counts map[string]int
}

func (s *stubOrgLimiter) Allow(_ context.Context, route, subject string, limit int, window time.Duration) (bool, time.Duration, error) {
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

func TestOrgUseCase_RBACInvitationsLastOwnerAndFollows(t *testing.T) {
	ctx := context.Background()
	st := newMemOrgState()
	repo := &memOrgRepo{st: st}
	ownerID := "11111111-1111-7111-8111-111111111111"
	staffID := "22222222-2222-7222-8222-222222222222"
	otherID := "33333333-3333-7333-8333-333333333333"
	repo.addUser(ownerID, "owner@example.com", "Owner")
	repo.addUser(staffID, "staff@example.com", "Staff")
	repo.addUser(otherID, "other@example.com", "Other")

	mailer := &fakeInviteMailer{}
	uc := app.NewOrgUseCase(repo, repo, mailer, nil, app.OrgConfig{
		SecretPepper: "org-test-pepper",
		AppBaseURL:   "http://localhost:3000",
	})

	// 1. Create org -> assigns owner and emits created + member_changed
	org, err := uc.CreateOrganization(ctx, "c1", ownerID, "CSEC ASTU", "csec-astu")
	require.NoError(t, err)
	require.Equal(t, "csec-astu", org.Slug)
	require.Len(t, st.outbox, 2)

	// 2. Last owner cannot remove self
	err = uc.RemoveOrLeaveMember(ctx, "c2", ownerID, org.ID, "me")
	require.ErrorIs(t, err, domain.ErrConflict)

	// 3. Non-owner cannot invite
	_, err = uc.CreateInvitation(ctx, otherID, org.ID, "staff@example.com", domain.RoleStaff, "10.0.0.1")
	require.ErrorIs(t, err, domain.ErrForbidden)

	// 4. Owner invites staff -> raw token only in mailed URL, hashed in DB
	inv, err := uc.CreateInvitation(ctx, ownerID, org.ID, "staff@example.com", domain.RoleStaff, "10.0.0.1")
	require.NoError(t, err)
	require.Len(t, mailer.sent, 1)
	rawToken := strings.TrimPrefix(mailer.sent[0].inviteURL, "http://localhost:3000/invitations/")
	require.NotEqual(t, rawToken, inv.TokenHash)

	// 5. Wrong email cannot accept
	_, err = uc.AcceptInvitation(ctx, "c3", otherID, rawToken, "10.0.0.2")
	require.ErrorIs(t, err, domain.ErrForbidden)

	// 6. Correct email accepts; replay rejected; staff cannot remove owner
	joined, err := uc.AcceptInvitation(ctx, "c4", staffID, rawToken, "10.0.0.3")
	require.NoError(t, err)
	require.Equal(t, domain.RoleStaff, joined.Role)

	_, err = uc.AcceptInvitation(ctx, "c5", staffID, rawToken, "10.0.0.3")
	require.ErrorIs(t, err, domain.ErrConflict)

	err = uc.RemoveOrLeaveMember(ctx, "c6", staffID, org.ID, ownerID)
	require.ErrorIs(t, err, domain.ErrForbidden)

	// 7. Follow / Unfollow are idempotent and only emit events on actual changes
	outboxBefore := len(st.outbox)
	fs1, err := uc.FollowOrganization(ctx, "c7", otherID, org.ID)
	require.NoError(t, err)
	require.True(t, fs1.Following)
	require.Equal(t, int64(1), fs1.FollowerCount)
	require.Len(t, st.outbox, outboxBefore+1)

	fs2, err := uc.FollowOrganization(ctx, "c8", otherID, org.ID)
	require.NoError(t, err)
	require.Equal(t, int64(1), fs2.FollowerCount)
	require.Len(t, st.outbox, outboxBefore+1, "duplicate PUT follow must not emit duplicate event")

	fs3, err := uc.UnfollowOrganization(ctx, "c9", otherID, org.ID)
	require.NoError(t, err)
	require.False(t, fs3.Following)
	require.Equal(t, int64(0), fs3.FollowerCount)
	require.Len(t, st.outbox, outboxBefore+2)
}

func TestOrgUseCase_ExpiredInviteMailFailureCompensationAndLimits(t *testing.T) {
	ctx := context.Background()
	st := newMemOrgState()
	repo := &memOrgRepo{st: st}
	ownerID := "11111111-1111-7111-8111-111111111111"
	staffID := "22222222-2222-7222-8222-222222222222"
	repo.addUser(ownerID, "owner@example.com", "Owner")
	repo.addUser(staffID, "staff@example.com", "Staff")

	mailer := &fakeInviteMailer{err: errors.New("smtp unavailable")}
	limiter := &stubOrgLimiter{}
	uc := app.NewOrgUseCase(repo, repo, mailer, limiter, app.OrgConfig{
		SecretPepper:         "org-test-pepper",
		AppBaseURL:           "http://localhost:3000",
		InviteOrgLimit:       10,
		InviteTargetLimit:    2,
		InviteIPLimit:        10,
		InvitePreviewIPLimit: 2,
		InviteAcceptIPLimit:  2,
	})

	org, err := uc.CreateOrganization(ctx, "c0", ownerID, "Dev Club", "dev-club")
	require.NoError(t, err)

	// 1. Seed an expired unrevoked invitation; creating a new invite auto-revokes it and continues.
	past := time.Now().UTC().Add(-time.Hour)
	_, err = repo.InsertOrganizationInvitation(ctx, domain.OrganizationInvitation{
		ID:             "99999999-9999-7999-8999-999999999999",
		OrganizationID: org.ID,
		Email:          "staff@example.com",
		Role:           domain.RoleStaff,
		TokenHash:      "expired-hash",
		InvitedBy:      ownerID,
		ExpiresAt:      past,
		CreatedAt:      past.Add(-time.Hour),
	})
	require.NoError(t, err)

	// 2. Mail delivery failure compensates by revoking the freshly created invite so retry works.
	_, err = uc.CreateInvitation(ctx, ownerID, org.ID, "staff@example.com", domain.RoleStaff, "198.51.100.1")
	require.ErrorContains(t, err, "send organization invitation email")
	require.NotNil(t, st.invitations["99999999-9999-7999-8999-999999999999"].RevokedAt)

	pending, err := uc.ListPendingInvitations(ctx, ownerID, org.ID)
	require.NoError(t, err)
	require.Empty(t, pending, "compensated invite must not remain pending")

	// 3. Retry succeeds once mailer recovers, and 3rd send to same target hits RateLimitError (limit 2).
	mailer.err = nil
	_, err = uc.CreateInvitation(ctx, ownerID, org.ID, "staff@example.com", domain.RoleStaff, "198.51.100.1")
	require.NoError(t, err)
	pending, err = uc.ListPendingInvitations(ctx, ownerID, org.ID)
	require.NoError(t, err)
	require.Len(t, pending, 1)

	_, err = uc.CreateInvitation(ctx, ownerID, org.ID, "staff@example.com", domain.RoleStaff, "198.51.100.1")
	var rlErr *domain.RateLimitError
	require.ErrorAs(t, err, &rlErr)

	// 4. PreviewInvitation and AcceptInvitation enforce per-IP rate limits and fail open on Redis error.
	rawToken := strings.TrimPrefix(mailer.sent[0].inviteURL, "http://localhost:3000/invitations/")
	_, err = uc.PreviewInvitation(ctx, rawToken, "198.51.100.9")
	require.NoError(t, err)
	_, err = uc.PreviewInvitation(ctx, rawToken, "198.51.100.9")
	require.NoError(t, err)
	_, err = uc.PreviewInvitation(ctx, rawToken, "198.51.100.9")
	require.ErrorAs(t, err, &rlErr)

	// Fail open when limiter errors during PreviewInvitation.
	limiter.err = errors.New("redis connection refused")
	preview, err := uc.PreviewInvitation(ctx, rawToken, "198.51.100.9")
	require.NoError(t, err)
	require.Equal(t, domain.InvitationPending, preview.Status)
}
