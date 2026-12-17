package domain

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Additional authorization and domain state errors mapped cleanly to HTTP ProblemError responses.
var (
	ErrUnauthorized = errors.New("unauthorized")
	ErrForbidden    = errors.New("forbidden")
	ErrConflict     = errors.New("conflict")
)

// ConflictError attaches a stable machine-readable error code (e.g. "last_owner", "slug_taken")
// so API clients and the frontend can distinguish 409 conflicts deterministically.
type ConflictError struct {
	Code    string
	Message string
}

func (e *ConflictError) Error() string {
	return ErrConflict.Error() + ": " + e.Message
}

func (e *ConflictError) Unwrap() error {
	return ErrConflict
}

// OrgRole defines organization-scoped RBAC roles stored in organization_members.
type OrgRole string

const (
	RoleOwner   OrgRole = "owner"
	RoleStaff   OrgRole = "staff"
	RoleCheckin OrgRole = "checkin"
)

// RoleRank maps roles to comparable privilege levels (owner > staff > checkin).
func RoleRank(role OrgRole) int {
	switch role {
	case RoleOwner:
		return 3
	case RoleStaff:
		return 2
	case RoleCheckin:
		return 1
	default:
		return 0
	}
}

// HasMinRole returns true if actual meets or exceeds required privilege.
func HasMinRole(actual, required OrgRole) bool {
	return RoleRank(actual) > 0 && RoleRank(actual) >= RoleRank(required)
}

// ParseInviteRole restricts email invitations to staff or checkin (a second owner is not
// directly invited via link per API-CONTRACT-DRAFT.md §2).
func ParseInviteRole(raw string) (OrgRole, error) {
	switch OrgRole(strings.TrimSpace(raw)) {
	case RoleStaff:
		return RoleStaff, nil
	case RoleCheckin:
		return RoleCheckin, nil
	default:
		return "", fmt.Errorf("%w: invitation role must be staff or checkin", ErrValidation)
	}
}

// Organization represents an event-hosting community or club profile.
type Organization struct {
	ID          string
	Slug        string
	Name        string
	Description string
	LogoURL     *string
	Verified    bool
	CreatedBy   string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// OrganizationMember links a user to an organization with a specific OrgRole.
type OrganizationMember struct {
	OrganizationID string
	UserID         string
	Role           OrgRole
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// MemberDetails combines membership metadata with user display fields for owner listings.
type MemberDetails struct {
	UserID    string
	Email     string
	Name      string
	Role      OrgRole
	CreatedAt time.Time
}

// MyOrganization pairs an Organization with the caller's role inside it.
type MyOrganization struct {
	Organization Organization
	Role         OrgRole
}

// FollowedOrganization pairs public org metadata with follower count and follow timestamp.
type FollowedOrganization struct {
	Organization  Organization
	FollowerCount int64
	FollowedAt    time.Time
}

// OrganizationPage represents GET /v1/organizations/{id} public home page data.
type OrganizationPage struct {
	Organization  Organization
	FollowerCount int64
	UpcomingCount int64
	FeaturedEvent *EventSummary
	MyFollow      bool
}

// InvitationStatus classifies the lifecycle state of an organization invitation.
type InvitationStatus string

const (
	InvitationPending  InvitationStatus = "pending"
	InvitationAccepted InvitationStatus = "accepted"
	InvitationRevoked  InvitationStatus = "revoked"
	InvitationExpired  InvitationStatus = "expired"
)

// OrganizationInvitation stores an email team invite (only token_hash is persisted).
type OrganizationInvitation struct {
	ID             string
	OrganizationID string
	Email          string
	Role           OrgRole
	TokenHash      string
	InvitedBy      string
	ExpiresAt      time.Time
	AcceptedAt     *time.Time
	RevokedAt      *time.Time
	CreatedAt      time.Time
}

// InvitationPreview exposes non-sensitive org & role details on the public preview endpoint.
type InvitationPreview struct {
	ID           string
	Organization Organization
	Role         OrgRole
	Status       InvitationStatus
	ExpiresAt    time.Time
}

// FollowStatus reports current follow state and updated total follower count.
type FollowStatus struct {
	Following     bool
	FollowerCount int64
}

var slugRegexp = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

var reservedSlugs = map[string]struct{}{
	"admin":         {},
	"api":           {},
	"events":        {},
	"healthz":       {},
	"invitations":   {},
	"login":         {},
	"me":            {},
	"new":           {},
	"organizations": {},
	"readyz":        {},
	"v1":            {},
}

// NormalizeSlug validates and lowercases an organization URL slug, blocking reserved paths.
func NormalizeSlug(raw string) (string, error) {
	cleaned := strings.ToLower(strings.TrimSpace(raw))
	if len(cleaned) < 2 || len(cleaned) > 64 {
		return "", fmt.Errorf("%w: slug must be 2..64 characters", ErrValidation)
	}
	if !slugRegexp.MatchString(cleaned) {
		return "", fmt.Errorf("%w: slug must contain lowercase letters, numbers, and single hyphens", ErrValidation)
	}
	if _, reserved := reservedSlugs[cleaned]; reserved {
		return "", fmt.Errorf("%w: slug %q is reserved", ErrValidation, cleaned)
	}
	return cleaned, nil
}

// Slugify derives a valid URL slug candidate from an arbitrary organization name.
func Slugify(name string) string {
	lower := strings.ToLower(strings.TrimSpace(name))
	var b strings.Builder
	prevHyphen := true // prevents leading hyphen
	for i := 0; i < len(lower); i++ {
		ch := lower[i]
		if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') {
			b.WriteByte(ch)
			prevHyphen = false
		} else if !prevHyphen {
			b.WriteByte('-')
			prevHyphen = true
		}
	}
	s := strings.Trim(b.String(), "-")
	if len(s) < 2 {
		return "org"
	}
	if len(s) > 48 {
		s = strings.TrimRight(s[:48], "-")
	}
	if len(s) < 2 {
		return "org"
	}
	return s
}

// NormalizeOrgName validates an organization display name.
func NormalizeOrgName(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("%w: organization name must not be empty", ErrValidation)
	}
	if len(trimmed) > 120 || hasControlChars(trimmed) {
		return "", fmt.Errorf("%w: invalid organization name", ErrValidation)
	}
	return trimmed, nil
}

// NormalizeOrgDescription validates organization bio text while permitting normal newlines.
func NormalizeOrgDescription(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) > 2000 {
		return "", fmt.Errorf("%w: description exceeds 2000 characters", ErrValidation)
	}
	for i := 0; i < len(trimmed); i++ {
		ch := trimmed[i]
		if (ch < 0x20 && ch != '\n' && ch != '\r' && ch != '\t') || ch == 0x7f {
			return "", fmt.Errorf("%w: description contains invalid control characters", ErrValidation)
		}
	}
	return trimmed, nil
}

// NormalizeOptionalHTTPURL validates an optional HTTP/HTTPS URL field (such as logo_url).
func NormalizeOptionalHTTPURL(raw *string, field string) (*string, error) {
	cleaned, err := NormalizeOptionalField(raw, 512, field)
	if err != nil || cleaned == nil {
		return cleaned, err
	}
	u, parseErr := url.Parse(*cleaned)
	if parseErr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("%w: %s must be a valid http or https URL", ErrValidation, field)
	}
	return cleaned, nil
}

// ClassifyInvitationStatus determines whether an invitation is pending, accepted, revoked, or expired.
func ClassifyInvitationStatus(expiresAt time.Time, acceptedAt, revokedAt *time.Time, now time.Time) InvitationStatus {
	if acceptedAt != nil {
		return InvitationAccepted
	}
	if revokedAt != nil {
		return InvitationRevoked
	}
	if !now.Before(expiresAt) {
		return InvitationExpired
	}
	return InvitationPending
}
