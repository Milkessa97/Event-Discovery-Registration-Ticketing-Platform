package authn_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"

	"event-platform/libs/authn"
	"event-platform/libs/httpx"
)

func generateTestKeyPair(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	return pub, priv
}

func signTestJWT(t *testing.T, priv ed25519.PrivateKey, kid, sub, iss, aud string, exp time.Time, admin bool) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodEdDSA, authn.Claims{
		Name:    "Abebe",
		IsAdmin: admin,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   sub,
			Issuer:    iss,
			Audience:  jwt.ClaimStrings{aud},
			ID:        "tok-1",
			IssuedAt:  jwt.NewNumericDate(time.Now().Add(-time.Minute)),
			ExpiresAt: jwt.NewNumericDate(exp),
		},
	})
	tok.Header["kid"] = kid
	signed, err := tok.SignedString(priv)
	require.NoError(t, err)
	return signed
}

func TestJWKSVerifier_VerifiesRotatesAndRejectsBadTokens(t *testing.T) {
	pub1, priv1 := generateTestKeyPair(t)
	pub2, priv2 := generateTestKeyPair(t)

	jwk1, err := authn.EncodeEd25519JWK("k1", pub1)
	require.NoError(t, err)
	jwk2, err := authn.EncodeEd25519JWK("k2", pub2)
	require.NoError(t, err)

	var includeK2 atomic.Bool
	var hits atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		keys := []authn.JWK{jwk1}
		if includeK2.Load() {
			keys = append(keys, jwk2)
		}
		w.Header().Set("Content-Type", "application/json")
		require.NoError(t, json.NewEncoder(w).Encode(authn.JWKS{Keys: keys}))
	}))
	defer srv.Close()

	v := authn.NewJWKSVerifier(
		srv.URL,
		authn.DefaultIssuer,
		authn.DefaultAudience,
		authn.WithCacheTTL(time.Hour),
		authn.WithMinRefreshInterval(0),
	)

	t.Run("valid token and cached lookup", func(t *testing.T) {
		tok := signTestJWT(t, priv1, "k1", "user-123", authn.DefaultIssuer, authn.DefaultAudience, time.Now().Add(5*time.Minute), true)
		p, err := v.Verify(context.Background(), tok)
		require.NoError(t, err)
		require.Equal(t, "user-123", p.UserID)
		require.Equal(t, "Abebe", p.Name)
		require.True(t, p.IsAdmin)

		_, err = v.Verify(context.Background(), tok)
		require.NoError(t, err)
		require.Equal(t, int32(1), hits.Load(), "second verify should hit cached key without HTTP request")
	})

	t.Run("unknown kid triggers refresh for key rotation", func(t *testing.T) {
		includeK2.Store(true)
		tok2 := signTestJWT(t, priv2, "k2", "user-456", authn.DefaultIssuer, authn.DefaultAudience, time.Now().Add(5*time.Minute), false)
		p, err := v.Verify(context.Background(), tok2)
		require.NoError(t, err)
		require.Equal(t, "user-456", p.UserID)
		require.False(t, p.IsAdmin)
		require.GreaterOrEqual(t, hits.Load(), int32(2))
	})

	t.Run("rejects expired wrong issuer and wrong audience", func(t *testing.T) {
		expired := signTestJWT(t, priv1, "k1", "u1", authn.DefaultIssuer, authn.DefaultAudience, time.Now().Add(-time.Minute), false)
		_, err := v.Verify(context.Background(), expired)
		require.ErrorIs(t, err, authn.ErrUnauthorized)

		wrongIss := signTestJWT(t, priv1, "k1", "u1", "evil", authn.DefaultAudience, time.Now().Add(time.Minute), false)
		_, err = v.Verify(context.Background(), wrongIss)
		require.ErrorIs(t, err, authn.ErrUnauthorized)

		wrongAud := signTestJWT(t, priv1, "k1", "u1", authn.DefaultIssuer, "other-aud", time.Now().Add(time.Minute), false)
		_, err = v.Verify(context.Background(), wrongAud)
		require.ErrorIs(t, err, authn.ErrUnauthorized)
	})
}

func TestGinMiddlewares_RequireAndOptional(t *testing.T) {
	gin.SetMode(gin.TestMode)
	pub, priv := generateTestKeyPair(t)
	v := authn.NewStaticVerifier(authn.DefaultIssuer, authn.DefaultAudience, map[string]ed25519.PublicKey{"k1": pub})
	tok := signTestJWT(t, priv, "k1", "user-99", authn.DefaultIssuer, authn.DefaultAudience, time.Now().Add(5*time.Minute), false)

	r := gin.New()
	r.Use(httpx.CorrelationID())
	r.GET("/protected", authn.RequireAuth(v), func(c *gin.Context) {
		p, ok := authn.PrincipalFromGin(c)
		require.True(t, ok)
		c.JSON(http.StatusOK, gin.H{"user_id": p.UserID})
	})
	r.GET("/public", authn.OptionalAuth(v), func(c *gin.Context) {
		p, ok := authn.PrincipalFromGin(c)
		c.JSON(http.StatusOK, gin.H{"authenticated": ok, "user_id": p.UserID})
	})

	// Missing token -> 401 ProblemError
	w1 := httptest.NewRecorder()
	r.ServeHTTP(w1, httptest.NewRequest(http.MethodGet, "/protected", nil))
	require.Equal(t, http.StatusUnauthorized, w1.Code)
	require.Contains(t, w1.Body.String(), `"type":"unauthorized"`)

	// Valid token -> 200
	w2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/protected", nil)
	req2.Header.Set("Authorization", "Bearer "+tok)
	r.ServeHTTP(w2, req2)
	require.Equal(t, http.StatusOK, w2.Code)
	require.Contains(t, w2.Body.String(), `"user_id":"user-99"`)

	// Optional without token -> anonymous 200
	w3 := httptest.NewRecorder()
	r.ServeHTTP(w3, httptest.NewRequest(http.MethodGet, "/public", nil))
	require.Equal(t, http.StatusOK, w3.Code)
	require.Contains(t, w3.Body.String(), `"authenticated":false`)

	// Optional with bad token -> fails closed with 401
	w4 := httptest.NewRecorder()
	req4 := httptest.NewRequest(http.MethodGet, "/public", nil)
	req4.Header.Set("Authorization", "Bearer invalid.jwt")
	r.ServeHTTP(w4, req4)
	require.Equal(t, http.StatusUnauthorized, w4.Code)
}
