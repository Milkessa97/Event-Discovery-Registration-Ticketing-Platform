// Package authn provides Ed25519 JWT validation via core's internal JWKS endpoint
// and Gin authentication middlewares shared across Go services (ADR-0014).
package authn

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"

	"event-platform/libs/httpx"
)

const (
	// DefaultIssuer is the expected JWT "iss" claim produced by core.
	DefaultIssuer = "event-platform-core"
	// DefaultAudience is the expected JWT "aud" claim shared across platform services.
	DefaultAudience = "event-platform"
)

// ErrUnauthorized indicates a missing, malformed, expired, or invalid token.
var ErrUnauthorized = errors.New("unauthorized")

// Principal identifies the authenticated user extracted from a validated JWT.
type Principal struct {
	UserID  string
	Name    string
	IsAdmin bool
	TokenID string
}

// Claims defines the JWT claims payload issued by core.
type Claims struct {
	Name    string `json:"name,omitempty"`
	IsAdmin bool   `json:"is_admin,omitempty"`
	jwt.RegisteredClaims
}

// JWK represents an Ed25519 public key in RFC 7517 / RFC 8037 OKP format.
type JWK struct {
	Kty string `json:"kty"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Kid string `json:"kid"`
	Use string `json:"use"`
	Alg string `json:"alg"`
}

// JWKS represents a JSON Web Key Set returned by /.well-known/jwks.json.
type JWKS struct {
	Keys []JWK `json:"keys"`
}

// EncodeEd25519JWK serializes an Ed25519 public key into a standard OKP JWK entry.
func EncodeEd25519JWK(kid string, pub ed25519.PublicKey) (JWK, error) {
	if kid == "" {
		return JWK{}, errors.New("kid is required")
	}
	if len(pub) != ed25519.PublicKeySize {
		return JWK{}, fmt.Errorf("invalid Ed25519 public key length %d", len(pub))
	}
	return JWK{
		Kty: "OKP",
		Crv: "Ed25519",
		X:   base64.RawURLEncoding.EncodeToString(pub),
		Kid: kid,
		Use: "sig",
		Alg: jwt.SigningMethodEdDSA.Alg(),
	}, nil
}

// DecodePublicKey parses an OKP Ed25519 JWK into an ed25519.PublicKey.
func (k JWK) DecodePublicKey() (ed25519.PublicKey, error) {
	if k.Kty != "OKP" || k.Crv != "Ed25519" {
		return nil, fmt.Errorf("unsupported JWK type %s/%s", k.Kty, k.Crv)
	}
	raw, err := base64.RawURLEncoding.DecodeString(k.X)
	if err != nil {
		return nil, fmt.Errorf("decode JWK x parameter: %w", err)
	}
	if len(raw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("invalid Ed25519 key length %d", len(raw))
	}
	return ed25519.PublicKey(raw), nil
}

type contextKey struct{}

// WithPrincipal stores p on ctx so downstream handlers and log wrappers can inspect caller identity.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, contextKey{}, p)
}

// FromContext extracts the authenticated Principal from ctx, if present.
func FromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(contextKey{}).(Principal)
	return p, ok
}

// PrincipalFromGin returns the Principal attached to the Gin request context.
func PrincipalFromGin(c *gin.Context) (Principal, bool) {
	if c == nil || c.Request == nil {
		return Principal{}, false
	}
	return FromContext(c.Request.Context())
}

// Verifier validates raw bearer tokens into an authenticated Principal.
type Verifier interface {
	Verify(ctx context.Context, rawToken string) (Principal, error)
}

// JWKSVerifier validates EdDSA JWTs using public keys fetched from core's /.well-known/jwks.json.
type JWKSVerifier struct {
	jwksURL    string
	issuer     string
	audience   string
	httpClient *http.Client
	cacheTTL   time.Duration
	minRefresh time.Duration

	mu          sync.RWMutex
	refreshMu   sync.Mutex // serializes JWKS HTTP fetches so concurrent requests do not stampede core
	keys        map[string]ed25519.PublicKey
	fetchedAt   time.Time
	lastRefresh time.Time
}

// Option customizes JWKSVerifier behavior.
type Option func(*JWKSVerifier)

// WithHTTPClient injects a custom HTTP client (useful for tests or tuned timeouts).
func WithHTTPClient(client *http.Client) Option {
	return func(v *JWKSVerifier) {
		if client != nil {
			v.httpClient = client
		}
	}
}

// WithCacheTTL sets how long fetched JWKS keys stay fresh before periodic background/lazy refresh.
func WithCacheTTL(ttl time.Duration) Option {
	return func(v *JWKSVerifier) {
		if ttl > 0 {
			v.cacheTTL = ttl
		}
	}
}

// WithMinRefreshInterval sets the minimum cooldown between forced refreshes on unknown kid values
// so forged token kids cannot hammer core's JWKS endpoint.
func WithMinRefreshInterval(d time.Duration) Option {
	return func(v *JWKSVerifier) {
		if d >= 0 {
			v.minRefresh = d
		}
	}
}

// NewJWKSVerifier creates a JWKS-backed Ed25519 JWT verifier.
func NewJWKSVerifier(jwksURL, issuer, audience string, opts ...Option) *JWKSVerifier {
	if issuer == "" {
		issuer = DefaultIssuer
	}
	if audience == "" {
		audience = DefaultAudience
	}
	v := &JWKSVerifier{
		jwksURL:  jwksURL,
		issuer:   issuer,
		audience: audience,
		httpClient: &http.Client{
			Timeout: 3 * time.Second,
			// Internal JWKS endpoints must never redirect to external hosts.
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		cacheTTL:   5 * time.Minute,
		minRefresh: 5 * time.Second,
		keys:       make(map[string]ed25519.PublicKey),
	}
	for _, opt := range opts {
		opt(v)
	}
	return v
}

// Verify parses rawToken, checks EdDSA signature and standard claims, and returns the Principal.
func (v *JWKSVerifier) Verify(ctx context.Context, rawToken string) (Principal, error) {
	if strings.TrimSpace(rawToken) == "" {
		return Principal{}, ErrUnauthorized
	}

	var claims Claims
	token, err := jwt.ParseWithClaims(
		rawToken,
		&claims,
		func(tok *jwt.Token) (any, error) {
			kid, _ := tok.Header["kid"].(string)
			if kid == "" {
				return nil, fmt.Errorf("%w: missing kid header", ErrUnauthorized)
			}
			return v.lookupKey(ctx, kid)
		},
		// Restrict strictly to EdDSA to prevent algorithm confusion or alg=none attacks.
		jwt.WithValidMethods([]string{jwt.SigningMethodEdDSA.Alg()}),
		jwt.WithIssuer(v.issuer),
		jwt.WithAudience(v.audience),
		jwt.WithExpirationRequired(),
		jwt.WithLeeway(15*time.Second),
	)
	if err != nil || !token.Valid || claims.Subject == "" {
		if err != nil {
			return Principal{}, fmt.Errorf("%w: %w", ErrUnauthorized, err)
		}
		return Principal{}, ErrUnauthorized
	}

	return Principal{
		UserID:  claims.Subject,
		Name:    claims.Name,
		IsAdmin: claims.IsAdmin,
		TokenID: claims.ID,
	}, nil
}

func (v *JWKSVerifier) lookupKey(ctx context.Context, kid string) (ed25519.PublicKey, error) {
	now := time.Now()
	v.mu.RLock()
	pub, ok := v.keys[kid]
	fresh := !v.fetchedAt.IsZero() && now.Sub(v.fetchedAt) < v.cacheTTL
	canRetryUnknown := now.Sub(v.lastRefresh) >= v.minRefresh
	v.mu.RUnlock()

	if ok && fresh {
		return pub, nil
	}

	// Serialize HTTP refreshes and re-check the cache under the lock to prevent stampedes.
	if !fresh || (!ok && canRetryUnknown) {
		v.refreshMu.Lock()
		v.mu.RLock()
		_, ok = v.keys[kid]
		fresh = !v.fetchedAt.IsZero() && time.Since(v.fetchedAt) < v.cacheTTL
		canRetryUnknown = time.Since(v.lastRefresh) >= v.minRefresh
		v.mu.RUnlock()

		var refreshErr error
		if !fresh || (!ok && canRetryUnknown) {
			refreshErr = v.refresh(ctx)
		}
		v.refreshMu.Unlock()

		if refreshErr != nil {
			// Fall back to a cached key if still present during transient core restart.
			v.mu.RLock()
			cached, hasCached := v.keys[kid]
			v.mu.RUnlock()
			if hasCached {
				return cached, nil
			}
			return nil, refreshErr
		}
	}

	v.mu.RLock()
	pub, ok = v.keys[kid]
	v.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("%w: unknown kid %q", ErrUnauthorized, kid)
	}
	return pub, nil
}

func (v *JWKSVerifier) refresh(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.jwksURL, nil)
	if err != nil {
		return fmt.Errorf("build jwks request: %w", err)
	}
	resp, err := v.httpClient.Do(req)
	if err != nil {
		v.mu.Lock()
		v.lastRefresh = time.Now()
		v.mu.Unlock()
		return fmt.Errorf("fetch jwks: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		v.mu.Lock()
		v.lastRefresh = time.Now()
		v.mu.Unlock()
		return fmt.Errorf("fetch jwks unexpected status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("read jwks body: %w", err)
	}

	var set JWKS
	if err := json.Unmarshal(body, &set); err != nil {
		return fmt.Errorf("decode jwks JSON: %w", err)
	}

	next := make(map[string]ed25519.PublicKey, len(set.Keys))
	for _, k := range set.Keys {
		if k.Kid == "" {
			continue
		}
		if k.Use != "" && k.Use != "sig" {
			continue
		}
		pub, decErr := k.DecodePublicKey()
		if decErr != nil {
			continue
		}
		next[k.Kid] = pub
	}

	now := time.Now()
	v.mu.Lock()
	v.keys = next
	v.fetchedAt = now
	v.lastRefresh = now
	v.mu.Unlock()
	return nil
}

// StaticVerifier validates tokens against a fixed in-memory key map (helpful in unit tests).
type StaticVerifier struct {
	issuer   string
	audience string
	keys     map[string]ed25519.PublicKey
}

// NewStaticVerifier constructs a StaticVerifier for unit tests or static verification setups.
func NewStaticVerifier(issuer, audience string, keys map[string]ed25519.PublicKey) *StaticVerifier {
	if issuer == "" {
		issuer = DefaultIssuer
	}
	if audience == "" {
		audience = DefaultAudience
	}
	copied := make(map[string]ed25519.PublicKey, len(keys))
	for k, v := range keys {
		copied[k] = v
	}
	return &StaticVerifier{issuer: issuer, audience: audience, keys: copied}
}

// Verify checks rawToken against StaticVerifier's fixed key map.
func (s *StaticVerifier) Verify(_ context.Context, rawToken string) (Principal, error) {
	if strings.TrimSpace(rawToken) == "" {
		return Principal{}, ErrUnauthorized
	}

	var claims Claims
	token, err := jwt.ParseWithClaims(
		rawToken,
		&claims,
		func(tok *jwt.Token) (any, error) {
			kid, _ := tok.Header["kid"].(string)
			pub, ok := s.keys[kid]
			if !ok {
				return nil, fmt.Errorf("%w: unknown kid %q", ErrUnauthorized, kid)
			}
			return pub, nil
		},
		jwt.WithValidMethods([]string{jwt.SigningMethodEdDSA.Alg()}),
		jwt.WithIssuer(s.issuer),
		jwt.WithAudience(s.audience),
		jwt.WithExpirationRequired(),
		jwt.WithLeeway(15*time.Second),
	)
	if err != nil || !token.Valid || claims.Subject == "" {
		return Principal{}, ErrUnauthorized
	}

	return Principal{
		UserID:  claims.Subject,
		Name:    claims.Name,
		IsAdmin: claims.IsAdmin,
		TokenID: claims.ID,
	}, nil
}

// RequireAuth aborts with 401 ProblemError if a valid Bearer JWT is not provided.
func RequireAuth(v Verifier) gin.HandlerFunc {
	return authMiddleware(v, true)
}

// OptionalAuth validates Authorization if supplied, allowing anonymous access when omitted.
// Malformed or invalid Authorization headers still fail closed with 401.
func OptionalAuth(v Verifier) gin.HandlerFunc {
	return authMiddleware(v, false)
}

func authMiddleware(v Verifier, required bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := strings.TrimSpace(c.GetHeader("Authorization"))
		if authHeader == "" {
			if required {
				httpx.WriteProblem(c, http.StatusUnauthorized, "unauthorized", "Authentication required", "Missing Authorization Bearer token")
				c.Abort()
				return
			}
			c.Next()
			return
		}

		token, ok := strings.CutPrefix(authHeader, "Bearer ")
		if !ok || strings.TrimSpace(token) == "" {
			httpx.WriteProblem(c, http.StatusUnauthorized, "unauthorized", "Invalid Authorization header", "Expected Authorization: Bearer <token>")
			c.Abort()
			return
		}

		principal, err := v.Verify(c.Request.Context(), strings.TrimSpace(token))
		if err != nil {
			httpx.WriteProblem(c, http.StatusUnauthorized, "unauthorized", "Invalid or expired token", "Bearer token could not be verified")
			c.Abort()
			return
		}

		c.Request = c.Request.WithContext(WithPrincipal(c.Request.Context(), principal))
		c.Next()
	}
}
