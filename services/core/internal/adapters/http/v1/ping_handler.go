// Package v1 implements core's HTTP v1 handlers satisfying generated OpenAPI contracts.
package v1

import (
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	openapiv1 "event-platform/gen/openapi/skeleton/v1"
	"event-platform/libs/httpx"
	"event-platform/libs/logging"
	"event-platform/services/core/internal/app"
)

// Compile-time check ensuring PingHandler implements the OpenAPI-generated ServerInterface.
var _ openapiv1.ServerInterface = (*PingHandler)(nil)

// PingHandler handles temporary P0 skeleton endpoints (/v1/skeleton/ping and /v1/skeleton/events).
type PingHandler struct {
	uc     *app.PingUseCase
	emitUC *app.EmitPingEventUseCase
	logger *slog.Logger
}

// NewPingHandler constructs a PingHandler.
func NewPingHandler(uc *app.PingUseCase, emitUC *app.EmitPingEventUseCase, logger *slog.Logger) *PingHandler {
	return &PingHandler{uc: uc, emitUC: emitUC, logger: logger}
}

// GetSkeletonPing calls ticketing over gRPC and returns both service names plus correlation_id.
func (h *PingHandler) GetSkeletonPing(c *gin.Context) {
	ctx := c.Request.Context()
	h.logger.InfoContext(ctx, "calling ticketing ping over gRPC")

	res, err := h.uc.Ping(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "ticketing ping failed", slog.Any("error", err))
		httpx.WriteProblem(c, http.StatusBadGateway, "downstream_error", "Ticketing service unavailable", err.Error())
		return
	}

	corrID := res.CorrelationID
	if corrID == "" {
		corrID = logging.CorrelationIDFromContext(ctx)
	}

	c.JSON(http.StatusOK, openapiv1.SkeletonPingResponse{
		Service:          res.Service,
		TicketingService: res.TicketingService,
		CorrelationId:    corrID,
		Timestamp:        res.Timestamp,
	})
}

// PostSkeletonEvents records a skeleton.ping event in core's outbox_events table so the worker relays it.
func (h *PingHandler) PostSkeletonEvents(c *gin.Context) {
	ctx := c.Request.Context()
	corrID := logging.CorrelationIDFromContext(ctx)

	eventID, err := h.emitUC.Emit(ctx, corrID)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to record skeleton.ping outbox event", slog.Any("error", err))
		httpx.WriteProblem(c, http.StatusInternalServerError, "outbox_error", "Failed to record event", err.Error())
		return
	}

	h.logger.InfoContext(ctx, "recorded skeleton.ping in outbox", slog.String("event_id", eventID))
	c.JSON(http.StatusAccepted, openapiv1.SkeletonEventAccepted{
		EventId:       eventID,
		CorrelationId: corrID,
	})
}
