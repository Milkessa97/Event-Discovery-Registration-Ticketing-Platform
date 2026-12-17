package storage_test

import (
	"context"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"event-platform/services/core/internal/adapters/storage"
	"event-platform/services/core/internal/domain"
)

func TestLocalPresignStorage_RoundTripAndSecurityGuards(t *testing.T) {
	dir := t.TempDir()
	st := storage.NewLocalPresignStorage(dir, "http://localhost:8080", "storage-test-secret")
	ctx := context.Background()

	exp := time.Now().UTC().Add(5 * time.Minute)
	presigned, err := st.PresignPut(ctx, "0194-sample.png", "image/png", 64, exp)
	require.NoError(t, err)

	u, err := url.Parse(presigned.UploadURL)
	require.NoError(t, err)
	q := u.Query()
	expires, _ := strconv.ParseInt(q.Get("expires"), 10, 64)
	maxBytes, _ := strconv.ParseInt(q.Get("max_bytes"), 10, 64)

	// Minimal valid PNG magic header + padding.
	pngBytes := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")

	// Tampered signature must be rejected.
	_, _, err = st.Store("0194-sample.png", q.Get("content_type"), maxBytes, expires, "bad-sig", pngBytes)
	require.ErrorIs(t, err, storage.ErrSignatureInvalid)

	// Disguised text file claiming image/png must fail MIME sniffing.
	_, _, err = st.Store("0194-sample.png", q.Get("content_type"), maxBytes, expires, q.Get("sig"), []byte("not really an image"))
	require.ErrorIs(t, err, domain.ErrValidation)

	// Expired grant must be rejected.
	_, _, err = st.Store("0194-sample.png", q.Get("content_type"), maxBytes, time.Now().UTC().Add(-time.Minute).Unix(), q.Get("sig"), pngBytes)
	require.ErrorIs(t, err, storage.ErrSignatureInvalid)

	// Valid store + read roundtrip.
	pubURL, written, err := st.Store("0194-sample.png", q.Get("content_type"), maxBytes, expires, q.Get("sig"), pngBytes)
	require.NoError(t, err)
	require.Equal(t, int64(len(pngBytes)), written)
	require.Equal(t, "http://localhost:8080/v1/uploads/local/0194-sample.png", pubURL)

	readBytes, mimeType, err := st.Read("0194-sample.png")
	require.NoError(t, err)
	require.Equal(t, "image/png", mimeType)
	require.Equal(t, pngBytes, readBytes)

	// Traversal key must fail.
	_, _, err = st.Read("../secret.txt")
	require.ErrorIs(t, err, domain.ErrNotFound)
}
