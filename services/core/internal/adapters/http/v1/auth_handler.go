package v1

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	corev1 "event-platform/gen/openapi/core/v1"
	"event-platform/libs/authn"
	"event-platform/libs/httpx"
	"event-platform/libs/logging"
	"event-platform/services/core/internal/app"
	"event-platform/services/core/internal/domain"
)

const refreshCookieName = "refresh_token"

// AuthHandler exposes core's P1.1 authentication, JWKS, and user profile endpoints.
type AuthHandler struct {
	uc             *app.AuthUseCase
	logger         *slog.Logger
	cookieSecure   bool
	allowedOrigins map[string]struct{}
}

// NewAuthHandler constructs an AuthHandler with cookie security and CSRF origin allowlist.
func NewAuthHandler(uc *app.AuthUseCase, logger *slog.Logger, cookieSecure bool, allowedOrigins []string) *AuthHandler {
	origins := make(map[string]struct{}, len(allowedOrigins))
	for _, origin := range allowedOrigins {
		if trimmed := strings.TrimSpace(origin); trimmed != "" {
			origins[trimmed] = struct{}{}
		}
	}
	return &AuthHandler{
		uc:             uc,
		logger:         logger,
		cookieSecure:   cookieSecure,
		allowedOrigins: origins,
	}
}

// GetJWKS publishes core's Ed25519 public verification keys (internal-only; blocked at gateway).
func (h *AuthHandler) GetJWKS(c *gin.Context) {
	keys := h.uc.JWKS()
	out := make([]corev1.JWK, 0, len(keys))
	for _, k := range keys {
		out = append(out, corev1.JWK{
			Alg: k.Alg,
			Crv: k.Crv,
			Kid: k.Kid,
			Kty: k.Kty,
			Use: k.Use,
			X:   k.X,
		})
	}
	c.JSON(http.StatusOK, corev1.JWKSResponse{Keys: out})
}

// RequestLoginCode accepts an email and triggers a 6-digit login code (uniform 202 response).
func (h *AuthHandler) RequestLoginCode(c *gin.Context) {
	setNoStore(c)
	var req corev1.RequestLoginCodeJSONRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		writeBindError(c, err)
		return
	}

	expiresIn, err := h.uc.RequestLoginCode(c.Request.Context(), string(req.Email), c.ClientIP())
	if err != nil {
		h.writeDomainError(c, "request login code failed", err)
		return
	}

	c.JSON(http.StatusAccepted, corev1.LoginCodeSentResponse{
		Status:           "sent",
		ExpiresInSeconds: expiresIn,
	})
}

// VerifyLoginCode exchanges an email + 6-digit code for a JWT and rotating HttpOnly refresh cookie.
func (h *AuthHandler) VerifyLoginCode(c *gin.Context) {
	setNoStore(c)
	var req corev1.VerifyLoginCodeJSONRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		writeBindError(c, err)
		return
	}

	corrID := logging.CorrelationIDFromContext(c.Request.Context())
	session, err := h.uc.VerifyLoginCode(c.Request.Context(), corrID, string(req.Email), req.Code, c.ClientIP())
	if err != nil {
		h.writeDomainError(c, "verify login code failed", err)
		return
	}

	h.setRefreshCookie(c, session.RefreshToken, session.RefreshExpiresAt)
	c.JSON(http.StatusOK, mapSession(session))
}

// SignInWithGoogle verifies a Google ID token and links/authenticates the account.
func (h *AuthHandler) SignInWithGoogle(c *gin.Context) {
	setNoStore(c)
	var req corev1.SignInWithGoogleJSONRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		writeBindError(c, err)
		return
	}

	corrID := logging.CorrelationIDFromContext(c.Request.Context())
	session, err := h.uc.SignInWithGoogle(c.Request.Context(), corrID, req.IdToken, c.ClientIP())
	if err != nil {
		h.writeDomainError(c, "google sign-in failed", err)
		return
	}

	h.setRefreshCookie(c, session.RefreshToken, session.RefreshExpiresAt)
	c.JSON(http.StatusOK, mapSession(session))
}

// RefreshAuthSession rotates the HttpOnly refresh cookie and returns a new access token.
func (h *AuthHandler) RefreshAuthSession(c *gin.Context) {
	setNoStore(c)
	if !h.checkCookieCSRF(c) {
		return
	}

	rawCookie, err := c.Cookie(refreshCookieName)
	if err != nil || rawCookie == "" {
		httpx.WriteProblem(c, http.StatusUnauthorized, "unauthorized", "Missing refresh token", "No refresh_token cookie provided")
		return
	}

	session, err := h.uc.RefreshSession(c.Request.Context(), rawCookie, c.ClientIP())
	if err != nil {
		h.clearRefreshCookie(c)
		h.writeDomainError(c, "refresh session failed", err)
		return
	}

	h.setRefreshCookie(c, session.RefreshToken, session.RefreshExpiresAt)
	c.JSON(http.StatusOK, mapSession(session))
}

// LogoutAuthSession revokes the active refresh token cookie and clears it in the browser.
func (h *AuthHandler) LogoutAuthSession(c *gin.Context) {
	setNoStore(c)
	if !h.checkCookieCSRF(c) {
		return
	}

	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	rawCookie, _ := c.Cookie(refreshCookieName)
	if err := h.uc.Logout(c.Request.Context(), principal.UserID, rawCookie); err != nil {
		h.writeDomainError(c, "logout failed", err)
		return
	}

	h.clearRefreshCookie(c)
	c.Status(http.StatusNoContent)
}

// GetMe returns the caller's user profile.
func (h *AuthHandler) GetMe(c *gin.Context) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	user, err := h.uc.GetMe(c.Request.Context(), principal.UserID)
	if err != nil {
		h.writeDomainError(c, "get profile failed", err)
		return
	}
	c.JSON(http.StatusOK, mapUser(user))
}

// UpdateMe updates the caller's mutable profile fields.
func (h *AuthHandler) UpdateMe(c *gin.Context) {
	setNoStore(c)
	principal, ok := mustPrincipal(c)
	if !ok {
		return
	}

	var req corev1.UpdateMeJSONRequestBody
	if err := c.ShouldBindJSON(&req); err != nil {
		writeBindError(c, err)
		return
	}

	corrID := logging.CorrelationIDFromContext(c.Request.Context())
	user, err := h.uc.UpdateMe(c.Request.Context(), corrID, principal.UserID, app.UpdateMeInput{
		Name:     req.Name,
		City:     req.City,
		Language: req.Language,
		Phone:    req.Phone,
	})
	if err != nil {
		h.writeDomainError(c, "update profile failed", err)
		return
	}
	c.JSON(http.StatusOK, mapUser(user))
}

// checkCookieCSRF protects cookie-authenticated endpoints against cross-site browser requests
// while permitting non-browser HTTP clients that omit Origin and Sec-Fetch-Site.
func (h *AuthHandler) checkCookieCSRF(c *gin.Context) bool {
	if strings.EqualFold(strings.TrimSpace(c.GetHeader("Sec-Fetch-Site")), "cross-site") {
		httpx.WriteProblem(c, http.StatusForbidden, "csrf_rejected", "Forbidden cross-site request", "Cross-site cookie requests are not allowed")
		return false
	}

	origin := strings.TrimSpace(c.GetHeader("Origin"))
	if origin != "" {
		if _, allowed := h.allowedOrigins[origin]; !allowed {
			httpx.WriteProblem(c, http.StatusForbidden, "csrf_rejected", "Forbidden origin", "Request Origin is not allowed")
			return false
		}
	}
	return true
}

func setNoStore(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("Pragma", "no-cache")
}

func writeBindError(c *gin.Context, err error) {
	var maxBytesErr *http.MaxBytesError
	if errors.As(err, &maxBytesErr) {
		httpx.WriteProblem(c, http.StatusRequestEntityTooLarge, "payload_too_large", "Request body too large", "Request payload exceeds maximum allowed size")
		return
	}
	httpx.WriteProblem(c, http.StatusBadRequest, "bad_request", "Malformed JSON body", "Request body could not be parsed")
}

func (h *AuthHandler) setRefreshCookie(c *gin.Context, token string, expiresAt time.Time) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     refreshCookieName,
		Value:    token,
		Path:     "/v1/auth",
		Expires:  expiresAt.UTC(),
		HttpOnly: true,
		Secure:   h.cookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (h *AuthHandler) clearRefreshCookie(c *gin.Context) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     refreshCookieName,
		Value:    "",
		Path:     "/v1/auth",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   h.cookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

func mustPrincipal(c *gin.Context) (authn.Principal, bool) {
	p, ok := authn.PrincipalFromGin(c)
	if !ok || p.UserID == "" {
		httpx.WriteProblem(c, http.StatusUnauthorized, "unauthorized", "Authentication required", "Missing or invalid Bearer token")
		return authn.Principal{}, false
	}
	return p, true
}

func optionalPrincipal(c *gin.Context) (authn.Principal, bool) {
	p, ok := authn.PrincipalFromGin(c)
	if !ok || p.UserID == "" {
		return authn.Principal{}, false
	}
	return p, true
}

func (h *AuthHandler) writeDomainError(c *gin.Context, logMsg string, err error) {
	var rlErr *domain.RateLimitError
	switch {
	case errors.As(err, &rlErr):
		seconds := max(1, int(rlErr.RetryAfter.Seconds()))
		c.Header("Retry-After", strconv.Itoa(seconds))
		httpx.WriteProblem(c, http.StatusTooManyRequests, "rate_limited", "Too many requests", "Please wait before trying again")
	case errors.Is(err, domain.ErrValidation):
		httpx.WriteProblem(c, http.StatusUnprocessableEntity, "validation_error", "Invalid input", err.Error())
	case errors.Is(err, domain.ErrInvalidCredentials):
		httpx.WriteProblem(c, http.StatusUnauthorized, "invalid_credentials", "Invalid credentials", "The provided credentials are invalid or expired")
	case errors.Is(err, domain.ErrNotFound):
		httpx.WriteProblem(c, http.StatusNotFound, "not_found", "Resource not found", "The requested resource does not exist")
	default:
		// Never include request email, codes, or tokens when logging unexpected errors.
		h.logger.ErrorContext(c.Request.Context(), logMsg, slog.Any("error", err))
		httpx.WriteProblem(c, http.StatusInternalServerError, "internal_error", "Internal server error", "An unexpected error occurred")
	}
}

func mapSession(s domain.AuthSession) corev1.AuthSessionResponse {
	return corev1.AuthSessionResponse{
		AccessToken:      s.AccessToken,
		TokenType:        "Bearer",
		ExpiresInSeconds: s.ExpiresInSeconds,
		User:             mapUser(s.User),
	}
}

func mapUser(u domain.User) corev1.UserProfile {
	uid, _ := uuid.Parse(u.ID)
	return corev1.UserProfile{
		Id:        openapi_types.UUID(uid),
		Email:     openapi_types.Email(u.Email),
		Name:      u.Name,
		City:      u.City,
		Language:  u.Language,
		Phone:     u.Phone,
		IsAdmin:   u.IsAdmin,
		CreatedAt: u.CreatedAt.UTC(),
		UpdatedAt: u.UpdatedAt.UTC(),
	}
}
