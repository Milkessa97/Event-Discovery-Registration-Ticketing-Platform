package v1

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	corev1 "event-platform/gen/openapi/core/v1"
	"event-platform/libs/httpx"
	"event-platform/libs/logging"
	"event-platform/services/core/internal/app"
	"event-platform/services/core/internal/domain"
)

var _ corev1.ServerInterface = (*CoreHandler)(nil)

// CoreHandler composes core's HTTP v1 domain handlers to satisfy the full generated OpenAPI ServerInterface.
type CoreHandler struct {
	*AuthHandler
	*OrgHandler
	*EventHandler
}

// NewCoreHandler constructs a CoreHandler from its modular domain handlers.
func NewCoreHandler(authH *AuthHandler, orgH *OrgHandler, eventH *EventHandler) *CoreHandler {
	return &CoreHandler{
		AuthHandler:  authH,
		OrgHandler:   orgH,
		EventHandler: eventH,
	}
}

// OrgHandler serves core's organization, membership, invitation, and follow endpoints.
type OrgHandler struct {
	uc     *app.OrgUseCase
	logger *slog.Logger
}

// NewOrgHandler constructs an OrgHandler.
func NewOrgHandler(uc *app.OrgUseCase, logger *slog.Logger) *OrgHandler {
	return &OrgHandler{
		uc:     uc,
		logger: logger,
	}
}

// ListMyOrganizations returns organizations the caller belongs to with cursor pagination.
func (h *OrgHandler) ListMyOrganizations(c *gin.Context, params corev1.ListMyOrganizationsParams) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	limit := 20
	if params.Limit != nil {
		limit = *params.Limit
	}
	cursor := ""
	if params.Cursor != nil {
		cursor = *params.Cursor
	}

	items, nextCursor, err := h.uc.ListMyOrganizations(c.Request.Context(), principal.UserID, limit, cursor)
	if err != nil {
		h.writeError(c, "list my organizations failed", err)
		return
	}

	out := make([]corev1.MyOrganizationItem, 0, len(items))
	for _, item := range items {
		out = append(out, mapMyOrg(item))
	}
	c.JSON(http.StatusOK, corev1.MyOrganizationListResponse{
		Items:      out,
		NextCursor: nextCursor,
	})
}

// ListMyFollowing returns organizations the caller follows with cursor pagination.
func (h *OrgHandler) ListMyFollowing(c *gin.Context, params corev1.ListMyFollowingParams) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	limit := 20
	if params.Limit != nil {
		limit = *params.Limit
	}
	cursor := ""
	if params.Cursor != nil {
		cursor = *params.Cursor
	}

	items, nextCursor, err := h.uc.ListMyFollowing(c.Request.Context(), principal.UserID, limit, cursor)
	if err != nil {
		h.writeError(c, "list following organizations failed", err)
		return
	}

	out := make([]corev1.FollowingOrganizationItem, 0, len(items))
	for _, item := range items {
		out = append(out, corev1.FollowingOrganizationItem{
			Organization:  mapOrgMini(item.Organization),
			FollowerCount: item.FollowerCount,
			FollowedAt:    item.FollowedAt.UTC(),
		})
	}
	c.JSON(http.StatusOK, corev1.FollowingOrganizationListResponse{
		Items:      out,
		NextCursor: nextCursor,
	})
}

// GetOrganization serves public organization profile data with ETag caching.
func (h *OrgHandler) GetOrganization(c *gin.Context, id string) {
	viewerID := ""
	if p, ok := optionalPrincipal(c); ok {
		viewerID = p.UserID
	}

	page, err := h.uc.GetOrganizationPage(c.Request.Context(), viewerID, id)
	if err != nil {
		h.writeError(c, "get organization failed", err)
		return
	}

	etag := computeOrgETag(page, viewerID != "")
	c.Header("ETag", etag)
	c.Header("Vary", "Authorization")
	if viewerID != "" {
		// Personalized my_follow must never be cached by shared CDNs/proxies across users.
		c.Header("Cache-Control", "private, max-age=30")
	} else {
		c.Header("Cache-Control", "public, max-age=30, stale-while-revalidate=60")
	}

	if etagMatches(c.GetHeader("If-None-Match"), etag) {
		c.Status(http.StatusNotModified)
		return
	}

	uid, _ := uuid.Parse(page.Organization.ID)
	c.JSON(http.StatusOK, corev1.OrganizationPageResponse{
		Id:            openapi_types.UUID(uid),
		Slug:          page.Organization.Slug,
		Name:          page.Organization.Name,
		Description:   page.Organization.Description,
		LogoUrl:       page.Organization.LogoURL,
		Verified:      page.Organization.Verified,
		FollowerCount: page.FollowerCount,
		UpcomingCount: page.UpcomingCount,
		FeaturedEvent: mapEventSummaryPtr(page.FeaturedEvent),
		MyFollow:      page.MyFollow,
	})
}

// UpdateOrganization updates profile metadata or slug (owner only).
func (h *OrgHandler) UpdateOrganization(c *gin.Context, id corev1.OrgIDParam) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	var req corev1.UpdateOrganizationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeBindError(c, err)
		return
	}

	corrID := logging.CorrelationIDFromContext(c.Request.Context())
	updated, err := h.uc.UpdateOrganization(c.Request.Context(), corrID, principal.UserID, id.String(), app.UpdateOrganizationInput{
		Name:        req.Name,
		Slug:        req.Slug,
		Description: req.Description,
		LogoURL:     req.LogoUrl,
	})
	if err != nil {
		h.writeError(c, "update organization failed", err)
		return
	}

	c.JSON(http.StatusOK, mapOrgSummary(updated))
}

// ListOrganizationMembers returns all organization members and roles (owner only).
func (h *OrgHandler) ListOrganizationMembers(c *gin.Context, id corev1.OrgIDParam) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	members, err := h.uc.ListMembers(c.Request.Context(), principal.UserID, id.String())
	if err != nil {
		h.writeError(c, "list organization members failed", err)
		return
	}

	out := make([]corev1.OrganizationMember, 0, len(members))
	for _, m := range members {
		uid, _ := uuid.Parse(m.UserID)
		out = append(out, corev1.OrganizationMember{
			UserId:    openapi_types.UUID(uid),
			Email:     openapi_types.Email(m.Email),
			Name:      m.Name,
			Role:      corev1.OrganizationRole(m.Role),
			CreatedAt: m.CreatedAt.UTC(),
		})
	}
	c.JSON(http.StatusOK, corev1.OrganizationMemberListResponse{Items: out})
}

// RemoveOrganizationMember removes a member or lets the caller leave ("me"); enforces last-owner guard.
func (h *OrgHandler) RemoveOrganizationMember(c *gin.Context, id corev1.OrgIDParam, userId string) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	corrID := logging.CorrelationIDFromContext(c.Request.Context())
	if err := h.uc.RemoveOrLeaveMember(c.Request.Context(), corrID, principal.UserID, id.String(), userId); err != nil {
		h.writeError(c, "remove organization member failed", err)
		return
	}
	c.Status(http.StatusNoContent)
}

// CreateOrganizationInvitation invites a user by email as staff or checkin (owner only).
func (h *OrgHandler) CreateOrganizationInvitation(c *gin.Context, id corev1.OrgIDParam) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	var req corev1.CreateInvitationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeBindError(c, err)
		return
	}

	inv, err := h.uc.CreateInvitation(c.Request.Context(), principal.UserID, id.String(), string(req.Email), domain.OrgRole(req.Role), c.ClientIP())
	if err != nil {
		h.writeError(c, "create organization invitation failed", err)
		return
	}

	c.JSON(http.StatusCreated, mapInvitation(inv))
}

// ListOrganizationInvitations lists pending non-expired invitations (owner only).
func (h *OrgHandler) ListOrganizationInvitations(c *gin.Context, id corev1.OrgIDParam) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	invs, err := h.uc.ListPendingInvitations(c.Request.Context(), principal.UserID, id.String())
	if err != nil {
		h.writeError(c, "list organization invitations failed", err)
		return
	}

	out := make([]corev1.OrganizationInvitation, 0, len(invs))
	for _, inv := range invs {
		out = append(out, mapInvitation(inv))
	}
	c.JSON(http.StatusOK, corev1.OrganizationInvitationListResponse{Items: out})
}

// RevokeOrganizationInvitation revokes a pending invitation (owner only).
func (h *OrgHandler) RevokeOrganizationInvitation(c *gin.Context, id corev1.OrgIDParam, invitationId openapi_types.UUID) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	if err := h.uc.RevokeInvitation(c.Request.Context(), principal.UserID, id.String(), invitationId.String()); err != nil {
		h.writeError(c, "revoke organization invitation failed", err)
		return
	}
	c.Status(http.StatusNoContent)
}

// PreviewInvitation exposes public org metadata and role for an invite token without revealing email PII.
func (h *OrgHandler) PreviewInvitation(c *gin.Context, token corev1.InviteTokenParam) {
	setNoStore(c)
	preview, err := h.uc.PreviewInvitation(c.Request.Context(), token, c.ClientIP())
	if err != nil {
		h.writeError(c, "preview invitation failed", err)
		return
	}

	iid, _ := uuid.Parse(preview.ID)
	c.JSON(http.StatusOK, corev1.InvitationPreviewResponse{
		Id:           openapi_types.UUID(iid),
		Organization: mapOrgMini(preview.Organization),
		Role:         corev1.InvitationRole(preview.Role),
		Status:       corev1.InvitationStatus(preview.Status),
		ExpiresAt:    preview.ExpiresAt.UTC(),
	})
}

// AcceptInvitation verifies email ownership, joins the organization, and emits member_changed.
func (h *OrgHandler) AcceptInvitation(c *gin.Context, token corev1.InviteTokenParam) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	corrID := logging.CorrelationIDFromContext(c.Request.Context())
	joined, err := h.uc.AcceptInvitation(c.Request.Context(), corrID, principal.UserID, token, c.ClientIP())
	if err != nil {
		h.writeError(c, "accept invitation failed", err)
		return
	}

	c.JSON(http.StatusOK, mapMyOrg(joined))
}

// FollowOrganization idempotently follows an organization.
func (h *OrgHandler) FollowOrganization(c *gin.Context, id corev1.OrgIDParam) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	corrID := logging.CorrelationIDFromContext(c.Request.Context())
	st, err := h.uc.FollowOrganization(c.Request.Context(), corrID, principal.UserID, id.String())
	if err != nil {
		h.writeError(c, "follow organization failed", err)
		return
	}

	c.JSON(http.StatusOK, corev1.FollowStatusResponse{
		Following:     st.Following,
		FollowerCount: st.FollowerCount,
	})
}

// UnfollowOrganization idempotently unfollows an organization.
func (h *OrgHandler) UnfollowOrganization(c *gin.Context, id corev1.OrgIDParam) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	corrID := logging.CorrelationIDFromContext(c.Request.Context())
	st, err := h.uc.UnfollowOrganization(c.Request.Context(), corrID, principal.UserID, id.String())
	if err != nil {
		h.writeError(c, "unfollow organization failed", err)
		return
	}

	c.JSON(http.StatusOK, corev1.FollowStatusResponse{
		Following:     st.Following,
		FollowerCount: st.FollowerCount,
	})
}

func (h *OrgHandler) writeError(c *gin.Context, logMsg string, err error) {
	writeCoreDomainError(c, h.logger, logMsg, err)
}

func writeCoreDomainError(c *gin.Context, logger *slog.Logger, logMsg string, err error) {
	var rlErr *domain.RateLimitError
	var conflictErr *domain.ConflictError
	switch {
	case errors.As(err, &rlErr):
		c.Header("Retry-After", strconv.Itoa(max(1, int(rlErr.RetryAfter.Seconds()))))
		httpx.WriteProblem(c, http.StatusTooManyRequests, "rate_limited", "Too many requests", "Please wait before trying again")
	case errors.Is(err, domain.ErrUnauthorized):
		httpx.WriteProblem(c, http.StatusUnauthorized, "unauthorized", "Unauthorized", "Authentication required")
	case errors.As(err, &conflictErr):
		httpx.WriteProblem(c, http.StatusConflict, conflictErr.Code, "Conflict", conflictErr.Message)
	case errors.Is(err, domain.ErrConflict):
		httpx.WriteProblem(c, http.StatusConflict, "conflict", "Conflict", "Operation conflicts with current state")
	case errors.Is(err, domain.ErrValidation):
		httpx.WriteProblem(c, http.StatusUnprocessableEntity, "validation_error", "Invalid input", err.Error())
	case errors.Is(err, domain.ErrForbidden):
		httpx.WriteProblem(c, http.StatusForbidden, "forbidden", "Forbidden", "You do not have permission for this action")
	case errors.Is(err, domain.ErrNotFound):
		httpx.WriteProblem(c, http.StatusNotFound, "not_found", "Resource not found", "The requested resource does not exist")
	default:
		logger.ErrorContext(c.Request.Context(), logMsg, slog.Any("error", err))
		httpx.WriteProblem(c, http.StatusInternalServerError, "internal_error", "Internal server error", "An unexpected error occurred")
	}
}

func mapOrgMini(o domain.Organization) corev1.OrganizationMiniProfile {
	oid, _ := uuid.Parse(o.ID)
	return corev1.OrganizationMiniProfile{
		Id:       openapi_types.UUID(oid),
		Slug:     o.Slug,
		Name:     o.Name,
		LogoUrl:  o.LogoURL,
		Verified: o.Verified,
	}
}

func mapOrgSummary(o domain.Organization) corev1.OrganizationSummary {
	oid, _ := uuid.Parse(o.ID)
	return corev1.OrganizationSummary{
		Id:          openapi_types.UUID(oid),
		Slug:        o.Slug,
		Name:        o.Name,
		Description: o.Description,
		LogoUrl:     o.LogoURL,
		Verified:    o.Verified,
		CreatedAt:   o.CreatedAt.UTC(),
		UpdatedAt:   o.UpdatedAt.UTC(),
	}
}

func mapMyOrg(m domain.MyOrganization) corev1.MyOrganizationItem {
	return corev1.MyOrganizationItem{
		Organization: mapOrgSummary(m.Organization),
		Role:         corev1.OrganizationRole(m.Role),
	}
}

func mapInvitation(inv domain.OrganizationInvitation) corev1.OrganizationInvitation {
	iid, _ := uuid.Parse(inv.ID)
	oid, _ := uuid.Parse(inv.OrganizationID)
	return corev1.OrganizationInvitation{
		Id:             openapi_types.UUID(iid),
		OrganizationId: openapi_types.UUID(oid),
		Email:          openapi_types.Email(inv.Email),
		Role:           corev1.InvitationRole(inv.Role),
		ExpiresAt:      inv.ExpiresAt.UTC(),
		CreatedAt:      inv.CreatedAt.UTC(),
	}
}

func computeOrgETag(page domain.OrganizationPage, authenticated bool) string {
	logo := ""
	if page.Organization.LogoURL != nil {
		logo = *page.Organization.LogoURL
	}
	featuredKey := ""
	if page.FeaturedEvent != nil {
		featuredKey = fmt.Sprintf("%s|%s|%s|%s",
			page.FeaturedEvent.ID,
			page.FeaturedEvent.Slug,
			page.FeaturedEvent.Title,
			page.FeaturedEvent.StartsAt.UTC().Format(time.RFC3339Nano),
		)
	}
	raw := fmt.Sprintf("%s|%s|%s|%s|%s|%t|%d|%d|%s|%t|%t",
		page.Organization.ID,
		page.Organization.Slug,
		page.Organization.Name,
		page.Organization.Description,
		logo,
		page.Organization.Verified,
		page.FollowerCount,
		page.UpcomingCount,
		featuredKey,
		page.MyFollow,
		authenticated,
	)
	sum := sha256.Sum256([]byte(raw))
	return `"` + hex.EncodeToString(sum[:12]) + `"`
}

func etagMatches(header, target string) bool {
	if strings.TrimSpace(header) == "" {
		return false
	}
	for _, candidate := range strings.Split(header, ",") {
		c := strings.TrimSpace(candidate)
		if c == "*" || c == target || strings.TrimPrefix(c, "W/") == target {
			return true
		}
	}
	return false
}
