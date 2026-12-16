// Package auth implements core's Ed25519 JWT signing, JWKS publication, and Google OIDC verification.
package auth

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"event-platform/libs/authn"
	"event-platform/services/core/internal/domain"
)

// DefaultAccessTokenTTL is the lifetime of short-lived access JWTs (15 minutes).
const DefaultAccessTokenTTL = 15 * time.Minute

// EdDSATokenService signs JWTs with an Ed25519 keypair and publishes the matching JWK (ADR-0014).
type EdDSATokenService struct {
	kid       string
	priv      ed25519.PrivateKey
	pub       ed25519.PublicKey
	issuer    string
	audience  string
	accessTTL time.Duration
}

// NewEdDSATokenService loads a base64 Ed25519 key from keyB64 (accepts 64-byte full private key
// or 32-byte seed). Only APP_ENV=local may auto-generate an ephemeral dev key when keyB64 is empty.
func NewEdDSATokenService(appEnv, kid, keyB64 string, accessTTL time.Duration) (*EdDSATokenService, error) {
	if kid == "" {
		kid = "core-ed25519-1"
	}
	if accessTTL <= 0 {
		accessTTL = DefaultAccessTokenTTL
	}

	var priv ed25519.PrivateKey
	if strings.TrimSpace(keyB64) == "" {
		if appEnv != "local" {
			return nil, errors.New("JWT_PRIVATE_KEY_B64 is required outside APP_ENV=local")
		}
		_, genPriv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return nil, fmt.Errorf("generate local Ed25519 key: %w", err)
		}
		priv = genPriv
	} else {
		raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(keyB64))
		if err != nil {
			return nil, fmt.Errorf("decode JWT_PRIVATE_KEY_B64: %w", err)
		}
		switch len(raw) {
		case ed25519.SeedSize:
			if bytes.Equal(raw, make([]byte, ed25519.SeedSize)) {
				return nil, errors.New("JWT_PRIVATE_KEY_B64 must not be all zeros")
			}
			priv = ed25519.NewKeyFromSeed(raw)
		case ed25519.PrivateKeySize:
			seed := raw[:ed25519.SeedSize]
			if bytes.Equal(seed, make([]byte, ed25519.SeedSize)) {
				return nil, errors.New("JWT_PRIVATE_KEY_B64 must not be all zeros")
			}
			derived := ed25519.NewKeyFromSeed(seed)
			if !bytes.Equal(derived, raw) {
				return nil, errors.New("JWT_PRIVATE_KEY_B64 private key bytes do not match derived key")
			}
			priv = ed25519.PrivateKey(raw)
		default:
			return nil, fmt.Errorf("invalid Ed25519 private key length %d (expected 32 or 64)", len(raw))
		}
	}

	pub, ok := priv.Public().(ed25519.PublicKey)
	if !ok {
		return nil, errors.New("extract Ed25519 public key")
	}

	return &EdDSATokenService{
		kid:       kid,
		priv:      priv,
		pub:       pub,
		issuer:    authn.DefaultIssuer,
		audience:  authn.DefaultAudience,
		accessTTL: accessTTL,
	}, nil
}

// IssueAccessToken signs a short-lived EdDSA JWT carrying minimal caller identity claims.
func (s *EdDSATokenService) IssueAccessToken(user domain.User) (string, int, error) {
	jti, err := uuid.NewV7()
	if err != nil {
		return "", 0, fmt.Errorf("generate jti: %w", err)
	}

	now := time.Now().UTC()
	exp := now.Add(s.accessTTL)
	tok := jwt.NewWithClaims(jwt.SigningMethodEdDSA, authn.Claims{
		Name:    user.Name,
		IsAdmin: user.IsAdmin,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   user.ID,
			Issuer:    s.issuer,
			Audience:  jwt.ClaimStrings{s.audience},
			ID:        jti.String(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(exp),
		},
	})
	tok.Header["kid"] = s.kid

	signed, err := tok.SignedString(s.priv)
	if err != nil {
		return "", 0, fmt.Errorf("sign access token: %w", err)
	}
	return signed, int(s.accessTTL.Seconds()), nil
}

// PublicKeys exposes active verification keys for core's own in-process authn verifier.
func (s *EdDSATokenService) PublicKeys() map[string]ed25519.PublicKey {
	return map[string]ed25519.PublicKey{s.kid: s.pub}
}

// JWKS returns public key entries formatted for /.well-known/jwks.json.
func (s *EdDSATokenService) JWKS() []domain.JWK {
	jwk, err := authn.EncodeEd25519JWK(s.kid, s.pub)
	if err != nil {
		return nil
	}
	return []domain.JWK{{
		Kty: jwk.Kty,
		Crv: jwk.Crv,
		X:   jwk.X,
		Kid: jwk.Kid,
		Use: jwk.Use,
		Alg: jwk.Alg,
	}}
}
