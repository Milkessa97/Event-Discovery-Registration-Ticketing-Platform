package v1

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	corev1 "event-platform/gen/openapi/core/v1"
	"event-platform/libs/httpx"
	"event-platform/libs/logging"
	"event-platform/services/core/internal/adapters/storage"
	"event-platform/services/core/internal/app"
	"event-platform/services/core/internal/domain"
)

// EventHandler serves core's event lifecycle, category, presigned upload, and admin endpoints.
type EventHandler struct {
	events       *app.EventUseCase
	uploads      *app.UploadUseCase
	localStorage *storage.LocalPresignStorage
	logger       *slog.Logger
}

// NewEventHandler constructs an EventHandler. localStorage may be nil only in tests that do not hit /v1/uploads/local/*.
func NewEventHandler(
	events *app.EventUseCase,
	uploads *app.UploadUseCase,
	localStorage *storage.LocalPresignStorage,
	logger *slog.Logger,
) *EventHandler {
	return &EventHandler{
		events:       events,
		uploads:      uploads,
		localStorage: localStorage,
		logger:       logger,
	}
}

// CreateEvent handles POST /v1/events (auto-creating the caller's first organization when needed).
func (h *EventHandler) CreateEvent(c *gin.Context) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	var req corev1.CreateEventJSONRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		writeBindError(c, err)
		return
	}

	var orgIDPtr *string
	if req.OrganizationId != nil {
		s := uuid.UUID(*req.OrganizationId).String()
		orgIDPtr = &s
	}
	var catIDPtr *string
	if req.CategoryId != nil {
		s := uuid.UUID(*req.CategoryId).String()
		catIDPtr = &s
	}
	var tags []string
	if req.Tags != nil {
		tags = *req.Tags
	}

	corrID := logging.CorrelationIDFromContext(c.Request.Context())
	created, err := h.events.CreateEvent(c.Request.Context(), corrID, principal.UserID, app.CreateEventInput{
		OrganizationID:   orgIDPtr,
		OrganizationName: req.OrganizationName,
		Title:            req.Title,
		Slug:             req.Slug,
		Description:      req.Description,
		CategoryID:       catIDPtr,
		Tags:             tags,
		StartsAt:         req.StartsAt,
		EndsAt:           req.EndsAt,
		Timezone:         req.Timezone,
		City:             req.City,
		Format:           string(req.Format),
		VenueName:        req.VenueName,
		VenueAddress:     req.VenueAddress,
		OnlineURL:        req.OnlineUrl,
		CoverImage:       fromAPICoverImage(req.CoverImage),
	})
	if err != nil {
		writeCoreDomainError(c, h.logger, "create event failed", err)
		return
	}

	c.JSON(http.StatusCreated, mapEventDetail(created))
}

// GetEvent handles GET /v1/events/{idOrSlug} with ETag caching and member-only draft visibility.
func (h *EventHandler) GetEvent(c *gin.Context, idOrSlug string) {
	viewerID := ""
	if p, ok := optionalPrincipal(c); ok {
		viewerID = p.UserID
	}

	details, err := h.events.GetEvent(c.Request.Context(), viewerID, idOrSlug)
	if err != nil {
		writeCoreDomainError(c, h.logger, "get event failed", err)
		return
	}

	etag := computeEventETag(details)
	c.Header("ETag", etag)
	c.Header("Vary", "Authorization")
	if details.Event.Status == domain.EventDraft || viewerID != "" {
		c.Header("Cache-Control", "private, max-age=30")
	} else {
		c.Header("Cache-Control", "public, max-age=30, stale-while-revalidate=60")
	}

	if etagMatches(c.GetHeader("If-None-Match"), etag) {
		c.Status(http.StatusNotModified)
		return
	}

	c.JSON(http.StatusOK, mapEventDetail(details))
}

// UpdateEvent handles PATCH /v1/events/{id} (staff+).
func (h *EventHandler) UpdateEvent(c *gin.Context, id corev1.EventIDParam) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	var req corev1.UpdateEventJSONRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		writeBindError(c, err)
		return
	}

	var catIDPtr *string
	if req.CategoryId != nil {
		s := uuid.UUID(*req.CategoryId).String()
		catIDPtr = &s
	}
	var formatPtr *string
	if req.Format != nil {
		s := string(*req.Format)
		formatPtr = &s
	}

	corrID := logging.CorrelationIDFromContext(c.Request.Context())
	updated, err := h.events.UpdateEvent(c.Request.Context(), corrID, principal.UserID, id.String(), app.UpdateEventInput{
		Title:        req.Title,
		Slug:         req.Slug,
		Description:  req.Description,
		CategoryID:   catIDPtr,
		Tags:         req.Tags,
		StartsAt:     req.StartsAt,
		EndsAt:       req.EndsAt,
		Timezone:     req.Timezone,
		City:         req.City,
		Format:       formatPtr,
		VenueName:    req.VenueName,
		VenueAddress: req.VenueAddress,
		OnlineURL:    req.OnlineUrl,
		CoverImage:   fromAPICoverImage(req.CoverImage),
	})
	if err != nil {
		writeCoreDomainError(c, h.logger, "update event failed", err)
		return
	}

	c.JSON(http.StatusOK, mapEventDetail(updated))
}

// DeleteEvent handles DELETE /v1/events/{id} (owner; draft & never published only).
func (h *EventHandler) DeleteEvent(c *gin.Context, id corev1.EventIDParam) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	if err := h.events.DeleteDraftEvent(c.Request.Context(), principal.UserID, id.String()); err != nil {
		writeCoreDomainError(c, h.logger, "delete event failed", err)
		return
	}
	c.Status(http.StatusNoContent)
}

// PublishEvent handles POST /v1/events/{id}/publish (staff+).
func (h *EventHandler) PublishEvent(c *gin.Context, id corev1.EventIDParam) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	corrID := logging.CorrelationIDFromContext(c.Request.Context())
	updated, err := h.events.PublishEvent(c.Request.Context(), corrID, principal.UserID, id.String())
	if err != nil {
		writeCoreDomainError(c, h.logger, "publish event failed", err)
		return
	}
	c.JSON(http.StatusOK, mapEventDetail(updated))
}

// CloseEvent handles POST /v1/events/{id}/close (staff+).
func (h *EventHandler) CloseEvent(c *gin.Context, id corev1.EventIDParam) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	corrID := logging.CorrelationIDFromContext(c.Request.Context())
	updated, err := h.events.CloseEvent(c.Request.Context(), corrID, principal.UserID, id.String())
	if err != nil {
		writeCoreDomainError(c, h.logger, "close event failed", err)
		return
	}
	c.JSON(http.StatusOK, mapEventDetail(updated))
}

// CancelEvent handles POST /v1/events/{id}/cancel (owner only).
func (h *EventHandler) CancelEvent(c *gin.Context, id corev1.EventIDParam) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	corrID := logging.CorrelationIDFromContext(c.Request.Context())
	updated, err := h.events.CancelEvent(c.Request.Context(), corrID, principal.UserID, id.String())
	if err != nil {
		writeCoreDomainError(c, h.logger, "cancel event failed", err)
		return
	}
	c.JSON(http.StatusOK, mapEventDetail(updated))
}

// GetEventCalendarICS handles GET /v1/events/{id}/calendar.ics.
func (h *EventHandler) GetEventCalendarICS(c *gin.Context, id corev1.EventIDParam) {
	viewerID := ""
	if p, ok := optionalPrincipal(c); ok {
		viewerID = p.UserID
	}

	ics, slug, err := h.events.BuildEventICS(c.Request.Context(), viewerID, id.String())
	if err != nil {
		writeCoreDomainError(c, h.logger, "build event calendar failed", err)
		return
	}

	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.ics"`, slug))
	c.Header("Vary", "Authorization")
	c.Data(http.StatusOK, "text/calendar; charset=utf-8", []byte(ics))
}

// ListOrganizationEvents handles GET /v1/organizations/{idOrSlug}/events.
func (h *EventHandler) ListOrganizationEvents(c *gin.Context, idOrSlug string, params corev1.ListOrganizationEventsParams) {
	viewerID := ""
	if p, ok := optionalPrincipal(c); ok {
		viewerID = p.UserID
	}

	when := "upcoming"
	if params.When != nil {
		when = string(*params.When)
	}
	var statusFilter *domain.EventStatus
	if params.Status != nil {
		st, err := domain.ParseEventStatus(string(*params.Status))
		if err != nil {
			httpx.WriteProblem(c, http.StatusUnprocessableEntity, "validation_error", "Invalid input", err.Error())
			return
		}
		statusFilter = &st
	}
	limit := 20
	if params.Limit != nil {
		limit = *params.Limit
	}
	cursor := ""
	if params.Cursor != nil {
		cursor = *params.Cursor
	}

	items, nextCursor, err := h.events.ListOrganizationEvents(c.Request.Context(), viewerID, idOrSlug, when, statusFilter, limit, cursor)
	if err != nil {
		writeCoreDomainError(c, h.logger, "list organization events failed", err)
		return
	}

	if statusFilter == nil {
		c.Header("Cache-Control", "public, max-age=30, stale-while-revalidate=60")
	} else {
		setNoStore(c)
	}

	out := make([]corev1.EventSummary, 0, len(items))
	for _, item := range items {
		out = append(out, mapEventSummary(item))
	}
	c.JSON(http.StatusOK, corev1.EventListResponse{
		Items:      out,
		NextCursor: nextCursor,
	})
}

// ListCategories handles GET /v1/categories.
func (h *EventHandler) ListCategories(c *gin.Context) {
	cats, tags, err := h.events.ListCategories(c.Request.Context())
	if err != nil {
		writeCoreDomainError(c, h.logger, "list categories failed", err)
		return
	}

	c.Header("Cache-Control", "public, max-age=300, stale-while-revalidate=600")
	apiCats := make([]corev1.CategoryItem, 0, len(cats))
	for _, cat := range cats {
		cid, _ := uuid.Parse(cat.ID)
		apiCats = append(apiCats, corev1.CategoryItem{
			Id:   openapi_types.UUID(cid),
			Slug: cat.Slug,
			Name: cat.Name,
		})
	}
	apiTags := make([]corev1.TagItem, 0, len(tags))
	for _, tag := range tags {
		tid, _ := uuid.Parse(tag.ID)
		apiTags = append(apiTags, corev1.TagItem{
			Id:   openapi_types.UUID(tid),
			Slug: tag.Slug,
			Name: tag.Name,
		})
	}
	c.JSON(http.StatusOK, corev1.CategoryListResponse{
		Categories: apiCats,
		Tags:       apiTags,
	})
}

// PresignUpload handles POST /v1/uploads/presign.
func (h *EventHandler) PresignUpload(c *gin.Context) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	var req corev1.PresignUploadJSONRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		writeBindError(c, err)
		return
	}

	presigned, err := h.uploads.Presign(c.Request.Context(), principal.UserID, string(req.ContentType), req.ContentLength)
	if err != nil {
		writeCoreDomainError(c, h.logger, "presign upload failed", err)
		return
	}

	c.JSON(http.StatusOK, corev1.PresignUploadResponse{
		UploadUrl:  presigned.UploadURL,
		Method:     presigned.Method,
		Headers:    presigned.Headers,
		ExpiresAt:  presigned.ExpiresAt.UTC(),
		CoverImage: *toAPICoverImage(&presigned.CoverImage),
	})
}

// PutLocalUpload handles PUT /v1/uploads/local/{objectKey} for signed local dev uploads (ADR-0017).
func (h *EventHandler) PutLocalUpload(c *gin.Context, objectKey corev1.UploadKeyParam, params corev1.PutLocalUploadParams) {
	setNoStore(c)
	if h.localStorage == nil {
		httpx.WriteProblem(c, http.StatusNotFound, "not_found", "Not supported", "Local uploads are disabled")
		return
	}

	maxAllowed := params.MaxBytes
	if maxAllowed <= 0 || maxAllowed > domain.MaxUploadBytes {
		httpx.WriteProblem(c, http.StatusForbidden, "invalid_signature", "Forbidden", "Invalid or expired upload signature")
		return
	}

	data, err := io.ReadAll(io.LimitReader(c.Request.Body, maxAllowed+1))
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			httpx.WriteProblem(c, http.StatusRequestEntityTooLarge, "payload_too_large", "Payload too large", "Uploaded file exceeds limit")
			return
		}
		httpx.WriteProblem(c, http.StatusBadRequest, "bad_request", "Read error", "Could not read upload body")
		return
	}

	publicURL, bytesWritten, err := h.localStorage.Store(objectKey, params.ContentType, params.MaxBytes, params.Expires, params.Sig, data)
	if err != nil {
		switch {
		case errors.Is(err, storage.ErrSignatureInvalid):
			httpx.WriteProblem(c, http.StatusForbidden, "invalid_signature", "Forbidden", "Invalid or expired upload signature")
		case errors.Is(err, storage.ErrUploadTooLarge):
			httpx.WriteProblem(c, http.StatusRequestEntityTooLarge, "payload_too_large", "Payload too large", "Uploaded file exceeds signed max_bytes")
		case errors.Is(err, storage.ErrUploadEmpty):
			httpx.WriteProblem(c, http.StatusUnprocessableEntity, "validation_error", "Invalid input", "Upload payload cannot be empty")
		default:
			writeCoreDomainError(c, h.logger, "store local upload failed", err)
		}
		return
	}

	c.JSON(http.StatusOK, corev1.LocalUploadStoredResponse{
		ObjectKey: objectKey,
		Url:       publicURL,
		Bytes:     bytesWritten,
	})
}

// GetLocalUpload handles GET /v1/uploads/local/{objectKey} for serving uploaded images in dev.
func (h *EventHandler) GetLocalUpload(c *gin.Context, objectKey corev1.UploadKeyParam) {
	if h.localStorage == nil {
		httpx.WriteProblem(c, http.StatusNotFound, "not_found", "Not found", "Uploaded image not found")
		return
	}

	data, contentType, err := h.localStorage.Read(objectKey)
	if err != nil {
		writeCoreDomainError(c, h.logger, "read local upload failed", err)
		return
	}

	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Cache-Control", "public, max-age=86400, immutable")
	c.Data(http.StatusOK, contentType, data)
}

// AdminListEvents handles GET /v1/admin/events (admin only).
func (h *EventHandler) AdminListEvents(c *gin.Context, params corev1.AdminListEventsParams) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	var statusFilter *domain.EventStatus
	if params.Status != nil {
		st, err := domain.ParseEventStatus(string(*params.Status))
		if err != nil {
			httpx.WriteProblem(c, http.StatusUnprocessableEntity, "validation_error", "Invalid input", err.Error())
			return
		}
		statusFilter = &st
	}
	limit := 20
	if params.Limit != nil {
		limit = *params.Limit
	}
	cursor := ""
	if params.Cursor != nil {
		cursor = *params.Cursor
	}

	items, nextCursor, err := h.events.AdminListEvents(c.Request.Context(), principal.UserID, statusFilter, limit, cursor)
	if err != nil {
		writeCoreDomainError(c, h.logger, "admin list events failed", err)
		return
	}

	out := make([]corev1.AdminEventItem, 0, len(items))
	for _, item := range items {
		out = append(out, corev1.AdminEventItem{
			Event:                mapEventSummary(item.Event),
			EverPublished:        item.EverPublished,
			PublishedAt:          toUTCTimePtr(item.PublishedAt),
			UnpublishedByAdminAt: toUTCTimePtr(item.UnpublishedByAdminAt),
			CreatedAt:            item.CreatedAt.UTC(),
		})
	}
	c.JSON(http.StatusOK, corev1.AdminEventListResponse{
		Items:      out,
		NextCursor: nextCursor,
	})
}

// AdminUnpublishEvent handles POST /v1/admin/events/{id}/unpublish (admin only).
func (h *EventHandler) AdminUnpublishEvent(c *gin.Context, id corev1.EventIDParam) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	if c.Request.ContentLength > 0 {
		var req corev1.AdminUnpublishEventJSONRequestBody
		if err := c.ShouldBindJSON(&req); err != nil {
			writeBindError(c, err)
			return
		}
	}

	corrID := logging.CorrelationIDFromContext(c.Request.Context())
	updated, err := h.events.AdminUnpublishEvent(c.Request.Context(), corrID, principal.UserID, id.String())
	if err != nil {
		writeCoreDomainError(c, h.logger, "admin unpublish event failed", err)
		return
	}

	c.JSON(http.StatusOK, mapEventDetail(updated))
}

// AdminListUsers handles GET /v1/admin/users (admin only).
func (h *EventHandler) AdminListUsers(c *gin.Context, params corev1.AdminListUsersParams) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	q := ""
	if params.Q != nil {
		q = *params.Q
	}
	limit := 20
	if params.Limit != nil {
		limit = *params.Limit
	}
	cursor := ""
	if params.Cursor != nil {
		cursor = *params.Cursor
	}

	users, nextCursor, err := h.events.AdminListUsers(c.Request.Context(), principal.UserID, q, limit, cursor)
	if err != nil {
		writeCoreDomainError(c, h.logger, "admin list users failed", err)
		return
	}

	out := make([]corev1.UserProfile, 0, len(users))
	for _, u := range users {
		out = append(out, mapUser(u))
	}
	c.JSON(http.StatusOK, corev1.AdminUserListResponse{
		Items:      out,
		NextCursor: nextCursor,
	})
}

func mapEventSummaryPtr(in *domain.EventSummary) *corev1.EventSummary {
	if in == nil {
		return nil
	}
	s := mapEventSummary(*in)
	return &s
}

func mapEventSummary(s domain.EventSummary) corev1.EventSummary {
	eid, _ := uuid.Parse(s.ID)
	return corev1.EventSummary{
		Id:           openapi_types.UUID(eid),
		Slug:         s.Slug,
		Title:        s.Title,
		Status:       corev1.EventStatus(s.Status),
		StartsAt:     s.StartsAt.UTC(),
		EndsAt:       s.EndsAt.UTC(),
		Timezone:     s.Timezone,
		City:         s.City,
		Format:       corev1.EventFormat(s.Format),
		CoverImage:   toAPICoverImage(s.CoverImage),
		PriceSummary: mapPriceSummary(s.PriceSummary),
		Organization: mapOrgMini(s.Organization),
	}
}

func mapEventDetail(d domain.EventDetails) corev1.EventDetailResponse {
	eid, _ := uuid.Parse(d.Event.ID)
	var cat *corev1.CategoryItem
	if d.Category != nil {
		cid, _ := uuid.Parse(d.Category.ID)
		cat = &corev1.CategoryItem{
			Id:   openapi_types.UUID(cid),
			Slug: d.Category.Slug,
			Name: d.Category.Name,
		}
	}
	tags := make([]corev1.TagItem, 0, len(d.Tags))
	for _, t := range d.Tags {
		tid, _ := uuid.Parse(t.ID)
		tags = append(tags, corev1.TagItem{
			Id:   openapi_types.UUID(tid),
			Slug: t.Slug,
			Name: t.Name,
		})
	}
	return corev1.EventDetailResponse{
		Id:                   openapi_types.UUID(eid),
		Slug:                 d.Event.Slug,
		Title:                d.Event.Title,
		Description:          d.Event.Description,
		Status:               corev1.EventStatus(d.Event.Status),
		EverPublished:        d.Event.EverPublished,
		PublishedAt:          toUTCTimePtr(d.Event.PublishedAt),
		UnpublishedByAdminAt: toUTCTimePtr(d.Event.UnpublishedByAdminAt),
		StartsAt:             d.Event.StartsAt.UTC(),
		EndsAt:               d.Event.EndsAt.UTC(),
		Timezone:             d.Event.Timezone,
		City:                 d.Event.City,
		Format:               corev1.EventFormat(d.Event.Format),
		Category:             cat,
		Tags:                 tags,
		VenueName:            d.Event.VenueName,
		VenueAddress:         d.Event.VenueAddress,
		OnlineUrl:            d.Event.OnlineURL,
		CoverImage:           toAPICoverImage(d.Event.CoverImage),
		PriceSummary:         mapPriceSummary(d.PriceSummary),
		Organization:         mapOrgMini(d.Organization),
		CreatedAt:            d.Event.CreatedAt.UTC(),
		UpdatedAt:            d.Event.UpdatedAt.UTC(),
	}
}

func mapPriceSummary(p domain.PriceSummary) corev1.PriceSummary {
	return corev1.PriceSummary{
		IsFree:   p.IsFree,
		From:     p.From,
		Currency: p.Currency,
	}
}

func toAPICoverImage(in *domain.CoverImage) *corev1.CoverImage {
	if in == nil {
		return nil
	}
	return &corev1.CoverImage{
		Thumb: in.Thumb,
		Card:  in.Card,
		Full:  in.Full,
	}
}

func fromAPICoverImage(in *corev1.CoverImage) *domain.CoverImage {
	if in == nil {
		return nil
	}
	return &domain.CoverImage{
		Thumb: in.Thumb,
		Card:  in.Card,
		Full:  in.Full,
	}
}

func toUTCTimePtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	utc := t.UTC()
	return &utc
}

func computeEventETag(d domain.EventDetails) string {
	online := ""
	if d.Event.OnlineURL != nil {
		online = *d.Event.OnlineURL
	}
	// Distinguish member responses (which may contain online_url) from anonymous cached responses.
	raw := fmt.Sprintf("%s|%s|%s|%s|%t",
		d.Event.ID,
		d.Event.Status,
		d.Event.UpdatedAt.UTC().Format(time.RFC3339Nano),
		strings.TrimSpace(online),
		d.Event.OnlineURL != nil,
	)
	sum := sha256.Sum256([]byte(raw))
	return `"` + hex.EncodeToString(sum[:12]) + `"`
}
