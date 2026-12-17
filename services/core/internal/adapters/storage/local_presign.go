// Package storage implements image upload presigning and local disk storage (ADR-0017).
package storage

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"event-platform/services/core/internal/app"
	"event-platform/services/core/internal/domain"
)

var validObjectKeyRe = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)

// ErrSignatureInvalid indicates a missing, tampered, or expired HMAC upload signature.
var ErrSignatureInvalid = errors.New("invalid or expired upload signature")

// ErrUploadTooLarge indicates the uploaded body exceeded the presigned max_bytes limit.
var ErrUploadTooLarge = errors.New("upload exceeds signed max_bytes")

// ErrUploadEmpty indicates an empty upload body.
var ErrUploadEmpty = errors.New("upload payload is empty")

// LocalPresignStorage issues HMAC-SHA256 signed upload URLs and stores uploaded images
// in a local directory behind a PresignStorage port so deployment can swap in S3/R2 later.
type LocalPresignStorage struct {
	baseDir       string
	publicBaseURL string
	secret        []byte
	now           func() time.Time
}

// NewLocalPresignStorage constructs a LocalPresignStorage adapter.
func NewLocalPresignStorage(baseDir, publicBaseURL, hmacSecret string) *LocalPresignStorage {
	if strings.TrimSpace(baseDir) == "" {
		baseDir = filepath.Join(".", "tmp", "uploads")
	}
	baseURL := strings.TrimRight(strings.TrimSpace(publicBaseURL), "/")
	if baseURL == "" {
		baseURL = "http://localhost:8080"
	}
	return &LocalPresignStorage{
		baseDir:       baseDir,
		publicBaseURL: baseURL,
		secret:        []byte(hmacSecret),
		now:           func() time.Time { return time.Now().UTC() },
	}
}

// PresignPut signs an upload grant scoped to objectKey, contentType, exact maxBytes, and expiry.
func (s *LocalPresignStorage) PresignPut(_ context.Context, objectKey, contentType string, contentLength int64, expiresAt time.Time) (app.PresignedUpload, error) {
	if !validObjectKeyRe.MatchString(objectKey) || strings.Contains(objectKey, "..") {
		return app.PresignedUpload{}, fmt.Errorf("%w: invalid object key", domain.ErrValidation)
	}
	expUnix := expiresAt.UTC().Unix()
	sig := s.sign(objectKey, contentType, contentLength, expUnix)

	q := url.Values{}
	q.Set("expires", strconv.FormatInt(expUnix, 10))
	q.Set("max_bytes", strconv.FormatInt(contentLength, 10))
	q.Set("content_type", contentType)
	q.Set("sig", sig)

	uploadURL := fmt.Sprintf("%s/v1/uploads/local/%s?%s", s.publicBaseURL, url.PathEscape(objectKey), q.Encode())
	publicURL := fmt.Sprintf("%s/v1/uploads/local/%s", s.publicBaseURL, url.PathEscape(objectKey))

	return app.PresignedUpload{
		UploadURL: uploadURL,
		Method:    http.MethodPut,
		Headers: map[string]string{
			"Content-Type": contentType,
		},
		ExpiresAt: expiresAt.UTC(),
		CoverImage: domain.CoverImage{
			Thumb: publicURL,
			Card:  publicURL,
			Full:  publicURL,
		},
	}, nil
}

// Store verifies the HMAC signature, bounds size, sniffs image magic bytes, and persists atomically.
func (s *LocalPresignStorage) Store(objectKey, contentType string, maxBytes, expiresUnix int64, sig string, data []byte) (string, int64, error) {
	if !validObjectKeyRe.MatchString(objectKey) || strings.Contains(objectKey, "..") {
		return "", 0, ErrSignatureInvalid
	}
	if maxBytes <= 0 || maxBytes > domain.MaxUploadBytes {
		return "", 0, ErrSignatureInvalid
	}
	if expiresUnix < s.now().Unix() {
		return "", 0, ErrSignatureInvalid
	}
	expected := s.sign(objectKey, contentType, maxBytes, expiresUnix)
	if !hmac.Equal([]byte(sig), []byte(expected)) {
		return "", 0, ErrSignatureInvalid
	}
	if len(data) == 0 {
		return "", 0, ErrUploadEmpty
	}
	if int64(len(data)) > maxBytes {
		return "", 0, ErrUploadTooLarge
	}

	detected := http.DetectContentType(data)
	if !strings.EqualFold(detected, contentType) {
		return "", 0, fmt.Errorf("%w: file bytes do not match declared %s (detected %s)", domain.ErrValidation, contentType, detected)
	}

	if err := os.MkdirAll(s.baseDir, 0o750); err != nil {
		return "", 0, fmt.Errorf("create upload directory: %w", err)
	}
	targetPath := filepath.Join(s.baseDir, filepath.Base(objectKey))
	tmpFile, err := os.CreateTemp(s.baseDir, ".upload-*")
	if err != nil {
		return "", 0, fmt.Errorf("create temp upload file: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		return "", 0, fmt.Errorf("write upload data: %w", err)
	}
	if err := tmpFile.Chmod(0o644); err != nil {
		_ = tmpFile.Close()
		return "", 0, fmt.Errorf("chmod upload file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return "", 0, fmt.Errorf("close upload file: %w", err)
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		return "", 0, fmt.Errorf("finalize upload file: %w", err)
	}
	cleanupTmp = false

	publicURL := fmt.Sprintf("%s/v1/uploads/local/%s", s.publicBaseURL, url.PathEscape(objectKey))
	return publicURL, int64(len(data)), nil
}

// Read returns stored bytes and detected MIME type for public image serving.
func (s *LocalPresignStorage) Read(objectKey string) ([]byte, string, error) {
	if !validObjectKeyRe.MatchString(objectKey) || strings.Contains(objectKey, "..") {
		return nil, "", domain.ErrNotFound
	}
	targetPath := filepath.Join(s.baseDir, filepath.Base(objectKey))
	data, err := os.ReadFile(targetPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, "", domain.ErrNotFound
		}
		return nil, "", err
	}
	return data, http.DetectContentType(data), nil
}

func (s *LocalPresignStorage) sign(objectKey, contentType string, maxBytes, expiresUnix int64) string {
	msg := fmt.Sprintf("upload|%s|%s|%d|%d", objectKey, strings.ToLower(strings.TrimSpace(contentType)), maxBytes, expiresUnix)
	mac := hmac.New(sha256.New, s.secret)
	_, _ = mac.Write([]byte(msg))
	return hex.EncodeToString(mac.Sum(nil))
}
