package v1

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	ticketingv1 "event-platform/gen/openapi/ticketing/v1"
	"event-platform/libs/httpx"
	"event-platform/libs/logging"
	"event-platform/services/ticketing/internal/app"
	"event-platform/services/ticketing/internal/domain"
)

// CreateRegistration handles POST /v1/events/{id}/registrations with Idempotency-Key replay (R2)
// and atomic inventory reservation (R1).
func (h *TicketingHandler) CreateRegistration(
	c *gin.Context,
	id ticketingv1.ResourceIDParam,
	params ticketingv1.CreateRegistrationParams,
) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}
	idemKey := strings.TrimSpace(string(params.IdempotencyKey))
	if idemKey == "" || len(idemKey) > 255 {
		httpx.WriteProblem(c, http.StatusUnprocessableEntity, "validation_error", "Invalid input", "Idempotency-Key must be 1..255 characters")
		return
	}

	var req ticketingv1.CreateRegistrationJSONRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		writeBindError(c, err)
		return
	}

	var answers []domain.AnswerInput
	if req.Answers != nil {
		answers = make([]domain.AnswerInput, 0, len(*req.Answers))
		for _, a := range *req.Answers {
			answers = append(answers, domain.AnswerInput{
				QuestionID: a.QuestionId.String(),
				Value:      a.Value,
			})
		}
	}

	res, err := h.regs.Register(c.Request.Context(), principal.UserID, id.String(), app.CreateRegistrationInput{
		TicketTypeID:   req.TicketTypeId.String(),
		HolderName:     req.HolderName,
		Answers:        answers,
		IdempotencyKey: idemKey,
		CorrelationID:  logging.CorrelationIDFromContext(c.Request.Context()),
		TokenName:      principal.Name,
	})
	if err != nil {
		h.writeError(c, "create registration failed", err)
		return
	}

	status := http.StatusCreated
	if res.Replayed && res.ReplayStatus >= 200 && res.ReplayStatus < 600 {
		status = res.ReplayStatus
	}
	var ticketPtr *ticketingv1.Ticket
	if res.Ticket != nil {
		t := mapTicketForViewer(*res.Ticket, principal.UserID)
		ticketPtr = &t
	}
	c.JSON(status, ticketingv1.CreateRegistrationResponse{
		Registration: mapRegistration(res.Registration),
		Ticket:       ticketPtr,
	})
}

// ListMyRegistrations handles GET /v1/me/registrations.
func (h *TicketingHandler) ListMyRegistrations(c *gin.Context, params ticketingv1.ListMyRegistrationsParams) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	var eventID *string
	if params.EventId != nil {
		s := params.EventId.String()
		eventID = &s
	}
	afterTime, afterID, err := decodeCursor(params.Cursor)
	if err != nil {
		httpx.WriteProblem(c, http.StatusBadRequest, "bad_request", "Invalid cursor", err.Error())
		return
	}
	limit := 20
	if params.Limit != nil {
		limit = *params.Limit
	}

	items, nextTime, nextID, err := h.regs.ListMyRegistrations(c.Request.Context(), principal.UserID, eventID, afterTime, afterID, limit)
	if err != nil {
		h.writeError(c, "list my registrations failed", err)
		return
	}
	c.JSON(http.StatusOK, ticketingv1.EventRegistrationListResponse{
		Items:      mapRegistrationDetailsSlice(items, principal.UserID),
		NextCursor: encodeCursor(nextTime, nextID),
	})
}

// GetRegistration handles GET /v1/registrations/{id} (registrant or org staff+).
func (h *TicketingHandler) GetRegistration(c *gin.Context, id ticketingv1.ResourceIDParam) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	details, err := h.regs.GetRegistration(c.Request.Context(), principal.UserID, id.String())
	if err != nil {
		h.writeError(c, "get registration failed", err)
		return
	}
	c.JSON(http.StatusOK, mapRegistrationDetails(details, principal.UserID))
}

// CancelRegistration handles DELETE /v1/registrations/{id}.
func (h *TicketingHandler) CancelRegistration(c *gin.Context, id ticketingv1.ResourceIDParam) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	corrID := logging.CorrelationIDFromContext(c.Request.Context())
	if err := h.regs.CancelMyRegistration(c.Request.Context(), principal.UserID, id.String(), corrID); err != nil {
		h.writeError(c, "cancel registration failed", err)
		return
	}
	c.Status(http.StatusNoContent)
}

// ListEventRegistrations handles GET /v1/events/{id}/registrations (staff or owner).
func (h *TicketingHandler) ListEventRegistrations(
	c *gin.Context,
	id ticketingv1.ResourceIDParam,
	params ticketingv1.ListEventRegistrationsParams,
) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	var statusFilter *domain.RegistrationStatus
	if params.Status != nil {
		st, pErr := domain.ParseRegistrationStatus(string(*params.Status))
		if pErr != nil {
			httpx.WriteProblem(c, http.StatusBadRequest, "bad_request", "Invalid status filter", pErr.Error())
			return
		}
		statusFilter = &st
	}
	var ttID *string
	if params.TicketTypeId != nil {
		s := params.TicketTypeId.String()
		ttID = &s
	}
	afterTime, afterID, err := decodeCursor(params.Cursor)
	if err != nil {
		httpx.WriteProblem(c, http.StatusBadRequest, "bad_request", "Invalid cursor", err.Error())
		return
	}
	limit := 20
	if params.Limit != nil {
		limit = *params.Limit
	}

	items, nextTime, nextID, err := h.regs.ListEventRegistrations(
		c.Request.Context(),
		principal.UserID,
		id.String(),
		statusFilter,
		ttID,
		afterTime,
		afterID,
		limit,
	)
	if err != nil {
		h.writeError(c, "list event registrations failed", err)
		return
	}
	c.JSON(http.StatusOK, ticketingv1.EventRegistrationListResponse{
		Items:      mapRegistrationDetailsSlice(items, principal.UserID),
		NextCursor: encodeCursor(nextTime, nextID),
	})
}

// DecideRegistrations handles POST /v1/events/{id}/registrations/decisions (staff or owner).
func (h *TicketingHandler) DecideRegistrations(c *gin.Context, id ticketingv1.ResourceIDParam) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	var req ticketingv1.DecideRegistrationsJSONRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		writeBindError(c, err)
		return
	}

	regIDs := make([]string, 0, len(req.RegistrationIds))
	for _, rid := range req.RegistrationIds {
		regIDs = append(regIDs, rid.String())
	}

	corrID := logging.CorrelationIDFromContext(c.Request.Context())
	regs, tickets, err := h.regs.BulkDecide(c.Request.Context(), principal.UserID, id.String(), string(req.Action), regIDs, corrID)
	if err != nil {
		h.writeError(c, "bulk decide registrations failed", err)
		return
	}

	outRegs := make([]ticketingv1.Registration, 0, len(regs))
	for _, r := range regs {
		outRegs = append(outRegs, mapRegistration(r))
	}
	outTickets := make([]ticketingv1.Ticket, 0, len(tickets))
	for _, t := range tickets {
		outTickets = append(outTickets, mapTicketForViewer(t, principal.UserID))
	}
	c.JSON(http.StatusOK, ticketingv1.DecideRegistrationsResponse{
		Registrations: outRegs,
		Tickets:       outTickets,
	})
}

// ExportEventRegistrations handles GET /v1/events/{id}/registrations/export (staff+, formula-safe CSV stream).
func (h *TicketingHandler) ExportEventRegistrations(
	c *gin.Context,
	id ticketingv1.ResourceIDParam,
	params ticketingv1.ExportEventRegistrationsParams,
) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	var statusFilter *domain.RegistrationStatus
	if params.Status != nil {
		st, pErr := domain.ParseRegistrationStatus(string(*params.Status))
		if pErr != nil {
			httpx.WriteProblem(c, http.StatusBadRequest, "bad_request", "Invalid status filter", pErr.Error())
			return
		}
		statusFilter = &st
	}
	var ttID *string
	if params.TicketTypeId != nil {
		s := params.TicketTypeId.String()
		ttID = &s
	}

	streamFn, err := h.regs.PrepareEventRegistrationsExport(
		c.Request.Context(),
		principal.UserID,
		id.String(),
		statusFilter,
		ttID,
	)
	if err != nil {
		h.writeError(c, "export event registrations failed", err)
		return
	}

	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="registrations-%s.csv"`, id.String()))
	c.Status(http.StatusOK)
	if streamErr := streamFn(c.Writer); streamErr != nil {
		h.logger.ErrorContext(c.Request.Context(), "stream registrations CSV failed", "error", streamErr)
	}
}

// ListMyTickets handles GET /v1/me/tickets.
func (h *TicketingHandler) ListMyTickets(c *gin.Context, params ticketingv1.ListMyTicketsParams) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	afterTime, afterID, err := decodeCursor(params.Cursor)
	if err != nil {
		httpx.WriteProblem(c, http.StatusBadRequest, "bad_request", "Invalid cursor", err.Error())
		return
	}
	limit := 20
	if params.Limit != nil {
		limit = *params.Limit
	}

	items, nextTime, nextID, err := h.regs.ListMyTickets(c.Request.Context(), principal.UserID, afterTime, afterID, limit)
	if err != nil {
		h.writeError(c, "list my tickets failed", err)
		return
	}
	out := make([]ticketingv1.Ticket, 0, len(items))
	for _, tk := range items {
		out = append(out, mapTicketForViewer(tk, principal.UserID))
	}
	c.JSON(http.StatusOK, ticketingv1.TicketListResponse{
		Items:      out,
		NextCursor: encodeCursor(nextTime, nextID),
	})
}

// GetTicket handles GET /v1/tickets/{id} (ticket holder only).
func (h *TicketingHandler) GetTicket(c *gin.Context, id ticketingv1.ResourceIDParam) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	tk, err := h.regs.GetTicket(c.Request.Context(), principal.UserID, id.String())
	if err != nil {
		h.writeError(c, "get ticket failed", err)
		return
	}
	c.JSON(http.StatusOK, mapTicketForViewer(tk, principal.UserID))
}

func mapRegistration(r domain.Registration) ticketingv1.Registration {
	rid, _ := uuid.Parse(r.ID)
	eid, _ := uuid.Parse(r.EventID)
	tid, _ := uuid.Parse(r.TicketTypeID)
	uid, _ := uuid.Parse(r.UserID)

	var ticketID *openapi_types.UUID
	if r.TicketID != nil {
		if parsed, err := uuid.Parse(*r.TicketID); err == nil {
			u := openapi_types.UUID(parsed)
			ticketID = &u
		}
	}
	var decidedBy *openapi_types.UUID
	if r.DecidedBy != nil {
		if parsed, err := uuid.Parse(*r.DecidedBy); err == nil {
			u := openapi_types.UUID(parsed)
			decidedBy = &u
		}
	}

	return ticketingv1.Registration{
		Id:             openapi_types.UUID(rid),
		EventId:        openapi_types.UUID(eid),
		TicketTypeId:   openapi_types.UUID(tid),
		TicketTypeName: r.TicketTypeName,
		EventTitle:     r.EventTitle,
		EventSlug:      r.EventSlug,
		EventStartsAt:  r.EventStartsAt.UTC(),
		UserId:         openapi_types.UUID(uid),
		HolderName:     r.HolderName,
		Status:         ticketingv1.RegistrationStatus(r.Status),
		TicketId:       ticketID,
		DecidedBy:      decidedBy,
		DecidedAt:      toUTCPtr(r.DecidedAt),
		CancelledAt:    toUTCPtr(r.CancelledAt),
		CreatedAt:      r.CreatedAt.UTC(),
		UpdatedAt:      r.UpdatedAt.UTC(),
	}
}

func mapRegistrationDetails(d domain.RegistrationDetails, viewerUserID string) ticketingv1.RegistrationDetails {
	answers := make([]ticketingv1.RegistrationAnswer, 0, len(d.Answers))
	for _, a := range d.Answers {
		qid, _ := uuid.Parse(a.QuestionID)
		answers = append(answers, ticketingv1.RegistrationAnswer{
			QuestionId: openapi_types.UUID(qid),
			Value:      a.Value,
		})
	}
	var tkPtr *ticketingv1.Ticket
	if d.Ticket != nil {
		t := mapTicketForViewer(*d.Ticket, viewerUserID)
		tkPtr = &t
	}
	return ticketingv1.RegistrationDetails{
		Registration: mapRegistration(d.Registration),
		Answers:      answers,
		Ticket:       tkPtr,
	}
}

func mapRegistrationDetailsSlice(items []domain.RegistrationDetails, viewerUserID string) []ticketingv1.RegistrationDetails {
	out := make([]ticketingv1.RegistrationDetails, 0, len(items))
	for _, item := range items {
		out = append(out, mapRegistrationDetails(item, viewerUserID))
	}
	return out
}

// mapTicketForViewer only includes qr_token when the caller owns the ticket, preventing
// organizer or check-in endpoints from harvesting another attendee's signed QR bearer token.
func mapTicketForViewer(t domain.Ticket, viewerUserID string) ticketingv1.Ticket {
	id, _ := uuid.Parse(t.ID)
	rid, _ := uuid.Parse(t.RegistrationID)
	eid, _ := uuid.Parse(t.EventID)
	tid, _ := uuid.Parse(t.TicketTypeID)
	uid, _ := uuid.Parse(t.UserID)

	qrToken := ""
	if viewerUserID != "" && t.UserID == viewerUserID {
		qrToken = t.QRToken
	}

	return ticketingv1.Ticket{
		Id:             openapi_types.UUID(id),
		RegistrationId: openapi_types.UUID(rid),
		EventId:        openapi_types.UUID(eid),
		TicketTypeId:   openapi_types.UUID(tid),
		TicketTypeName: t.TicketTypeName,
		EventTitle:     t.EventTitle,
		EventSlug:      t.EventSlug,
		EventStartsAt:  t.EventStartsAt.UTC(),
		EventEndsAt:    t.EventEndsAt.UTC(),
		EventTimezone:  t.EventTimezone,
		UserId:         openapi_types.UUID(uid),
		HolderName:     t.HolderName,
		Status:         ticketingv1.TicketStatus(t.Status),
		QrToken:        qrToken,
		CheckedInAt:    toUTCPtr(t.CheckedInAt),
		IssuedAt:       t.IssuedAt.UTC(),
		CancelledAt:    toUTCPtr(t.CancelledAt),
	}
}

func encodeCursor(t *time.Time, id *string) *string {
	if t == nil || id == nil || *id == "" {
		return nil
	}
	raw := t.UTC().Format(time.RFC3339Nano) + "|" + *id
	enc := base64.RawURLEncoding.EncodeToString([]byte(raw))
	return &enc
}

func decodeCursor(raw *string) (*time.Time, string, error) {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return nil, "", nil
	}
	decoded, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(*raw))
	if err != nil {
		return nil, "", fmt.Errorf("malformed cursor")
	}
	parts := strings.SplitN(string(decoded), "|", 2)
	if len(parts) != 2 {
		return nil, "", fmt.Errorf("malformed cursor")
	}
	ts, err := time.Parse(time.RFC3339Nano, parts[0])
	if err != nil {
		return nil, "", fmt.Errorf("malformed cursor timestamp")
	}
	if _, err := uuid.Parse(parts[1]); err != nil {
		return nil, "", fmt.Errorf("malformed cursor id")
	}
	u := ts.UTC()
	return &u, parts[1], nil
}
