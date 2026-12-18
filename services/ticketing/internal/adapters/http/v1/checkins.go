package v1

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	ticketingv1 "event-platform/gen/openapi/ticketing/v1"
	"event-platform/libs/logging"
	"event-platform/services/ticketing/internal/domain"
)

// ListCheckInKeys handles GET /v1/checkin/keys for check-in staff.
func (h *TicketingHandler) ListCheckInKeys(c *gin.Context) {
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	keys, err := h.checkins.ListKeys(c.Request.Context(), principal.UserID)
	if err != nil {
		h.writeError(c, "list checkin keys failed", err)
		return
	}

	etag := computeQRKeysETag(keys)
	c.Header("ETag", etag)
	c.Header("Vary", "Authorization")
	c.Header("Cache-Control", "private, max-age=60")
	if etagMatches(c.GetHeader("If-None-Match"), etag) {
		c.Status(http.StatusNotModified)
		return
	}

	out := make([]ticketingv1.QRSigningKey, 0, len(keys))
	for _, k := range keys {
		out = append(out, ticketingv1.QRSigningKey{
			KeyId:        k.KeyID,
			Algorithm:    k.Algorithm,
			PublicKeyB64: k.PublicKeyB64,
			Active:       k.Active,
			CreatedAt:    k.CreatedAt.UTC(),
			RetiredAt:    toUTCPtr(k.RetiredAt),
		})
	}
	c.JSON(http.StatusOK, ticketingv1.QRKeyListResponse{Keys: out})
}

// GetCheckInManifest handles GET /v1/events/{id}/checkin/manifest (checkin+).
func (h *TicketingHandler) GetCheckInManifest(c *gin.Context, id ticketingv1.ResourceIDParam) {
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	manifest, err := h.checkins.GetManifest(c.Request.Context(), principal.UserID, id.String())
	if err != nil {
		h.writeError(c, "get checkin manifest failed", err)
		return
	}

	etag := computeManifestETag(manifest)
	c.Header("ETag", etag)
	c.Header("Vary", "Authorization")
	c.Header("Cache-Control", "private, no-cache")
	if etagMatches(c.GetHeader("If-None-Match"), etag) {
		c.Status(http.StatusNotModified)
		return
	}

	eid, _ := uuid.Parse(manifest.EventID)
	outTickets := make([]ticketingv1.ManifestTicket, 0, len(manifest.Tickets))
	for _, mt := range manifest.Tickets {
		tid, _ := uuid.Parse(mt.ID)
		rid, _ := uuid.Parse(mt.RegistrationID)
		ttid, _ := uuid.Parse(mt.TicketTypeID)
		outTickets = append(outTickets, ticketingv1.ManifestTicket{
			Id:             openapi_types.UUID(tid),
			RegistrationId: openapi_types.UUID(rid),
			TicketTypeId:   openapi_types.UUID(ttid),
			TicketTypeName: mt.TicketTypeName,
			HolderName:     mt.HolderName,
			Status:         ticketingv1.TicketStatus(mt.Status),
			CheckedInAt:    toUTCPtr(mt.CheckedInAt),
			UpdatedAt:      mt.UpdatedAt.UTC(),
		})
	}

	c.JSON(http.StatusOK, ticketingv1.CheckInManifestResponse{
		EventId:     openapi_types.UUID(eid),
		EventTitle:  manifest.EventTitle,
		EventSlug:   manifest.EventSlug,
		EventStatus: string(manifest.EventStatus),
		KeyId:       manifest.KeyID,
		GeneratedAt: manifest.GeneratedAt.UTC(),
		Tickets:     outTickets,
		Signature:   manifest.Signature,
	})
}

// CheckInOnline handles POST /v1/events/{id}/checkins (checkin+, R6).
func (h *TicketingHandler) CheckInOnline(c *gin.Context, id ticketingv1.ResourceIDParam) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	var req ticketingv1.CheckInOnlineJSONRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		writeBindError(c, err)
		return
	}

	corrID := logging.CorrelationIDFromContext(c.Request.Context())
	tk, err := h.checkins.CheckInOnline(c.Request.Context(), principal.UserID, id.String(), req.QrToken, req.DeviceId, corrID)
	if err != nil {
		h.writeError(c, "online checkin failed", err)
		return
	}

	c.JSON(http.StatusOK, ticketingv1.CheckInResultResponse{
		Ticket: mapTicketForViewer(tk, principal.UserID),
	})
}

// CheckInBatch handles POST /v1/events/{id}/checkins/batch (checkin+, R7).
func (h *TicketingHandler) CheckInBatch(c *gin.Context, id ticketingv1.ResourceIDParam) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	var req ticketingv1.CheckInBatchJSONRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		writeBindError(c, err)
		return
	}

	scans := make([]domain.OfflineScanInput, 0, len(req.Scans))
	for _, s := range req.Scans {
		scans = append(scans, domain.OfflineScanInput{
			QRToken:   s.QrToken,
			ScannedAt: s.ScannedAt.UTC(),
		})
	}

	corrID := logging.CorrelationIDFromContext(c.Request.Context())
	res, err := h.checkins.CheckInBatch(c.Request.Context(), principal.UserID, id.String(), req.DeviceId, scans, corrID)
	if err != nil {
		h.writeError(c, "batch checkin failed", err)
		return
	}

	rejected := make([]ticketingv1.RejectedScan, 0, len(res.Rejected))
	for _, r := range res.Rejected {
		var tid *openapi_types.UUID
		if r.TicketID != nil {
			if parsed, pErr := uuid.Parse(*r.TicketID); pErr == nil {
				u := openapi_types.UUID(parsed)
				tid = &u
			}
		}
		rejected = append(rejected, ticketingv1.RejectedScan{
			Index:    r.Index,
			TicketId: tid,
			Reason:   r.Reason,
		})
	}

	c.JSON(http.StatusOK, ticketingv1.BatchCheckInResponse{
		Accepted:   res.Accepted,
		Duplicates: res.Duplicates,
		Rejected:   rejected,
		Conflicts:  res.Conflicts,
	})
}

// CheckInManual handles POST /v1/events/{id}/checkins/manual (checkin+, R6).
func (h *TicketingHandler) CheckInManual(c *gin.Context, id ticketingv1.ResourceIDParam) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	var req ticketingv1.CheckInManualJSONRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		writeBindError(c, err)
		return
	}

	corrID := logging.CorrelationIDFromContext(c.Request.Context())
	tk, err := h.checkins.CheckInManual(c.Request.Context(), principal.UserID, id.String(), req.TicketId.String(), req.DeviceId, corrID)
	if err != nil {
		h.writeError(c, "manual checkin failed", err)
		return
	}

	c.JSON(http.StatusOK, ticketingv1.CheckInResultResponse{
		Ticket: mapTicketForViewer(tk, principal.UserID),
	})
}

func computeQRKeysETag(keys []domain.QRSigningKey) string {
	var b strings.Builder
	for _, k := range keys {
		_, _ = fmt.Fprintf(&b, "%s:%s:%t|", k.KeyID, k.PublicKeyB64, k.Active)
	}
	sum := sha256.Sum256([]byte(b.String()))
	return `"` + hex.EncodeToString(sum[:12]) + `"`
}

func computeManifestETag(m domain.CheckInManifest) string {
	var b strings.Builder
	_, _ = fmt.Fprintf(&b, "%s|%s|%s", m.EventID, m.EventStatus, m.KeyID)
	for _, mt := range m.Tickets {
		var checkedNs int64
		if mt.CheckedInAt != nil {
			checkedNs = mt.CheckedInAt.UTC().UnixNano()
		}
		_, _ = fmt.Fprintf(&b, "|%s:%s:%d:%d", mt.ID, mt.Status, checkedNs, mt.UpdatedAt.UTC().UnixNano())
	}
	sum := sha256.Sum256([]byte(b.String()))
	return `"` + hex.EncodeToString(sum[:12]) + `"`
}
