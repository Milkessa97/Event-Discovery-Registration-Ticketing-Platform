package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"event-platform/services/core/internal/domain"
)

// DefaultInvitationTTL is the validity period of emailed organization team invitations (7 days).
const DefaultInvitationTTL = 7 * 24 * time.Hour

// OrgRepo defines persistence methods for organizations, memberships, invitations, and follows.
type OrgRepo interface {
	GetUserByID(ctx context.Context, id string) (domain.User, error)
	GetUserByEmail(ctx context.Context, email string) (domain.User, error)

	InsertOrganization(ctx context.Context, org domain.Organization) (domain.Organization, error)
	GetOrganizationByID(ctx context.Context, id string) (domain.Organization, error)
	GetOrganizationByIDForUpdate(ctx context.Context, id string) (domain.Organization, error)
	GetOrganizationBySlug(ctx context.Context, slug string) (domain.Organization, error)
	UpdateOrganization(ctx context.Context, orgID, slug, name, description string, logoURL *string, updatedAt time.Time) (domain.Organization, error)
	CountOrganizationFollowers(ctx context.Context, orgID string) (int64, error)
	CountOrganizationUpcomingPublishedEvents(ctx context.Context, orgID string, now time.Time) (int64, error)
	GetOrganizationFeaturedEvent(ctx context.Context, orgID string, now time.Time) (*domain.EventSummary, error)
	IsUserFollowingOrganization(ctx context.Context, userID, orgID string) (bool, error)

	InsertOrganizationMember(ctx context.Context, m domain.OrganizationMember) error
	GetOrganizationMember(ctx context.Context, orgID, userID string) (domain.OrganizationMember, error)
	ListMyOrganizations(ctx context.Context, userID, afterID string, limit int) ([]domain.MyOrganization, error)
	ListOrganizationMembers(ctx context.Context, orgID string) ([]domain.MemberDetails, error)
	CountOrganizationOwners(ctx context.Context, orgID string) (int64, error)
	DeleteOrganizationMember(ctx context.Context, orgID, userID string) (bool, error)

	InsertOrganizationInvitation(ctx context.Context, inv domain.OrganizationInvitation) (domain.OrganizationInvitation, error)
	RevokeExpiredInvitationsForEmail(ctx context.Context, orgID, email string, now time.Time) error
	ListPendingOrganizationInvitations(ctx context.Context, orgID string, now time.Time) ([]domain.OrganizationInvitation, error)
	RevokeOrganizationInvitation(ctx context.Context, invitationID, orgID string, now time.Time) (bool, error)
	GetInvitationPreviewByTokenHash(ctx context.Context, tokenHash string, now time.Time) (domain.InvitationPreview, error)
	LockInvitationByTokenHash(ctx context.Context, tokenHash string) (domain.OrganizationInvitation, error)
	MarkInvitationAccepted(ctx context.Context, invitationID string, now time.Time) (bool, error)

	InsertOrganizationFollow(ctx context.Context, userID, orgID string, now time.Time) (bool, error)
	DeleteOrganizationFollow(ctx context.Context, userID, orgID string) (bool, error)
	ListMyFollowingOrganizations(ctx context.Context, userID, afterID string, limit int) ([]domain.FollowedOrganization, error)

	SaveOutboxEvent(ctx context.Context, evt OutboxEvent) error
}

// OrgTxManager executes an organization workflow inside one PostgreSQL transaction.
type OrgTxManager interface {
	RunInTx(ctx context.Context, fn func(ctx context.Context, repo OrgRepo) error) error
}

// InvitationMailer sends secret invitation tokens directly from core without touching RabbitMQ.
type InvitationMailer interface {
	SendOrganizationInvitation(ctx context.Context, toEmail, orgName string, role domain.OrgRole, inviteURL string, expiresAt time.Time) error
}

// OrgConfig holds secret-hashing, URL formatting, and throttle configuration for organizations.
type OrgConfig struct {
	SecretPepper         string
	AppBaseURL           string
	InvitationTTL        time.Duration
	InviteOrgLimit       int
	InviteTargetLimit    int
	InviteIPLimit        int
	InvitePreviewIPLimit int
	InviteAcceptIPLimit  int
	InviteOrgWindow      time.Duration
	Logger               *slog.Logger
}

// UpdateOrganizationInput holds partial updates for PATCH /v1/organizations/{id}.
type UpdateOrganizationInput struct {
	Name        *string
	Slug        *string
	Description *string
	LogoURL     *string
}

// OrgUseCase manages organizations, RBAC memberships, email invitations, and follows.
type OrgUseCase struct {
	tx      OrgTxManager
	repo    OrgRepo
	mailer  InvitationMailer
	limiter RateLimiter
	cfg     OrgConfig
	logger  *slog.Logger
	now     func() time.Time
}

// NewOrgUseCase constructs an OrgUseCase.
func NewOrgUseCase(
	tx OrgTxManager,
	repo OrgRepo,
	mailer InvitationMailer,
	limiter RateLimiter,
	cfg OrgConfig,
) *OrgUseCase {
	if cfg.AppBaseURL == "" {
		cfg.AppBaseURL = "http://localhost:3000"
	}
	cfg.AppBaseURL = strings.TrimRight(cfg.AppBaseURL, "/")
	if cfg.InvitationTTL <= 0 {
		cfg.InvitationTTL = DefaultInvitationTTL
	}
	if cfg.InviteOrgLimit <= 0 {
		cfg.InviteOrgLimit = 20
	}
	if cfg.InviteTargetLimit <= 0 {
		cfg.InviteTargetLimit = 3
	}
	if cfg.InviteIPLimit <= 0 {
		cfg.InviteIPLimit = 30
	}
	if cfg.InvitePreviewIPLimit <= 0 {
		cfg.InvitePreviewIPLimit = 60
	}
	if cfg.InviteAcceptIPLimit <= 0 {
		cfg.InviteAcceptIPLimit = 30
	}
	if cfg.InviteOrgWindow <= 0 {
		cfg.InviteOrgWindow = time.Hour
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &OrgUseCase{
		tx:      tx,
		repo:    repo,
		mailer:  mailer,
		limiter: limiter,
		cfg:     cfg,
		logger:  logger,
		now:     func() time.Time { return time.Now().UTC() },
	}
}

// CreateOrganization creates an organization and assigns ownerUserID as its initial owner in one tx.
// Also used in P1.3 when POST /v1/events auto-creates an organizer's first organization.
func (uc *OrgUseCase) CreateOrganization(ctx context.Context, correlationID, ownerUserID, name, preferredSlug string) (domain.Organization, error) {
	var created domain.Organization
	if err := uc.tx.RunInTx(ctx, func(txCtx context.Context, r OrgRepo) error {
		var err error
		created, err = uc.CreateOrganizationInTx(txCtx, r, correlationID, ownerUserID, name, preferredSlug)
		return err
	}); err != nil {
		return domain.Organization{}, err
	}
	return created, nil
}

// CreateOrganizationInTx creates an organization, inserts its first owner, and emits both
// core.organization.created and core.organization.member_changed inside the caller's transaction.
func (uc *OrgUseCase) CreateOrganizationInTx(
	ctx context.Context,
	r OrgRepo,
	correlationID, ownerUserID, rawName, preferredSlug string,
) (domain.Organization, error) {
	name, err := domain.NormalizeOrgName(rawName)
	if err != nil {
		return domain.Organization{}, err
	}

	var slug string
	if strings.TrimSpace(preferredSlug) != "" {
		slug, err = domain.NormalizeSlug(preferredSlug)
		if err != nil {
			return domain.Organization{}, err
		}
	} else {
		// Append short random-ordered suffix from UUIDv7 so auto-created org slugs never collide.
		suffix, uErr := newUUIDv7()
		if uErr != nil {
			return domain.Organization{}, uErr
		}
		slug = domain.Slugify(name) + "-" + suffix[len(suffix)-6:]
	}

	orgID, err := newUUIDv7()
	if err != nil {
		return domain.Organization{}, err
	}
	now := uc.now()

	created, err := r.InsertOrganization(ctx, domain.Organization{
		ID:          orgID,
		Slug:        slug,
		Name:        name,
		Description: "",
		Verified:    false,
		CreatedBy:   ownerUserID,
		CreatedAt:   now,
		UpdatedAt:   now,
	})
	if err != nil {
		return domain.Organization{}, err
	}

	if err := r.InsertOrganizationMember(ctx, domain.OrganizationMember{
		OrganizationID: created.ID,
		UserID:         ownerUserID,
		Role:           domain.RoleOwner,
		CreatedAt:      now,
		UpdatedAt:      now,
	}); err != nil {
		return domain.Organization{}, err
	}

	if err := emitOrgEvent(ctx, r, "core.organization.created", created.ID, correlationID, struct {
		OrganizationID string `json:"organization_id"`
		Slug           string `json:"slug"`
		Name           string `json:"name"`
		Verified       bool   `json:"verified"`
		CreatedBy      string `json:"created_by"`
		CreatedAt      string `json:"created_at"`
	}{
		OrganizationID: created.ID,
		Slug:           created.Slug,
		Name:           created.Name,
		Verified:       created.Verified,
		CreatedBy:      created.CreatedBy,
		CreatedAt:      created.CreatedAt.UTC().Format(time.RFC3339Nano),
	}); err != nil {
		return domain.Organization{}, err
	}

	roleStr := string(domain.RoleOwner)
	if err := emitMemberChangedEvent(ctx, r, created.ID, ownerUserID, "added", &roleStr, correlationID, now); err != nil {
		return domain.Organization{}, err
	}

	return created, nil
}

// RequireOrgRole verifies that userID belongs to orgID with at least minRole.
// Returns ErrForbidden when the user is not a member or lacks privilege, and ErrNotFound if org missing.
func (uc *OrgUseCase) RequireOrgRole(ctx context.Context, r OrgRepo, orgID, userID string, minRole domain.OrgRole) (domain.OrganizationMember, error) {
	if _, err := r.GetOrganizationByID(ctx, orgID); err != nil {
		return domain.OrganizationMember{}, err
	}
	member, err := r.GetOrganizationMember(ctx, orgID, userID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return domain.OrganizationMember{}, domain.ErrForbidden
		}
		return domain.OrganizationMember{}, err
	}
	if !domain.HasMinRole(member.Role, minRole) {
		return domain.OrganizationMember{}, domain.ErrForbidden
	}
	return member, nil
}

// GetOrganizationPage resolves idOrSlug (UUID or URL slug) and loads follower counters.
// Upcoming events are populated starting in P1.3 once 0004_events exists.
func (uc *OrgUseCase) GetOrganizationPage(ctx context.Context, viewerUserID, idOrSlug string) (domain.OrganizationPage, error) {
	trimmed := strings.TrimSpace(idOrSlug)
	if trimmed == "" {
		return domain.OrganizationPage{}, domain.ErrNotFound
	}

	var (
		org domain.Organization
		err error
	)
	if _, parseErr := uuid.Parse(trimmed); parseErr == nil {
		org, err = uc.repo.GetOrganizationByID(ctx, trimmed)
	} else {
		slug, sErr := domain.NormalizeSlug(trimmed)
		if sErr != nil {
			return domain.OrganizationPage{}, domain.ErrNotFound
		}
		org, err = uc.repo.GetOrganizationBySlug(ctx, slug)
	}
	if err != nil {
		return domain.OrganizationPage{}, err
	}

	now := uc.now()
	followers, err := uc.repo.CountOrganizationFollowers(ctx, org.ID)
	if err != nil {
		return domain.OrganizationPage{}, err
	}

	upcoming, err := uc.repo.CountOrganizationUpcomingPublishedEvents(ctx, org.ID, now)
	if err != nil {
		return domain.OrganizationPage{}, err
	}

	featured, err := uc.repo.GetOrganizationFeaturedEvent(ctx, org.ID, now)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return domain.OrganizationPage{}, err
	}
	if errors.Is(err, domain.ErrNotFound) {
		featured = nil
	}

	myFollow := false
	if viewerUserID != "" {
		myFollow, err = uc.repo.IsUserFollowingOrganization(ctx, viewerUserID, org.ID)
		if err != nil {
			return domain.OrganizationPage{}, err
		}
	}

	return domain.OrganizationPage{
		Organization:  org,
		FollowerCount: followers,
		UpcomingCount: upcoming,
		FeaturedEvent: featured,
		MyFollow:      myFollow,
	}, nil
}

// UpdateOrganization edits org profile, logo_url, or slug (owner only) and emits core.organization.updated.
func (uc *OrgUseCase) UpdateOrganization(ctx context.Context, correlationID, actorUserID, orgID string, in UpdateOrganizationInput) (domain.Organization, error) {
	var updated domain.Organization
	now := uc.now()

	err := uc.tx.RunInTx(ctx, func(txCtx context.Context, r OrgRepo) error {
		if _, err := uc.RequireOrgRole(txCtx, r, orgID, actorUserID, domain.RoleOwner); err != nil {
			return err
		}
		current, err := r.GetOrganizationByID(txCtx, orgID)
		if err != nil {
			return err
		}

		name := current.Name
		if in.Name != nil {
			name, err = domain.NormalizeOrgName(*in.Name)
			if err != nil {
				return err
			}
		}

		slug := current.Slug
		if in.Slug != nil {
			slug, err = domain.NormalizeSlug(*in.Slug)
			if err != nil {
				return err
			}
		}

		desc := current.Description
		if in.Description != nil {
			desc, err = domain.NormalizeOrgDescription(*in.Description)
			if err != nil {
				return err
			}
		}

		logoURL := current.LogoURL
		if in.LogoURL != nil {
			logoURL, err = domain.NormalizeOptionalHTTPURL(in.LogoURL, "logo_url")
			if err != nil {
				return err
			}
		}

		updated, err = r.UpdateOrganization(txCtx, orgID, slug, name, desc, logoURL, now)
		if err != nil {
			return err
		}

		return emitOrgEvent(txCtx, r, "core.organization.updated", updated.ID, correlationID, struct {
			OrganizationID string `json:"organization_id"`
			Slug           string `json:"slug"`
			Name           string `json:"name"`
			Verified       bool   `json:"verified"`
			UpdatedAt      string `json:"updated_at"`
		}{
			OrganizationID: updated.ID,
			Slug:           updated.Slug,
			Name:           updated.Name,
			Verified:       updated.Verified,
			UpdatedAt:      updated.UpdatedAt.UTC().Format(time.RFC3339Nano),
		})
	})
	if err != nil {
		return domain.Organization{}, err
	}
	return updated, nil
}

// ListMyOrganizations returns organizations userID belongs to using UUIDv7 keyset cursor pagination.
func (uc *OrgUseCase) ListMyOrganizations(ctx context.Context, userID string, limit int, cursor string) ([]domain.MyOrganization, *string, error) {
	limit = clampLimit(limit)
	if cursor != "" {
		if _, err := uuid.Parse(cursor); err != nil {
			return nil, nil, fmt.Errorf("%w: invalid cursor", domain.ErrValidation)
		}
	}

	rows, err := uc.repo.ListMyOrganizations(ctx, userID, cursor, limit+1)
	if err != nil {
		return nil, nil, err
	}

	var nextCursor *string
	if len(rows) > limit {
		rows = rows[:limit]
		lastID := rows[len(rows)-1].Organization.ID
		nextCursor = &lastID
	}
	return rows, nextCursor, nil
}

// ListMyFollowing returns organizations userID follows using UUIDv7 keyset cursor pagination.
func (uc *OrgUseCase) ListMyFollowing(ctx context.Context, userID string, limit int, cursor string) ([]domain.FollowedOrganization, *string, error) {
	limit = clampLimit(limit)
	if cursor != "" {
		if _, err := uuid.Parse(cursor); err != nil {
			return nil, nil, fmt.Errorf("%w: invalid cursor", domain.ErrValidation)
		}
	}

	rows, err := uc.repo.ListMyFollowingOrganizations(ctx, userID, cursor, limit+1)
	if err != nil {
		return nil, nil, err
	}

	var nextCursor *string
	if len(rows) > limit {
		rows = rows[:limit]
		lastID := rows[len(rows)-1].Organization.ID
		nextCursor = &lastID
	}
	return rows, nextCursor, nil
}

// ListMembers returns organization members and roles (owner only).
func (uc *OrgUseCase) ListMembers(ctx context.Context, actorUserID, orgID string) ([]domain.MemberDetails, error) {
	if _, err := uc.RequireOrgRole(ctx, uc.repo, orgID, actorUserID, domain.RoleOwner); err != nil {
		return nil, err
	}
	return uc.repo.ListOrganizationMembers(ctx, orgID)
}

// RemoveOrLeaveMember removes targetUserID (or actorUserID when targetUserID == "me") from orgID.
// Owners may remove any member; non-owners may only remove themselves. The final owner cannot be removed.
func (uc *OrgUseCase) RemoveOrLeaveMember(ctx context.Context, correlationID, actorUserID, orgID, targetUserID string) error {
	resolvedTarget := strings.TrimSpace(targetUserID)
	if resolvedTarget == "me" {
		resolvedTarget = actorUserID
	}
	if _, err := uuid.Parse(resolvedTarget); err != nil {
		return domain.ErrNotFound
	}

	now := uc.now()
	return uc.tx.RunInTx(ctx, func(txCtx context.Context, r OrgRepo) error {
		// Serialize concurrent removals/leaves in this organization so two simultaneous
		// owner removals can never leave zero owners.
		if _, err := r.GetOrganizationByIDForUpdate(txCtx, orgID); err != nil {
			return err
		}

		actorMember, err := r.GetOrganizationMember(txCtx, orgID, actorUserID)
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				return domain.ErrForbidden
			}
			return err
		}
		if resolvedTarget != actorUserID && !domain.HasMinRole(actorMember.Role, domain.RoleOwner) {
			return domain.ErrForbidden
		}

		targetMember, err := r.GetOrganizationMember(txCtx, orgID, resolvedTarget)
		if err != nil {
			return err
		}

		if targetMember.Role == domain.RoleOwner {
			ownerCount, cErr := r.CountOrganizationOwners(txCtx, orgID)
			if cErr != nil {
				return cErr
			}
			if ownerCount <= 1 {
				return &domain.ConflictError{
					Code:    "last_owner",
					Message: "cannot remove or leave as the last organization owner",
				}
			}
		}

		deleted, err := r.DeleteOrganizationMember(txCtx, orgID, resolvedTarget)
		if err != nil {
			return err
		}
		if !deleted {
			return domain.ErrNotFound
		}

		return emitMemberChangedEvent(txCtx, r, orgID, resolvedTarget, "removed", nil, correlationID, now)
	})
}

// CreateInvitation creates a hashed email invitation (owner only) and emails the invite URL after commit.
func (uc *OrgUseCase) CreateInvitation(ctx context.Context, actorUserID, orgID, rawEmail string, role domain.OrgRole, clientIP string) (domain.OrganizationInvitation, error) {
	email, err := domain.NormalizeEmail(rawEmail)
	if err != nil {
		return domain.OrganizationInvitation{}, err
	}
	parsedRole, err := domain.ParseInviteRole(string(role))
	if err != nil {
		return domain.OrganizationInvitation{}, err
	}

	if err := uc.enforceKeyLimit(ctx, "org_invite", orgID, uc.cfg.InviteOrgLimit, uc.cfg.InviteOrgWindow); err != nil {
		return domain.OrganizationInvitation{}, err
	}
	// Hash the (org, email) target before using it as a Redis key so no PII reaches Redis keys or logs.
	targetHash := domain.HashSecret("org_invite_rate_limit", orgID+":"+email)
	if err := uc.enforceKeyLimit(ctx, "org_invite_target", targetHash, uc.cfg.InviteTargetLimit, uc.cfg.InviteOrgWindow); err != nil {
		return domain.OrganizationInvitation{}, err
	}
	if err := uc.enforceIPLimit(ctx, "org_invite_ip", clientIP, uc.cfg.InviteIPLimit, uc.cfg.InviteOrgWindow); err != nil {
		return domain.OrganizationInvitation{}, err
	}

	rawToken, err := domain.GenerateOpaqueToken()
	if err != nil {
		return domain.OrganizationInvitation{}, err
	}
	invID, err := newUUIDv7()
	if err != nil {
		return domain.OrganizationInvitation{}, err
	}

	now := uc.now()
	expiresAt := now.Add(uc.cfg.InvitationTTL)
	var (
		created domain.OrganizationInvitation
		orgName string
	)

	if err := uc.tx.RunInTx(ctx, func(txCtx context.Context, r OrgRepo) error {
		if _, err := uc.RequireOrgRole(txCtx, r, orgID, actorUserID, domain.RoleOwner); err != nil {
			return err
		}
		org, err := r.GetOrganizationByID(txCtx, orgID)
		if err != nil {
			return err
		}
		orgName = org.Name

		// Reject inviting someone who already belongs to the organization.
		existingUser, uErr := r.GetUserByEmail(txCtx, email)
		if uErr == nil {
			if _, mErr := r.GetOrganizationMember(txCtx, orgID, existingUser.ID); mErr == nil {
				return &domain.ConflictError{
					Code:    "already_member",
					Message: "user is already a member of this organization",
				}
			} else if !errors.Is(mErr, domain.ErrNotFound) {
				return mErr
			}
		} else if !errors.Is(uErr, domain.ErrNotFound) {
			return uErr
		}

		// Auto-revoke any unrevoked expired invitation for (org, email) so it does not keep
		// occupying the partial unique index and block re-inviting the user.
		if err := r.RevokeExpiredInvitationsForEmail(txCtx, orgID, email, now); err != nil {
			return err
		}

		created, err = r.InsertOrganizationInvitation(txCtx, domain.OrganizationInvitation{
			ID:             invID,
			OrganizationID: orgID,
			Email:          email,
			Role:           parsedRole,
			TokenHash:      domain.HashSecret(uc.cfg.SecretPepper, rawToken),
			InvitedBy:      actorUserID,
			ExpiresAt:      expiresAt,
			CreatedAt:      now,
		})
		return err
	}); err != nil {
		return domain.OrganizationInvitation{}, err
	}

	// Send secret-bearing invite link strictly outside the DB transaction (AGENTS.md §3).
	if uc.mailer != nil {
		inviteURL := uc.cfg.AppBaseURL + "/invitations/" + rawToken
		sendCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if err := uc.mailer.SendOrganizationInvitation(sendCtx, email, orgName, parsedRole, inviteURL, expiresAt); err != nil {
			// Compensate by revoking the freshly committed invitation so the owner can retry cleanly
			// instead of getting stuck behind 409 invitation_already_pending.
			cleanupCtx, cleanupCancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			defer cleanupCancel()
			if compErr := uc.tx.RunInTx(cleanupCtx, func(txCtx context.Context, r OrgRepo) error {
				_, revErr := r.RevokeOrganizationInvitation(txCtx, created.ID, orgID, uc.now())
				return revErr
			}); compErr != nil {
				uc.logger.WarnContext(ctx, "failed to revoke invitation after mail delivery failure",
					slog.String("organization_id", orgID),
					slog.String("invitation_id", created.ID),
					slog.Any("error", compErr),
				)
			}
			return domain.OrganizationInvitation{}, fmt.Errorf("send organization invitation email: %w", err)
		}
	}

	return created, nil
}

// ListPendingInvitations lists active invitations for an organization (owner only).
func (uc *OrgUseCase) ListPendingInvitations(ctx context.Context, actorUserID, orgID string) ([]domain.OrganizationInvitation, error) {
	if _, err := uc.RequireOrgRole(ctx, uc.repo, orgID, actorUserID, domain.RoleOwner); err != nil {
		return nil, err
	}
	return uc.repo.ListPendingOrganizationInvitations(ctx, orgID, uc.now())
}

// RevokeInvitation cancels a pending invitation (owner only).
func (uc *OrgUseCase) RevokeInvitation(ctx context.Context, actorUserID, orgID, invitationID string) error {
	now := uc.now()
	return uc.tx.RunInTx(ctx, func(txCtx context.Context, r OrgRepo) error {
		if _, err := uc.RequireOrgRole(txCtx, r, orgID, actorUserID, domain.RoleOwner); err != nil {
			return err
		}
		revoked, err := r.RevokeOrganizationInvitation(txCtx, invitationID, orgID, now)
		if err != nil {
			return err
		}
		if !revoked {
			return domain.ErrNotFound
		}
		return nil
	})
}

// PreviewInvitation returns organization metadata and invited role for a token without revealing email PII.
func (uc *OrgUseCase) PreviewInvitation(ctx context.Context, rawToken, clientIP string) (domain.InvitationPreview, error) {
	if err := uc.enforceIPLimit(ctx, "org_invite_preview_ip", clientIP, uc.cfg.InvitePreviewIPLimit, uc.cfg.InviteOrgWindow); err != nil {
		return domain.InvitationPreview{}, err
	}
	if len(strings.TrimSpace(rawToken)) < 16 {
		return domain.InvitationPreview{}, domain.ErrNotFound
	}
	hash := domain.HashSecret(uc.cfg.SecretPepper, strings.TrimSpace(rawToken))
	return uc.repo.GetInvitationPreviewByTokenHash(ctx, hash, uc.now())
}

// AcceptInvitation validates the caller's email matches the invitation, adds the member, and emits
// core.organization.member_changed atomically.
func (uc *OrgUseCase) AcceptInvitation(ctx context.Context, correlationID, actorUserID, rawToken, clientIP string) (domain.MyOrganization, error) {
	if err := uc.enforceIPLimit(ctx, "org_invite_accept_ip", clientIP, uc.cfg.InviteAcceptIPLimit, uc.cfg.InviteOrgWindow); err != nil {
		return domain.MyOrganization{}, err
	}
	trimmed := strings.TrimSpace(rawToken)
	if len(trimmed) < 16 {
		return domain.MyOrganization{}, domain.ErrNotFound
	}

	hash := domain.HashSecret(uc.cfg.SecretPepper, trimmed)
	now := uc.now()
	var result domain.MyOrganization

	if err := uc.tx.RunInTx(ctx, func(txCtx context.Context, r OrgRepo) error {
		user, err := r.GetUserByID(txCtx, actorUserID)
		if err != nil {
			return err
		}

		inv, err := r.LockInvitationByTokenHash(txCtx, hash)
		if err != nil {
			return err
		}

		status := domain.ClassifyInvitationStatus(inv.ExpiresAt, inv.AcceptedAt, inv.RevokedAt, now)
		if status != domain.InvitationPending {
			return &domain.ConflictError{
				Code:    "invitation_" + string(status),
				Message: fmt.Sprintf("invitation is %s", status),
			}
		}

		if user.Email != inv.Email {
			return domain.ErrForbidden
		}

		// Re-check membership inside the transaction before consuming the invitation.
		if _, mErr := r.GetOrganizationMember(txCtx, inv.OrganizationID, actorUserID); mErr == nil {
			return &domain.ConflictError{
				Code:    "already_member",
				Message: "user is already a member of this organization",
			}
		} else if !errors.Is(mErr, domain.ErrNotFound) {
			return mErr
		}

		accepted, err := r.MarkInvitationAccepted(txCtx, inv.ID, now)
		if err != nil {
			return err
		}
		if !accepted {
			return &domain.ConflictError{
				Code:    "invitation_accepted",
				Message: "invitation was already accepted",
			}
		}

		if err := r.InsertOrganizationMember(txCtx, domain.OrganizationMember{
			OrganizationID: inv.OrganizationID,
			UserID:         actorUserID,
			Role:           inv.Role,
			CreatedAt:      now,
			UpdatedAt:      now,
		}); err != nil {
			return err
		}

		org, err := r.GetOrganizationByID(txCtx, inv.OrganizationID)
		if err != nil {
			return err
		}

		roleStr := string(inv.Role)
		if err := emitMemberChangedEvent(txCtx, r, inv.OrganizationID, actorUserID, "added", &roleStr, correlationID, now); err != nil {
			return err
		}

		result = domain.MyOrganization{
			Organization: org,
			Role:         inv.Role,
		}
		return nil
	}); err != nil {
		return domain.MyOrganization{}, err
	}

	return result, nil
}

// FollowOrganization idempotently records a follow and emits core.follow.created on first follow.
func (uc *OrgUseCase) FollowOrganization(ctx context.Context, correlationID, userID, orgID string) (domain.FollowStatus, error) {
	now := uc.now()
	var status domain.FollowStatus
	if err := uc.tx.RunInTx(ctx, func(txCtx context.Context, r OrgRepo) error {
		if _, err := r.GetOrganizationByID(txCtx, orgID); err != nil {
			return err
		}
		inserted, err := r.InsertOrganizationFollow(txCtx, userID, orgID, now)
		if err != nil {
			return err
		}
		if inserted {
			if err := emitOrgEvent(txCtx, r, "core.follow.created", orgID, correlationID, struct {
				UserID         string `json:"user_id"`
				OrganizationID string `json:"organization_id"`
				FollowedAt     string `json:"followed_at"`
			}{
				UserID:         userID,
				OrganizationID: orgID,
				FollowedAt:     now.UTC().Format(time.RFC3339Nano),
			}); err != nil {
				return err
			}
		}
		count, err := r.CountOrganizationFollowers(txCtx, orgID)
		if err != nil {
			return err
		}
		status = domain.FollowStatus{Following: true, FollowerCount: count}
		return nil
	}); err != nil {
		return domain.FollowStatus{}, err
	}
	return status, nil
}

// UnfollowOrganization idempotently deletes a follow and emits core.follow.deleted when removed.
func (uc *OrgUseCase) UnfollowOrganization(ctx context.Context, correlationID, userID, orgID string) (domain.FollowStatus, error) {
	now := uc.now()
	var status domain.FollowStatus
	if err := uc.tx.RunInTx(ctx, func(txCtx context.Context, r OrgRepo) error {
		if _, err := r.GetOrganizationByID(txCtx, orgID); err != nil {
			return err
		}
		deleted, err := r.DeleteOrganizationFollow(txCtx, userID, orgID)
		if err != nil {
			return err
		}
		if deleted {
			if err := emitOrgEvent(txCtx, r, "core.follow.deleted", orgID, correlationID, struct {
				UserID         string `json:"user_id"`
				OrganizationID string `json:"organization_id"`
				UnfollowedAt   string `json:"unfollowed_at"`
			}{
				UserID:         userID,
				OrganizationID: orgID,
				UnfollowedAt:   now.UTC().Format(time.RFC3339Nano),
			}); err != nil {
				return err
			}
		}
		count, err := r.CountOrganizationFollowers(txCtx, orgID)
		if err != nil {
			return err
		}
		status = domain.FollowStatus{Following: false, FollowerCount: count}
		return nil
	}); err != nil {
		return domain.FollowStatus{}, err
	}
	return status, nil
}

func emitOrgEvent(ctx context.Context, r OrgRepo, eventType, orgID, correlationID string, data any) error {
	evtID, err := newUUIDv7()
	if err != nil {
		return err
	}
	if correlationID == "" {
		correlationID = evtID
	}
	payload, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("marshal %s payload: %w", eventType, err)
	}
	return r.SaveOutboxEvent(ctx, OutboxEvent{
		ID:            evtID,
		EventType:     eventType,
		SchemaVersion: 1,
		Subject:       "organization:" + orgID,
		CorrelationID: correlationID,
		Payload:       payload,
	})
}

func emitMemberChangedEvent(ctx context.Context, r OrgRepo, orgID, userID, action string, role *string, correlationID string, now time.Time) error {
	return emitOrgEvent(ctx, r, "core.organization.member_changed", orgID, correlationID, struct {
		OrganizationID string  `json:"organization_id"`
		UserID         string  `json:"user_id"`
		Action         string  `json:"action"`
		Role           *string `json:"role"`
		ChangedAt      string  `json:"changed_at"`
	}{
		OrganizationID: orgID,
		UserID:         userID,
		Action:         action,
		Role:           role,
		ChangedAt:      now.UTC().Format(time.RFC3339Nano),
	})
}

func clampLimit(limit int) int {
	if limit <= 0 {
		return 20
	}
	if limit > 50 {
		return 50
	}
	return limit
}

func (uc *OrgUseCase) enforceIPLimit(ctx context.Context, route, clientIP string, limit int, window time.Duration) error {
	ip := strings.TrimSpace(clientIP)
	if ip == "" {
		return nil
	}
	return uc.enforceKeyLimit(ctx, route, ip, limit, window)
}

func (uc *OrgUseCase) enforceKeyLimit(ctx context.Context, route, subject string, limit int, window time.Duration) error {
	if uc.limiter == nil {
		return nil
	}
	allowed, retryAfter, err := uc.limiter.Allow(ctx, route, subject, limit, window)
	if err != nil {
		uc.logger.WarnContext(ctx, "rate limiter unavailable; failing open", slog.String("route", route), slog.Any("error", err))
		return nil
	}
	if !allowed {
		return &domain.RateLimitError{RetryAfter: retryAfter}
	}
	return nil
}
