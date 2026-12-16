package v1_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	openapiv1 "event-platform/gen/openapi/skeleton/v1"
	"event-platform/libs/httpx"
	"event-platform/libs/logging"
	httpv1 "event-platform/services/core/internal/adapters/http/v1"
	"event-platform/services/core/internal/app"
)

type stubPingPort struct {
	fn func(ctx context.Context) (app.DownstreamPing, error)
}

func (s stubPingPort) Ping(ctx context.Context) (app.DownstreamPing, error) {
	return s.fn(ctx)
}

type stubOutboxPort struct {
	fn    func(ctx context.Context, evt app.SkeletonPingEvent) error
	saved []app.SkeletonPingEvent
}

func (s *stubOutboxPort) SavePingEvent(ctx context.Context, evt app.SkeletonPingEvent) error {
	if s.fn != nil {
		return s.fn(ctx, evt)
	}
	s.saved = append(s.saved, evt)
	return nil
}

func newTestRouter(port app.PingPort, outbox app.OutboxPort) (*gin.Engine, *bytes.Buffer) {
	gin.SetMode(gin.TestMode)
	var logBuf bytes.Buffer
	logger := logging.NewWithWriter(&logBuf, "core", "info")

	r := gin.New()
	r.Use(httpx.CorrelationID())
	r.Use(httpx.Recovery(logger))
	r.Use(httpx.RequestLogger(logger))

	handler := httpv1.NewPingHandler(app.NewPingUseCase(port), app.NewEmitPingEventUseCase(outbox), logger)
	openapiv1.RegisterHandlers(r, handler)
	return r, &logBuf
}

func TestGetSkeletonPing_Success(t *testing.T) {
	ts := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	r, logBuf := newTestRouter(stubPingPort{
		fn: func(ctx context.Context) (app.DownstreamPing, error) {
			return app.DownstreamPing{
				Service:       "ticketing",
				CorrelationID: logging.CorrelationIDFromContext(ctx),
				Timestamp:     ts,
			}, nil
		},
	}, &stubOutboxPort{})

	req := httptest.NewRequest(http.MethodGet, "/v1/skeleton/ping", nil)
	req.Header.Set(httpx.CorrelationIDHeader, "trace-123")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "trace-123", rec.Header().Get(httpx.CorrelationIDHeader))

	var body openapiv1.SkeletonPingResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Equal(t, "core", body.Service)
	require.Equal(t, "ticketing", body.TicketingService)
	require.Equal(t, "trace-123", body.CorrelationId)
	require.Contains(t, logBuf.String(), `"correlation_id":"trace-123"`)
}

func TestGetSkeletonPing_DownstreamErrorReturns502(t *testing.T) {
	r, _ := newTestRouter(stubPingPort{
		fn: func(context.Context) (app.DownstreamPing, error) {
			return app.DownstreamPing{}, errors.New("connection refused")
		},
	}, &stubOutboxPort{})

	req := httptest.NewRequest(http.MethodGet, "/v1/skeleton/ping", nil)
	req.Header.Set(httpx.CorrelationIDHeader, "trace-err-1")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	require.Equal(t, http.StatusBadGateway, rec.Code)
	var problem httpx.ProblemError
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &problem))
	require.Equal(t, "downstream_error", problem.Type)
	require.Equal(t, "trace-err-1", problem.CorrelationID)
}

func TestPostSkeletonEvents_SuccessAndError(t *testing.T) {
	store := &stubOutboxPort{}
	r, _ := newTestRouter(stubPingPort{}, store)

	req := httptest.NewRequest(http.MethodPost, "/v1/skeleton/events", nil)
	req.Header.Set(httpx.CorrelationIDHeader, "outbox-trace-1")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	require.Equal(t, http.StatusAccepted, rec.Code)
	var resp openapiv1.SkeletonEventAccepted
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	require.NotEmpty(t, resp.EventId)
	require.Equal(t, "outbox-trace-1", resp.CorrelationId)
	require.Len(t, store.saved, 1)
	require.Equal(t, resp.EventId, store.saved[0].ID)

	failRouter, _ := newTestRouter(stubPingPort{}, &stubOutboxPort{
		fn: func(context.Context, app.SkeletonPingEvent) error {
			return errors.New("db offline")
		},
	})
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/v1/skeleton/events", nil)
	req.Header.Set(httpx.CorrelationIDHeader, "outbox-err-1")
	failRouter.ServeHTTP(rec, req)

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	var problem httpx.ProblemError
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &problem))
	require.Equal(t, "outbox_error", problem.Type)
	require.Equal(t, "outbox-err-1", problem.CorrelationID)
}
