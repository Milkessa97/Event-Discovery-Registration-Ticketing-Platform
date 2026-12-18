package httpx_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"event-platform/libs/httpx"
)

func TestCORS_AllowlistPreflightAndExposeHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(httpx.CorrelationID())
	r.Use(httpx.CORS([]string{"http://localhost:3000"}))
	r.GET("/v1/ping", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})

	// 1. Allowed preflight -> 204 + explicit ACAO + credentials + allow-headers
	wPre := httptest.NewRecorder()
	reqPre := httptest.NewRequest(http.MethodOptions, "/v1/ping", nil)
	reqPre.Header.Set("Origin", "http://localhost:3000")
	r.ServeHTTP(wPre, reqPre)
	require.Equal(t, http.StatusNoContent, wPre.Code)
	require.Equal(t, "http://localhost:3000", wPre.Header().Get("Access-Control-Allow-Origin"))
	require.Equal(t, "true", wPre.Header().Get("Access-Control-Allow-Credentials"))
	require.Contains(t, wPre.Header().Get("Access-Control-Allow-Headers"), "Idempotency-Key")
	require.Contains(t, wPre.Header().Get("Access-Control-Expose-Headers"), "Retry-After")

	// 2. Disallowed preflight -> 403 without Access-Control-Allow-Origin
	wBadPre := httptest.NewRecorder()
	reqBadPre := httptest.NewRequest(http.MethodOptions, "/v1/ping", nil)
	reqBadPre.Header.Set("Origin", "https://evil.example")
	r.ServeHTTP(wBadPre, reqBadPre)
	require.Equal(t, http.StatusForbidden, wBadPre.Code)
	require.Empty(t, wBadPre.Header().Get("Access-Control-Allow-Origin"))
	require.Contains(t, wBadPre.Header().Values("Vary"), "Origin")

	// 3. Normal GET from allowed origin -> 200 with ACAO and Vary: Origin
	wGet := httptest.NewRecorder()
	reqGet := httptest.NewRequest(http.MethodGet, "/v1/ping", nil)
	reqGet.Header.Set("Origin", "http://localhost:3000")
	r.ServeHTTP(wGet, reqGet)
	require.Equal(t, http.StatusOK, wGet.Code)
	require.Equal(t, "http://localhost:3000", wGet.Header().Get("Access-Control-Allow-Origin"))
}
