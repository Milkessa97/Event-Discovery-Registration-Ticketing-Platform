// Package qr provides dedicated Ed25519 signing and offline verification for ticket QR tokens
// and offline check-in manifests, strictly isolated from auth JWT signing keys.
package qr

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"event-platform/services/ticketing/internal/domain"
)

// ErrInvalidToken indicates a malformed, unknown-key, or cryptographically tampered QR token.
var ErrInvalidToken = errors.New("invalid qr token")

type wireQRPayload struct {
	V   int    `json:"v"`
	Tid string `json:"tid"`
	Eid string `json:"eid"`
	Uid string `json:"uid"`
	Kid string `json:"kid"`
}

// Service signs ticket QR tokens and offline check-in manifests using Ed25519.
type Service struct {
	keyID string
	priv  ed25519.PrivateKey
	pub   ed25519.PublicKey
}

// NewService constructs a QR signing Service from a base64-encoded Ed25519 private key
// (PKCS#8 DER, 64-byte private key, or 32-byte seed). When allowEphemeral is true and privB64
// is empty (APP_ENV=local), an ephemeral Ed25519 keypair is generated automatically.
func NewService(keyID, privB64 string, allowEphemeral bool) (*Service, error) {
	keyID = strings.TrimSpace(keyID)
	if keyID == "" {
		return nil, errors.New("qr key_id is required")
	}

	var priv ed25519.PrivateKey
	if strings.TrimSpace(privB64) == "" {
		if !allowEphemeral {
			return nil, errors.New("QR_SIGNING_PRIVATE_KEY_B64 is required when ephemeral keys are disabled")
		}
		_, generated, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return nil, fmt.Errorf("generate ephemeral Ed25519 QR key: %w", err)
		}
		priv = generated
	} else {
		parsed, err := parsePrivateKeyB64(privB64)
		if err != nil {
			return nil, err
		}
		priv = parsed
	}

	pub, ok := priv.Public().(ed25519.PublicKey)
	if !ok {
		return nil, errors.New("unexpected Ed25519 public key type")
	}
	return &Service{
		keyID: keyID,
		priv:  priv,
		pub:   pub,
	}, nil
}

// KeyID returns the active key identifier stamped into signed QR payloads and manifests.
func (s *Service) KeyID() string {
	return s.keyID
}

// PublicKeyB64 returns the standard base64-encoded raw 32-byte Ed25519 public key.
func (s *Service) PublicKeyB64() string {
	return base64.StdEncoding.EncodeToString(s.pub)
}

// PublicKey returns the active Ed25519 public key.
func (s *Service) PublicKey() ed25519.PublicKey {
	return s.pub
}

// SignTicket creates a compact <payload_b64url>.<sig_b64url> Ed25519 QR token binding
// ticket_id, event_id, user_id, and key_id.
func (s *Service) SignTicket(ticket domain.Ticket) (string, string, error) {
	if _, err := uuid.Parse(ticket.ID); err != nil {
		return "", "", fmt.Errorf("invalid ticket id for qr: %w", err)
	}
	if _, err := uuid.Parse(ticket.EventID); err != nil {
		return "", "", fmt.Errorf("invalid event id for qr: %w", err)
	}
	if _, err := uuid.Parse(ticket.UserID); err != nil {
		return "", "", fmt.Errorf("invalid user id for qr: %w", err)
	}

	raw, err := json.Marshal(wireQRPayload{
		V:   1,
		Tid: ticket.ID,
		Eid: ticket.EventID,
		Uid: ticket.UserID,
		Kid: s.keyID,
	})
	if err != nil {
		return "", "", fmt.Errorf("marshal qr payload: %w", err)
	}
	payloadB64 := base64.RawURLEncoding.EncodeToString(raw)
	sig := ed25519.Sign(s.priv, []byte(payloadB64))
	return s.keyID, payloadB64 + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

// SignManifest computes a base64url Ed25519 signature over canonical manifest JSON bytes.
func (s *Service) SignManifest(canonicalJSON []byte) (string, string, error) {
	if len(canonicalJSON) == 0 {
		return "", "", errors.New("manifest payload is empty")
	}
	sig := ed25519.Sign(s.priv, canonicalJSON)
	return s.keyID, base64.RawURLEncoding.EncodeToString(sig), nil
}

// DecodePublicKeyB64 decodes a stored base64-encoded 32-byte Ed25519 public key.
func DecodePublicKeyB64(raw string) (ed25519.PublicKey, error) {
	b, err := decodeBase64Flexible(raw)
	if err != nil {
		return nil, fmt.Errorf("decode public key: %w", err)
	}
	if len(b) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("invalid Ed25519 public key size %d", len(b))
	}
	return ed25519.PublicKey(b), nil
}

// VerifyToken verifies a compact QR token against public keys read from qr_signing_keys.
func (s *Service) VerifyToken(token string, keys []domain.QRSigningKey) (domain.QRPayload, error) {
	pubMap := make(map[string]ed25519.PublicKey, len(keys)+1)
	for _, k := range keys {
		if k.Algorithm != "" && k.Algorithm != "Ed25519" {
			continue
		}
		pub, err := DecodePublicKeyB64(k.PublicKeyB64)
		if err != nil {
			continue
		}
		pubMap[k.KeyID] = pub
	}
	if _, ok := pubMap[s.keyID]; !ok {
		pubMap[s.keyID] = s.pub
	}
	return VerifyTokenWithMap(token, pubMap)
}

// VerifyTokenWithMap verifies a compact QR token against pre-decoded Ed25519 public keys indexed by key_id.
func VerifyTokenWithMap(token string, publicKeys map[string]ed25519.PublicKey) (domain.QRPayload, error) {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return domain.QRPayload{}, fmt.Errorf("%w: malformed token structure", ErrInvalidToken)
	}

	rawPayload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return domain.QRPayload{}, fmt.Errorf("%w: malformed payload encoding", ErrInvalidToken)
	}
	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return domain.QRPayload{}, fmt.Errorf("%w: malformed signature encoding", ErrInvalidToken)
	}

	var p wireQRPayload
	if err := json.Unmarshal(rawPayload, &p); err != nil {
		return domain.QRPayload{}, fmt.Errorf("%w: malformed payload JSON", ErrInvalidToken)
	}
	if p.V != 1 || p.Kid == "" {
		return domain.QRPayload{}, fmt.Errorf("%w: unsupported qr version or missing key id", ErrInvalidToken)
	}
	if _, err := uuid.Parse(p.Tid); err != nil {
		return domain.QRPayload{}, fmt.Errorf("%w: invalid ticket id", ErrInvalidToken)
	}
	if _, err := uuid.Parse(p.Eid); err != nil {
		return domain.QRPayload{}, fmt.Errorf("%w: invalid event id", ErrInvalidToken)
	}
	if _, err := uuid.Parse(p.Uid); err != nil {
		return domain.QRPayload{}, fmt.Errorf("%w: invalid user id", ErrInvalidToken)
	}

	pub, ok := publicKeys[p.Kid]
	if !ok {
		return domain.QRPayload{}, fmt.Errorf("%w: unknown signing key %q", ErrInvalidToken, p.Kid)
	}
	if !ed25519.Verify(pub, []byte(parts[0]), sigBytes) {
		return domain.QRPayload{}, fmt.Errorf("%w: signature verification failed", ErrInvalidToken)
	}

	return domain.QRPayload{
		Version:  p.V,
		TicketID: p.Tid,
		EventID:  p.Eid,
		UserID:   p.Uid,
		KeyID:    p.Kid,
	}, nil
}

func parsePrivateKeyB64(raw string) (ed25519.PrivateKey, error) {
	derOrSeed, err := decodeBase64Flexible(raw)
	if err != nil {
		return nil, fmt.Errorf("decode QR_SIGNING_PRIVATE_KEY_B64: %w", err)
	}
	if parsed, err := x509.ParsePKCS8PrivateKey(derOrSeed); err == nil {
		edPriv, ok := parsed.(ed25519.PrivateKey)
		if !ok {
			return nil, errors.New("QR_SIGNING_PRIVATE_KEY_B64 PKCS8 key is not Ed25519")
		}
		return edPriv, nil
	}
	switch len(derOrSeed) {
	case ed25519.SeedSize:
		return ed25519.NewKeyFromSeed(derOrSeed), nil
	case ed25519.PrivateKeySize:
		return ed25519.PrivateKey(derOrSeed), nil
	default:
		return nil, fmt.Errorf("invalid Ed25519 QR private key length %d", len(derOrSeed))
	}
}

func decodeBase64Flexible(raw string) ([]byte, error) {
	clean := strings.TrimSpace(raw)
	for _, enc := range []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	} {
		if b, err := enc.DecodeString(clean); err == nil {
			return b, nil
		}
	}
	return nil, errors.New("invalid base64 encoding")
}
