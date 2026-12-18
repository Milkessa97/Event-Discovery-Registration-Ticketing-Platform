package qr_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"event-platform/services/ticketing/internal/adapters/qr"
	"event-platform/services/ticketing/internal/domain"
)

func TestQRService_SignVerifyTamperRotationAndManifest(t *testing.T) {
	oldSvc, err := qr.NewService("qr-k1", "", true)
	require.NoError(t, err)

	// Production mode must reject empty private key.
	_, err = qr.NewService("qr-k1", "", false)
	require.Error(t, err)

	// Seed-based deterministic initialization for multi-replica pods.
	_, privSeeded, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	newSvc, err := qr.NewService("qr-k2", base64.StdEncoding.EncodeToString(privSeeded.Seed()), false)
	require.NoError(t, err)

	tk := domain.Ticket{
		ID:      uuid.Must(uuid.NewV7()).String(),
		EventID: uuid.Must(uuid.NewV7()).String(),
		UserID:  uuid.Must(uuid.NewV7()).String(),
	}

	keyID, tok, err := oldSvc.SignTicket(tk)
	require.NoError(t, err)
	require.Equal(t, "qr-k1", keyID)

	// Key rotation: newSvc verifies tokens signed by oldSvc as long as qr_signing_keys holds qr-k1.
	keys := []domain.QRSigningKey{
		{KeyID: "qr-k1", PublicKeyB64: oldSvc.PublicKeyB64(), Algorithm: "Ed25519", Active: false, CreatedAt: time.Now().UTC()},
		{KeyID: "qr-k2", PublicKeyB64: newSvc.PublicKeyB64(), Algorithm: "Ed25519", Active: true, CreatedAt: time.Now().UTC()},
	}
	payload, err := newSvc.VerifyToken(tok, keys)
	require.NoError(t, err)
	require.Equal(t, tk.ID, payload.TicketID)
	require.Equal(t, tk.EventID, payload.EventID)
	require.Equal(t, tk.UserID, payload.UserID)
	require.Equal(t, "qr-k1", payload.KeyID)

	// Tampered payload rejected cleanly.
	parts := strings.Split(tok, ".")
	require.Len(t, parts, 2)
	tamperedPayload := parts[0]
	if tamperedPayload[len(tamperedPayload)-1] == 'A' {
		tamperedPayload = tamperedPayload[:len(tamperedPayload)-1] + "B"
	} else {
		tamperedPayload = tamperedPayload[:len(tamperedPayload)-1] + "A"
	}
	_, err = newSvc.VerifyToken(tamperedPayload+"."+parts[1], keys)
	require.ErrorIs(t, err, qr.ErrInvalidToken)

	// Separate unrelated Ed25519 key (e.g. JWT key) must fail verification.
	jwtPub, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	_, err = oldSvc.VerifyToken(tok, []domain.QRSigningKey{
		{KeyID: "qr-k1", PublicKeyB64: base64.StdEncoding.EncodeToString(jwtPub), Algorithm: "Ed25519"},
	})
	require.ErrorIs(t, err, qr.ErrInvalidToken)

	// Manifest signature verification round-trip.
	canonical := []byte(`{"event_id":"1","event_status":"published","tickets":[]}`)
	mKid, mSigB64, err := newSvc.SignManifest(canonical)
	require.NoError(t, err)
	require.Equal(t, "qr-k2", mKid)
	mSig, err := base64.RawURLEncoding.DecodeString(mSigB64)
	require.NoError(t, err)
	require.True(t, ed25519.Verify(newSvc.PublicKey(), canonical, mSig))
}
