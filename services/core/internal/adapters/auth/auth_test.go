package auth_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"

	"event-platform/libs/authn"
	"event-platform/services/core/internal/adapters/auth"
	"event-platform/services/core/internal/domain"
)

func TestEdDSATokenService_ValidationAndSigning(t *testing.T) {
	_, err := auth.NewEdDSATokenService("production", "k1", "", time.Minute)
	require.Error(t, err, "empty key must be rejected outside local")

	zeros := base64.StdEncoding.EncodeToString(make([]byte, 32))
	_, err = auth.NewEdDSATokenService("local", "k1", zeros, time.Minute)
	require.Error(t, err, "all-zero seed must be rejected")

	corrupted := make([]byte, 64)
	corrupted[0] = 7
	corruptedB64 := base64.StdEncoding.EncodeToString(corrupted)
	_, err = auth.NewEdDSATokenService("local", "k1", corruptedB64, time.Minute)
	require.Error(t, err, "mismatched 64-byte private key must be rejected")

	svc, err := auth.NewEdDSATokenService("local", "k1", "", 5*time.Minute)
	require.NoError(t, err)

	tok, expSec, err := svc.IssueAccessToken(domain.User{
		ID:      "u-1",
		Name:    "Abebe",
		IsAdmin: true,
	})
	require.NoError(t, err)
	require.Equal(t, 300, expSec)

	verifier := authn.NewStaticVerifier(authn.DefaultIssuer, authn.DefaultAudience, svc.PublicKeys())
	principal, err := verifier.Verify(context.Background(), tok)
	require.NoError(t, err)
	require.Equal(t, "u-1", principal.UserID)
	require.True(t, principal.IsAdmin)
}

func TestGoogleOIDCVerifier_ValidatesClaimsAndEnforcesCooldown(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		nB64 := base64.RawURLEncoding.EncodeToString(priv.N.Bytes())
		eB64 := base64.RawURLEncoding.EncodeToString(big.NewInt(int64(priv.E)).Bytes())
		w.Header().Set("Content-Type", "application/json")
		require.NoError(t, json.NewEncoder(w).Encode(map[string]any{
			"keys": []map[string]any{{
				"kty": "RSA",
				"kid": "g-k1",
				"alg": "RS256",
				"n":   nB64,
				"e":   eB64,
			}},
		}))
	}))
	defer srv.Close()

	verifier := auth.NewGoogleOIDCVerifierWithOptions("client-123", srv.URL, srv.Client(), time.Minute)

	signGoogle := func(kid, aud, iss, sub string, emailVerified bool, exp time.Time) string {
		tok := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
			"aud":            aud,
			"iss":            iss,
			"sub":            sub,
			"email":          "hana@example.com",
			"email_verified": emailVerified,
			"name":           "Hana",
			"exp":            exp.Unix(),
		})
		tok.Header["kid"] = kid
		s, signErr := tok.SignedString(priv)
		require.NoError(t, signErr)
		return s
	}

	// Valid Google token
	ident, err := verifier.VerifyIDToken(context.Background(), signGoogle("g-k1", "client-123", "https://accounts.google.com", "sub-99", true, time.Now().Add(time.Minute)))
	require.NoError(t, err)
	require.Equal(t, "sub-99", ident.Subject)
	require.True(t, ident.EmailVerified)

	// Unverified email rejected
	_, err = verifier.VerifyIDToken(context.Background(), signGoogle("g-k1", "client-123", "https://accounts.google.com", "sub-99", false, time.Now().Add(time.Minute)))
	require.Error(t, err)

	// Wrong audience / wrong issuer rejected
	_, err = verifier.VerifyIDToken(context.Background(), signGoogle("g-k1", "other-client", "https://accounts.google.com", "sub-99", true, time.Now().Add(time.Minute)))
	require.Error(t, err)
	_, err = verifier.VerifyIDToken(context.Background(), signGoogle("g-k1", "client-123", "https://evil.example", "sub-99", true, time.Now().Add(time.Minute)))
	require.Error(t, err)

	// Repeated unknown kids must NOT spam Google's JWKS endpoint within cooldown.
	beforeHits := hits.Load()
	for range 5 {
		_, err = verifier.VerifyIDToken(context.Background(), signGoogle("forged-kid", "client-123", "https://accounts.google.com", "sub-99", true, time.Now().Add(time.Minute)))
		require.Error(t, err)
	}
	require.Equal(t, beforeHits, hits.Load(), "unknown kid should respect minRefresh cooldown")
}
