package domain_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"event-platform/services/core/internal/domain"
)

func TestRoleHierarchyAndInviteRoles(t *testing.T) {
	require.True(t, domain.HasMinRole(domain.RoleOwner, domain.RoleOwner))
	require.True(t, domain.HasMinRole(domain.RoleOwner, domain.RoleStaff))
	require.True(t, domain.HasMinRole(domain.RoleOwner, domain.RoleCheckin))
	require.True(t, domain.HasMinRole(domain.RoleStaff, domain.RoleCheckin))
	require.False(t, domain.HasMinRole(domain.RoleStaff, domain.RoleOwner))
	require.False(t, domain.HasMinRole(domain.RoleCheckin, domain.RoleStaff))
	require.False(t, domain.HasMinRole(domain.OrgRole("unknown"), domain.RoleCheckin))

	r, err := domain.ParseInviteRole("checkin")
	require.NoError(t, err)
	require.Equal(t, domain.RoleCheckin, r)

	_, err = domain.ParseInviteRole("owner")
	require.ErrorIs(t, err, domain.ErrValidation)
}

func TestNormalizeSlugAndURL(t *testing.T) {
	slug, err := domain.NormalizeSlug(" CSEC-ASTU ")
	require.NoError(t, err)
	require.Equal(t, "csec-astu", slug)

	for _, bad := range []string{
		"a", "-bad", "bad-", "bad--slug", "bad_slug", "has space",
		"admin", "api", "events", "healthz", "invitations", "login", "me", "new", "organizations", "readyz", "v1",
	} {
		_, err := domain.NormalizeSlug(bad)
		require.ErrorIs(t, err, domain.ErrValidation, "slug: %q", bad)
	}

	require.Equal(t, "csec-astu-club", domain.Slugify("CSEC ASTU Club!"))

	badURL := "javascript:alert(1)"
	_, err = domain.NormalizeOptionalHTTPURL(&badURL, "logo_url")
	require.ErrorIs(t, err, domain.ErrValidation)

	goodURL := "https://cdn.example.com/logo.png"
	u, err := domain.NormalizeOptionalHTTPURL(&goodURL, "logo_url")
	require.NoError(t, err)
	require.Equal(t, goodURL, *u)
}

func TestClassifyInvitationStatus(t *testing.T) {
	now := time.Unix(1700000000, 0).UTC()
	past := now.Add(-time.Minute)
	future := now.Add(time.Hour)

	require.Equal(t, domain.InvitationPending, domain.ClassifyInvitationStatus(future, nil, nil, now))
	require.Equal(t, domain.InvitationExpired, domain.ClassifyInvitationStatus(past, nil, nil, now))
	require.Equal(t, domain.InvitationAccepted, domain.ClassifyInvitationStatus(future, &now, nil, now))
	require.Equal(t, domain.InvitationRevoked, domain.ClassifyInvitationStatus(future, nil, &now, now))
}
