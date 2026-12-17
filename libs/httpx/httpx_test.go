package httpx_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestMaxBodyBytes_RejectsOversizedBody(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(httpx.MaxBodyBytes(16))
	r.POST("/limit", func(c *gin.Context) {
		_, err := io.ReadAll(c.Request.Body)
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			c.Status(http.StatusRequestEntityTooLarge)
			return
		}
		c.Status(http.StatusOK)
	})

	wOK := httptest.NewRecorder()
	r.ServeHTTP(wOK, httptest.NewRequest(http.MethodPost, "/limit", strings.NewReader("short")))
	require.Equal(t, http.StatusOK, wOK.Code)

	wTooBig := httptest.NewRecorder()
	r.ServeHTTP(wTooBig, httptest.NewRequest(http.MethodPost, "/limit", strings.NewReader(strings.Repeat("x", 64))))
	require.Equal(t, http.StatusRequestEntityTooLarge, wTooBig.Code)
}

func TestRequestLoggerAndRecovery_RedactInvitationTokens(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))

	r := gin.New()
	r.Use(httpx.CorrelationID())
	r.Use(httpx.RequestLogger(logger))
	r.Use(httpx.Recovery(logger))
	r.GET("/v1/invitations/:token", func(c *gin.Context) {
		c.Status(http.StatusOK)
	})
	r.POST("/v1/invitations/:token/accept", func(c *gin.Context) {
		panic("boom")
	})

	secretA := "super-secret-invite-token-alpha"
	secretB := "super-secret-invite-token-beta"
	secret404 := "super-secret-invite-token-404"

	w1 := httptest.NewRecorder()
	r.ServeHTTP(w1, httptest.NewRequest(http.MethodGet, "/v1/invitations/"+secretA, nil))
	require.Equal(t, http.StatusOK, w1.Code)

	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, httptest.NewRequest(http.MethodPost, "/v1/invitations/"+secretB+"/accept", nil))
	require.Equal(t, http.StatusInternalServerError, w2.Code)

	w3 := httptest.NewRecorder()
	r.ServeHTTP(w3, httptest.NewRequest(http.MethodGet, "/v1/invitations/"+secret404, nil))
	require.Equal(t, http.StatusOK, w3.Code)

	w4 := httptest.NewRecorder()
	r.ServeHTTP(w4, httptest.NewRequest(http.MethodGet, "/v1/invitations/"+secret404+"/unknown-subpath", nil))
	require.Equal(t, http.StatusNotFound, w4.Code)

	logs := logBuf.String()
	require.NotContains(t, logs, secretA)
	require.NotContains(t, logs, secretB)
	require.NotContains(t, logs, secret404)
	require.Contains(t, logs, "/v1/invitations/:token")
	require.Contains(t, logs, "/v1/invitations/:redacted")
}

func TestParamErrorHandler_WritesProblemErrorAndNoStore(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(httpx.CorrelationID())
	handler := httpx.ParamErrorHandler()
	r.GET("/items/:id", func(c *gin.Context) {
		handler(c, errors.New("invalid UUID parameter"), http.StatusBadRequest)
	})

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/items/not-a-uuid", nil)
	req.Header.Set(httpx.CorrelationIDHeader, "param-corr-1")
	r.ServeHTTP(w, req)

	require.Equal(t, http.StatusBadRequest, w.Code)
	require.Contains(t, w.Header().Get("Cache-Control"), "no-store")
	var prob httpx.ProblemError
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &prob))
	require.Equal(t, "validation_error", prob.Type)
	require.Equal(t, http.StatusBadRequest, prob.Status)
	require.Equal(t, "param-corr-1", prob.CorrelationID)
}
