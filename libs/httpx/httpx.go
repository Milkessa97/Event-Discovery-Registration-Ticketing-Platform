// Package httpx provides shared HTTP middleware and health/error responses for Gin services.
// It holds only technical HTTP plumbing (correlation ID, logging, recovery, healthz/readyz), never business logic.
package httpx

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"event-platform/libs/logging"
)

// CorrelationIDHeader is the HTTP header accepted and echoed on every request.
const CorrelationIDHeader = "X-Correlation-Id"

// ProblemError matches the single platform error envelope defined in PRD-engineering.md section 4.6.
type ProblemError struct {
	Type          string `json:"type"`
	Title         string `json:"title"`
	Status        int    `json:"status"`
	Detail        string `json:"detail"`
	CorrelationID string `json:"correlation_id"`
}

// WriteProblem writes a consistent JSON error response including the request's correlation_id.
func WriteProblem(c *gin.Context, status int, errType, title, detail string) {
	corrID := logging.CorrelationIDFromContext(c.Request.Context())
	c.AbortWithStatusJSON(status, ProblemError{
		Type:          errType,
		Title:         title,
		Status:        status,
		Detail:        detail,
		CorrelationID: corrID,
	})
}

// CorrelationID reads X-Correlation-Id from the incoming request (or generates one if missing),
// stores it in the request context, and echoes it on the response header.
func CorrelationID() gin.HandlerFunc {
	return func(c *gin.Context) {
		corrID := strings.TrimSpace(c.GetHeader(CorrelationIDHeader))
		if corrID == "" {
			corrID = newCorrelationID()
		}

		ctx := logging.WithCorrelationID(c.Request.Context(), corrID)
		c.Request = c.Request.WithContext(ctx)
		c.Writer.Header().Set(CorrelationIDHeader, corrID)
		c.Next()
	}
}

// RequestLogger emits one structured JSON access log per HTTP request with service and correlation_id.
// Matched routes log Gin's route template (e.g. /v1/invitations/:token) so secret capability tokens
// embedded in URLs never appear in logs.
func RequestLogger(logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()

		logger.InfoContext(
			c.Request.Context(),
			"http request",
			slog.String("method", c.Request.Method),
			slog.String("path", safeRoutePath(c)),
			slog.Int("status", c.Writer.Status()),
			slog.Int64("duration_ms", time.Since(start).Milliseconds()),
		)
	}
}

// Recovery catches unexpected panics, logs the panic internally with correlation_id,
// and returns a clean 500 ProblemError without leaking internal details to clients.
func Recovery(logger *slog.Logger) gin.HandlerFunc {
	return gin.CustomRecovery(func(c *gin.Context, recovered any) {
		logger.ErrorContext(
			c.Request.Context(),
			"http panic recovered",
			slog.Any("panic", recovered),
			slog.String("path", safeRoutePath(c)),
		)
		WriteProblem(c, http.StatusInternalServerError, "internal_error", "Internal server error", "An unexpected error occurred")
	})
}

// ParamErrorHandler converts OpenAPI path/query parameter binding failures into standard
// ProblemError responses with Cache-Control: no-store instead of leaking raw parser details.
func ParamErrorHandler() func(*gin.Context, error, int) {
	return func(c *gin.Context, _ error, statusCode int) {
		c.Header("Cache-Control", "no-store")
		c.Header("Pragma", "no-cache")
		WriteProblem(c, statusCode, "validation_error", "Invalid request parameter", "One or more request parameters are invalid")
	}
}

func safeRoutePath(c *gin.Context) string {
	if p := c.FullPath(); p != "" {
		return p
	}
	raw := ""
	if c.Request != nil && c.Request.URL != nil {
		raw = c.Request.URL.Path
	}
	if strings.HasPrefix(raw, "/v1/invitations/") {
		return "/v1/invitations/:redacted"
	}
	return raw
}

// Healthz returns 200 OK as long as the HTTP server process is alive.
func Healthz() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	}
}

// Readyz runs check with a short deadline and returns 503 if any required dependency is down.
func Readyz(check func(ctx context.Context) error) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()

		if err := check(ctx); err != nil {
			WriteProblem(c, http.StatusServiceUnavailable, "service_unavailable", "Service not ready", err.Error())
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ready"})
	}
}

// MaxBodyBytes wraps request bodies with http.MaxBytesReader so oversized payloads fail early
// rather than exhausting server memory during JSON decoding.
func MaxBodyBytes(maxBytes int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request != nil && c.Request.Body != nil && maxBytes > 0 {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes)
		}
		c.Next()
	}
}

// newCorrelationID generates a time-ordered UUIDv7 per ADR-0010.
func newCorrelationID() string {
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.NewString()
	}
	return id.String()
}
