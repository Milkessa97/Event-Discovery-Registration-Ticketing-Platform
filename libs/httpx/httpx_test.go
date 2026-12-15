package httpx_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"event-platform/libs/httpx"
	"event-platform/libs/logging"
)

func newTestRouter(readyErr error) (*gin.Engine, *bytes.Buffer) {
	gin.SetMode(gin.TestMode)
	var logBuf bytes.Buffer
	logger := logging.NewWithWriter(&logBuf, "test-svc", "info")

	r := gin.New()
	r.Use(httpx.CorrelationID())
	r.Use(httpx.Recovery(logger))
	r.Use(httpx.RequestLogger(logger))

	r.GET("/healthz", httpx.Healthz())
	r.GET("/readyz", httpx.Readyz(func(context.Context) error { return readyErr }))
	r.GET("/panic", func(c *gin.Context) { panic("boom") })
	r.GET("/echo", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"correlation_id": logging.CorrelationIDFromContext(c.Request.Context())})
	})

	return r, &logBuf
}

func TestCorrelationID_GeneratedAndPropagated(t *testing.T) {
	r, logBuf := newTestRouter(nil)

	req := httptest.NewRequest(http.MethodGet, "/echo", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	corrID := rec.Header().Get(httpx.CorrelationIDHeader)
	require.NotEmpty(t, corrID)

	var body map[string]string
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Equal(t, corrID, body["correlation_id"])

	var logEntry map[string]any
	require.NoError(t, json.Unmarshal(logBuf.Bytes(), &logEntry))
	require.Equal(t, corrID, logEntry["correlation_id"])
	require.Equal(t, "test-svc", logEntry["service"])
}

func TestCorrelationID_PreservesIncomingHeader(t *testing.T) {
	r, _ := newTestRouter(nil)

	req := httptest.NewRequest(http.MethodGet, "/echo", nil)
	req.Header.Set(httpx.CorrelationIDHeader, "incoming-corr-99")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "incoming-corr-99", rec.Header().Get(httpx.CorrelationIDHeader))
}

func TestHealthAndReadyz(t *testing.T) {
	okRouter, _ := newTestRouter(nil)

	rec := httptest.NewRecorder()
	okRouter.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	require.Equal(t, http.StatusOK, rec.Code)

	rec = httptest.NewRecorder()
	okRouter.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	require.Equal(t, http.StatusOK, rec.Code)

	failRouter, _ := newTestRouter(errors.New("db down"))
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
	req.Header.Set(httpx.CorrelationIDHeader, "ready-err-1")
	failRouter.ServeHTTP(rec, req)
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)

	var problem httpx.ProblemError
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &problem))
	require.Equal(t, "service_unavailable", problem.Type)
	require.Equal(t, http.StatusServiceUnavailable, problem.Status)
	require.Equal(t, "ready-err-1", problem.CorrelationID)
}

func TestRecovery_ReturnsProblemError(t *testing.T) {
	r, _ := newTestRouter(nil)

	req := httptest.NewRequest(http.MethodGet, "/panic", nil)
	req.Header.Set(httpx.CorrelationIDHeader, "panic-1")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	var problem httpx.ProblemError
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &problem))
	require.Equal(t, "internal_error", problem.Type)
	require.Equal(t, "panic-1", problem.CorrelationID)
}
