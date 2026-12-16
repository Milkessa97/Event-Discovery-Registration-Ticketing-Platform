package auth

import (
	"context"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"event-platform/services/core/internal/app"
)

const googleJWKSURL = "https://www.googleapis.com/oauth2/v3/certs"

// GoogleOIDCVerifier validates Google ID tokens locally using Google's cached OIDC JWKS keys.
type GoogleOIDCVerifier struct {
	clientID   string
	jwksURL    string
	httpClient *http.Client
	cacheTTL   time.Duration
	minRefresh time.Duration

	mu          sync.RWMutex
	refreshMu   sync.Mutex // serializes JWKS HTTP fetches and prevents forged-kid DoS amplification
	keys        map[string]*rsa.PublicKey
	fetchedAt   time.Time
	lastRefresh time.Time
}

// NewGoogleOIDCVerifier creates a verifier locked to clientID (GOOGLE_CLIENT_ID).
func NewGoogleOIDCVerifier(clientID string) *GoogleOIDCVerifier {
	return NewGoogleOIDCVerifierWithOptions(clientID, googleJWKSURL, nil, 10*time.Second)
}

// NewGoogleOIDCVerifierWithOptions constructs a configurable verifier (used by tests with httptest).
func NewGoogleOIDCVerifierWithOptions(clientID, jwksURL string, client *http.Client, minRefresh time.Duration) *GoogleOIDCVerifier {
	if jwksURL == "" {
		jwksURL = googleJWKSURL
	}
	if client == nil {
		client = &http.Client{
			Timeout: 5 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}
	if minRefresh < 0 {
		minRefresh = 0
	}
	return &GoogleOIDCVerifier{
		clientID:   strings.TrimSpace(clientID),
		jwksURL:    jwksURL,
		httpClient: client,
		cacheTTL:   30 * time.Minute,
		minRefresh: minRefresh,
		keys:       make(map[string]*rsa.PublicKey),
	}
}

type googleClaims struct {
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	Name          string `json:"name"`
	jwt.RegisteredClaims
}

type googleJWKS struct {
	Keys []struct {
		Kty string `json:"kty"`
		Kid string `json:"kid"`
		N   string `json:"n"`
		E   string `json:"e"`
		Alg string `json:"alg"`
	} `json:"keys"`
}

// VerifyIDToken validates idToken's RS256 signature, issuer, audience, subject, and email verification flag.
func (v *GoogleOIDCVerifier) VerifyIDToken(ctx context.Context, idToken string) (app.GoogleIdentity, error) {
	if v.clientID == "" {
		return app.GoogleIdentity{}, errors.New("GOOGLE_CLIENT_ID is not configured")
	}

	var claims googleClaims
	tok, err := jwt.ParseWithClaims(
		idToken,
		&claims,
		func(t *jwt.Token) (any, error) {
			kid, _ := t.Header["kid"].(string)
			if kid == "" {
				return nil, errors.New("google token missing kid")
			}
			return v.lookupKey(ctx, kid)
		},
		jwt.WithValidMethods([]string{jwt.SigningMethodRS256.Alg()}),
		jwt.WithAudience(v.clientID),
		jwt.WithExpirationRequired(),
		jwt.WithLeeway(15*time.Second),
	)
	if err != nil || !tok.Valid || strings.TrimSpace(claims.Subject) == "" {
		if err != nil {
			return app.GoogleIdentity{}, fmt.Errorf("verify google id token: %w", err)
		}
		return app.GoogleIdentity{}, errors.New("google id token missing subject")
	}
	if claims.Issuer != "https://accounts.google.com" && claims.Issuer != "accounts.google.com" {
		return app.GoogleIdentity{}, fmt.Errorf("unexpected google issuer %q", claims.Issuer)
	}
	if !claims.EmailVerified {
		return app.GoogleIdentity{}, errors.New("google account email is not verified")
	}

	return app.GoogleIdentity{
		Subject:       claims.Subject,
		Email:         claims.Email,
		EmailVerified: claims.EmailVerified,
		Name:          claims.Name,
	}, nil
}

func (v *GoogleOIDCVerifier) lookupKey(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	now := time.Now()
	v.mu.RLock()
	pub, ok := v.keys[kid]
	fresh := !v.fetchedAt.IsZero() && now.Sub(v.fetchedAt) < v.cacheTTL
	canRetryUnknown := now.Sub(v.lastRefresh) >= v.minRefresh
	v.mu.RUnlock()

	if ok && fresh {
		return pub, nil
	}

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
		return nil, fmt.Errorf("google jwk %q not found", kid)
	}
	return pub, nil
}

func (v *GoogleOIDCVerifier) refresh(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.jwksURL, nil)
	if err != nil {
		return err
	}
	resp, err := v.httpClient.Do(req)
	if err != nil {
		v.mu.Lock()
		v.lastRefresh = time.Now()
		v.mu.Unlock()
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		v.mu.Lock()
		v.lastRefresh = time.Now()
		v.mu.Unlock()
		return fmt.Errorf("google certs status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	var set googleJWKS
	if err := json.Unmarshal(body, &set); err != nil {
		return err
	}

	next := make(map[string]*rsa.PublicKey, len(set.Keys))
	for _, k := range set.Keys {
		if k.Kty != "RSA" || k.Kid == "" {
			continue
		}
		nBytes, err := base64.RawURLEncoding.DecodeString(k.N)
		if err != nil {
			continue
		}
		eBytes, err := base64.RawURLEncoding.DecodeString(k.E)
		if err != nil {
			continue
		}
		eVal := 0
		for _, b := range eBytes {
			eVal = eVal<<8 | int(b)
		}
		if eVal <= 0 {
			continue
		}
		next[k.Kid] = &rsa.PublicKey{
			N: new(big.Int).SetBytes(nBytes),
			E: eVal,
		}
	}

	now := time.Now()
	v.mu.Lock()
	v.keys = next
	v.fetchedAt = now
	v.lastRefresh = now
	v.mu.Unlock()
	return nil
}
