// Package v1 implements ticketing's HTTP v1 REST handlers generated from contracts/openapi/ticketing/v1.yaml.
package v1

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	ticketingv1 "event-platform/gen/openapi/ticketing/v1"
	"event-platform/libs/authn"
	"event-platform/libs/httpx"
	"event-platform/services/ticketing/internal/app"
	"event-platform/services/ticketing/internal/domain"
)

var _ ticketingv1.ServerInterface = (*TicketingHandler)(nil)

// TicketingHandler serves ticketing catalog, registration, ticket, and check-in endpoints.
type TicketingHandler struct {
	catalog  *app.CatalogUseCase
	regs     *app.RegistrationUseCase
	checkins *app.CheckInUseCase
	logger   *slog.Logger
}

// NewTicketingHandler constructs a TicketingHandler.
func NewTicketingHandler(catalog *app.CatalogUseCase, regs *app.RegistrationUseCase, checkins *app.CheckInUseCase, logger *slog.Logger) *TicketingHandler {
	return &TicketingHandler{
		catalog:  catalog,
		regs:     regs,
		checkins: checkins,
		logger:   logger,
	}
}

// ListTicketTypes handles GET /v1/events/{id}/ticket-types with availability buckets and ETag caching.
func (h *TicketingHandler) ListTicketTypes(c *gin.Context, id ticketingv1.ResourceIDParam) {
	viewerID := ""
	if p, ok := authn.PrincipalFromGin(c); ok {
		viewerID = p.UserID
	}

	items, ev, err := h.catalog.ListPublicTicketTypes(c.Request.Context(), viewerID, id.String())
	if err != nil {
		h.writeError(c, "list ticket types failed", err)
		return
	}

	etag := computeTicketTypesETag(ev, items)
	setEventPublicCacheHeaders(c, ev.Status, etag)
	if etagMatches(c.GetHeader("If-None-Match"), etag) {
		c.Status(http.StatusNotModified)
		return
	}

	out := make([]ticketingv1.PublicTicketType, 0, len(items))
	for _, tt := range items {
		tid, _ := uuid.Parse(tt.ID)
		eid, _ := uuid.Parse(tt.EventID)
		out = append(out, ticketingv1.PublicTicketType{
			Id:           openapi_types.UUID(tid),
			EventId:      openapi_types.UUID(eid),
			Name:         tt.Name,
			Description:  tt.Description,
			Price:        mapMoney(tt.Price),
			Availability: ticketingv1.AvailabilityBucket(domain.ComputeAvailability(tt.Capacity, tt.SoldCount, tt.HeldCount)),
			SalesStartAt: toUTCPtr(tt.SalesStart),
			SalesEndAt:   toUTCPtr(tt.SalesEnd),
			Position:     int(tt.Position),
		})
	}
	c.JSON(http.StatusOK, ticketingv1.PublicTicketTypeListResponse{Items: out})
}

// CreateTicketType handles POST /v1/events/{id}/ticket-types (staff+).
func (h *TicketingHandler) CreateTicketType(c *gin.Context, id ticketingv1.ResourceIDParam) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	var req ticketingv1.CreateTicketTypeJSONRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		writeBindError(c, err)
		return
	}

	capPtr, err := toInt32Ptr(req.Capacity, "capacity")
	if err != nil {
		httpx.WriteProblem(c, http.StatusUnprocessableEntity, "validation_error", "Invalid input", err.Error())
		return
	}
	posPtr, err := toInt32Ptr(req.Position, "position")
	if err != nil {
		httpx.WriteProblem(c, http.StatusUnprocessableEntity, "validation_error", "Invalid input", err.Error())
		return
	}

	created, err := h.catalog.CreateTicketType(c.Request.Context(), principal.UserID, id.String(), app.CreateTicketTypeInput{
		Name:             req.Name,
		Description:      req.Description,
		PriceAmountMinor: req.PriceAmountMinor,
		Currency:         req.Currency,
		Capacity:         capPtr,
		SalesStartAt:     req.SalesStartAt,
		SalesEndAt:       req.SalesEndAt,
		Position:         posPtr,
	})
	if err != nil {
		h.writeError(c, "create ticket type failed", err)
		return
	}

	c.JSON(http.StatusCreated, mapOrganizerTicketType(created))
}

// UpdateTicketType handles PATCH /v1/ticket-types/{id} (staff+).
func (h *TicketingHandler) UpdateTicketType(c *gin.Context, id ticketingv1.ResourceIDParam) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	var req ticketingv1.UpdateTicketTypeJSONRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		writeBindError(c, err)
		return
	}

	capPtr, err := toInt32Ptr(req.Capacity, "capacity")
	if err != nil {
		httpx.WriteProblem(c, http.StatusUnprocessableEntity, "validation_error", "Invalid input", err.Error())
		return
	}
	posPtr, err := toInt32Ptr(req.Position, "position")
	if err != nil {
		httpx.WriteProblem(c, http.StatusUnprocessableEntity, "validation_error", "Invalid input", err.Error())
		return
	}

	updated, err := h.catalog.UpdateTicketType(c.Request.Context(), principal.UserID, id.String(), app.UpdateTicketTypeInput{
		Name:             req.Name,
		Description:      req.Description,
		PriceAmountMinor: req.PriceAmountMinor,
		Currency:         req.Currency,
		Capacity:         capPtr,
		SalesStartAt:     req.SalesStartAt,
		SalesEndAt:       req.SalesEndAt,
		Position:         posPtr,
	})
	if err != nil {
		h.writeError(c, "update ticket type failed", err)
		return
	}

	c.JSON(http.StatusOK, mapOrganizerTicketType(updated))
}

// DeleteTicketType handles DELETE /v1/ticket-types/{id} (staff+, unused only).
func (h *TicketingHandler) DeleteTicketType(c *gin.Context, id ticketingv1.ResourceIDParam) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	if err := h.catalog.DeleteTicketType(c.Request.Context(), principal.UserID, id.String()); err != nil {
		h.writeError(c, "delete ticket type failed", err)
		return
	}
	c.Status(http.StatusNoContent)
}

// GetRegistrationSettings handles GET /v1/events/{id}/registration-settings (staff+).
func (h *TicketingHandler) GetRegistrationSettings(c *gin.Context, id ticketingv1.ResourceIDParam) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	settings, err := h.catalog.GetRegistrationSettings(c.Request.Context(), principal.UserID, id.String())
	if err != nil {
		h.writeError(c, "get registration settings failed", err)
		return
	}
	c.JSON(http.StatusOK, mapRegistrationSettings(settings))
}

// PutRegistrationSettings handles PUT /v1/events/{id}/registration-settings (staff+).
func (h *TicketingHandler) PutRegistrationSettings(c *gin.Context, id ticketingv1.ResourceIDParam) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	var req ticketingv1.PutRegistrationSettingsJSONRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		writeBindError(c, err)
		return
	}
	evCap, err := toInt32Ptr(req.EventCapacity, "event_capacity")
	if err != nil {
		httpx.WriteProblem(c, http.StatusUnprocessableEntity, "validation_error", "Invalid input", err.Error())
		return
	}

	saved, err := h.catalog.PutRegistrationSettings(c.Request.Context(), principal.UserID, id.String(), string(req.Mode), evCap, req.WaitlistEnabled)
	if err != nil {
		h.writeError(c, "put registration settings failed", err)
		return
	}
	c.JSON(http.StatusOK, mapRegistrationSettings(saved))
}

// ListRegistrationQuestions handles GET /v1/events/{id}/registration-questions with ETag caching.
func (h *TicketingHandler) ListRegistrationQuestions(c *gin.Context, id ticketingv1.ResourceIDParam) {
	viewerID := ""
	if p, ok := authn.PrincipalFromGin(c); ok {
		viewerID = p.UserID
	}

	items, ev, err := h.catalog.ListPublicRegistrationQuestions(c.Request.Context(), viewerID, id.String())
	if err != nil {
		h.writeError(c, "list registration questions failed", err)
		return
	}

	etag := computeQuestionsETag(ev, items)
	setEventPublicCacheHeaders(c, ev.Status, etag)
	if etagMatches(c.GetHeader("If-None-Match"), etag) {
		c.Status(http.StatusNotModified)
		return
	}

	c.JSON(http.StatusOK, mapQuestionList(items))
}

// PutRegistrationQuestions handles PUT /v1/events/{id}/registration-questions (staff+).
func (h *TicketingHandler) PutRegistrationQuestions(c *gin.Context, id ticketingv1.ResourceIDParam) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	var req ticketingv1.PutRegistrationQuestionsJSONRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		writeBindError(c, err)
		return
	}

	inputs := make([]domain.QuestionInput, 0, len(req.Questions))
	for _, q := range req.Questions {
		var opts []string
		if q.Options != nil {
			opts = *q.Options
		}
		inputs = append(inputs, domain.QuestionInput{
			Label:        q.Label,
			QuestionType: string(q.QuestionType),
			Required:     q.Required,
			Options:      opts,
		})
	}

	saved, err := h.catalog.PutRegistrationQuestions(c.Request.Context(), principal.UserID, id.String(), inputs)
	if err != nil {
		h.writeError(c, "put registration questions failed", err)
		return
	}
	c.JSON(http.StatusOK, mapQuestionList(saved))
}

func (h *TicketingHandler) writeError(c *gin.Context, logMsg string, err error) {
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
		h.logger.ErrorContext(c.Request.Context(), logMsg, slog.Any("error", err))
		httpx.WriteProblem(c, http.StatusInternalServerError, "internal_error", "Internal server error", "An unexpected error occurred")
	}
}

func mustPrincipal(c *gin.Context) (authn.Principal, bool) {
	p, ok := authn.PrincipalFromGin(c)
	if !ok {
		httpx.WriteProblem(c, http.StatusUnauthorized, "unauthorized", "Unauthorized", "Authentication required")
		return authn.Principal{}, false
	}
	return p, true
}

func writeBindError(c *gin.Context, err error) {
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		httpx.WriteProblem(c, http.StatusRequestEntityTooLarge, "payload_too_large", "Request too large", "Request body exceeds size limit")
		return
	}
	httpx.WriteProblem(c, http.StatusBadRequest, "bad_request", "Malformed JSON body", "Request body could not be parsed")
}

func setNoStore(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("Pragma", "no-cache")
}

func setEventPublicCacheHeaders(c *gin.Context, status domain.EventStatus, etag string) {
	c.Header("ETag", etag)
	c.Header("Vary", "Authorization")
	if status == domain.EventDraft {
		setNoStore(c)
		return
	}
	c.Header("Cache-Control", "public, max-age=15, stale-while-revalidate=30")
}

func mapMoney(m domain.Money) ticketingv1.Money {
	return ticketingv1.Money{
		AmountMinor: m.AmountMinor,
		Currency:    m.Currency,
	}
}

func mapOrganizerTicketType(tt domain.TicketType) ticketingv1.OrganizerTicketType {
	tid, _ := uuid.Parse(tt.ID)
	eid, _ := uuid.Parse(tt.EventID)
	var capPtr *int
	if tt.Capacity != nil {
		c := int(*tt.Capacity)
		capPtr = &c
	}
	return ticketingv1.OrganizerTicketType{
		Id:           openapi_types.UUID(tid),
		EventId:      openapi_types.UUID(eid),
		Name:         tt.Name,
		Description:  tt.Description,
		Price:        mapMoney(tt.Price),
		Capacity:     capPtr,
		SoldCount:    int(tt.SoldCount),
		HeldCount:    int(tt.HeldCount),
		Availability: ticketingv1.AvailabilityBucket(domain.ComputeAvailability(tt.Capacity, tt.SoldCount, tt.HeldCount)),
		SalesStartAt: toUTCPtr(tt.SalesStart),
		SalesEndAt:   toUTCPtr(tt.SalesEnd),
		Position:     int(tt.Position),
		CreatedAt:    tt.CreatedAt.UTC(),
		UpdatedAt:    tt.UpdatedAt.UTC(),
	}
}

func mapRegistrationSettings(s domain.RegistrationSettings) ticketingv1.RegistrationSettings {
	eid, _ := uuid.Parse(s.EventID)
	var capPtr *int
	if s.EventCapacity != nil {
		c := int(*s.EventCapacity)
		capPtr = &c
	}
	return ticketingv1.RegistrationSettings{
		EventId:         openapi_types.UUID(eid),
		Mode:            ticketingv1.RegistrationMode(s.Mode),
		EventCapacity:   capPtr,
		WaitlistEnabled: s.WaitlistEnabled,
		UpdatedAt:       s.UpdatedAt.UTC(),
	}
}

func mapQuestionList(items []domain.RegistrationQuestion) ticketingv1.RegistrationQuestionListResponse {
	out := make([]ticketingv1.RegistrationQuestion, 0, len(items))
	for _, q := range items {
		qid, _ := uuid.Parse(q.ID)
		eid, _ := uuid.Parse(q.EventID)
		var optsPtr *[]string
		if len(q.Options) > 0 {
			cp := make([]string, len(q.Options))
			copy(cp, q.Options)
			optsPtr = &cp
		}
		out = append(out, ticketingv1.RegistrationQuestion{
			Id:           openapi_types.UUID(qid),
			EventId:      openapi_types.UUID(eid),
			Position:     int(q.Position),
			Label:        q.Label,
			QuestionType: ticketingv1.QuestionType(q.QuestionType),
			Required:     q.Required,
			Options:      optsPtr,
		})
	}
	return ticketingv1.RegistrationQuestionListResponse{Items: out}
}

func toInt32Ptr(v *int, field string) (*int32, error) {
	if v == nil {
		return nil, nil
	}
	if *v < math.MinInt32 || *v > math.MaxInt32 {
		return nil, fmt.Errorf("%w: %s is out of int32 range", domain.ErrValidation, field)
	}
	x := int32(*v)
	return &x, nil
}

func toUTCPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

func computeTicketTypesETag(ev domain.EventRM, items []domain.TicketType) string {
	var b strings.Builder
	b.WriteString(ev.EventID + "|" + string(ev.Status))
	for _, tt := range items {
		avail := domain.ComputeAvailability(tt.Capacity, tt.SoldCount, tt.HeldCount)
		_, _ = fmt.Fprintf(&b, "|%s:%s:%d:%s:%s:%d",
			tt.ID, tt.Name, tt.Price.AmountMinor, tt.Price.Currency, avail, tt.UpdatedAt.UTC().UnixNano(),
		)
	}
	sum := sha256.Sum256([]byte(b.String()))
	return `"` + hex.EncodeToString(sum[:12]) + `"`
}

func computeQuestionsETag(ev domain.EventRM, items []domain.RegistrationQuestion) string {
	var b strings.Builder
	b.WriteString(ev.EventID + "|" + string(ev.Status))
	for _, q := range items {
		_, _ = fmt.Fprintf(&b, "|%s:%d:%s:%s:%t:%s:%d",
			q.ID, q.Position, q.Label, q.QuestionType, q.Required, strings.Join(q.Options, ","), q.UpdatedAt.UTC().UnixNano(),
		)
	}
	sum := sha256.Sum256([]byte(b.String()))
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
