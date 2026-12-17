package app

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"event-platform/services/core/internal/domain"
)

// PresignedUpload describes a short-lived direct PUT upload grant and the resulting cover image URLs.
type PresignedUpload struct {
	UploadURL  string
	Method     string
	Headers    map[string]string
	ExpiresAt  time.Time
	CoverImage domain.CoverImage
}

// PresignStorage abstracts object upload presigning (local HMAC dev receiver in P1; S3/R2 in deploy per ADR-0017).
type PresignStorage interface {
	PresignPut(ctx context.Context, objectKey, contentType string, contentLength int64, expiresAt time.Time) (PresignedUpload, error)
}

// UploadConfig configures upload presign lifetimes and per-user rate limits.
type UploadConfig struct {
	PresignTTL   time.Duration
	UserLimit    int
	UserWindow   time.Duration
	Logger       *slog.Logger
}

// UploadUseCase issues short-lived signed image upload URLs.
type UploadUseCase struct {
	storage PresignStorage
	limiter RateLimiter
	cfg     UploadConfig
	logger  *slog.Logger
	now     func() time.Time
}

// NewUploadUseCase constructs an UploadUseCase.
func NewUploadUseCase(storage PresignStorage, limiter RateLimiter, cfg UploadConfig) *UploadUseCase {
	if cfg.PresignTTL <= 0 {
		cfg.PresignTTL = 10 * time.Minute
	}
	if cfg.UserLimit <= 0 {
		cfg.UserLimit = 30
	}
	if cfg.UserWindow <= 0 {
		cfg.UserWindow = time.Hour
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &UploadUseCase{
		storage: storage,
		limiter: limiter,
		cfg:     cfg,
		logger:  logger,
		now:     func() time.Time { return time.Now().UTC() },
	}
}

// Presign validates image MIME type and byte size, applies a per-user throttle, and returns a signed PUT URL.
func (uc *UploadUseCase) Presign(ctx context.Context, userID, contentType string, contentLength int64) (PresignedUpload, error) {
	ext, err := domain.ValidateUploadSpec(contentType, contentLength)
	if err != nil {
		return PresignedUpload{}, err
	}
	normalizedMIME := strings.ToLower(strings.TrimSpace(contentType))

	if uc.limiter != nil {
		allowed, retryAfter, rErr := uc.limiter.Allow(ctx, "uploads_presign", userID, uc.cfg.UserLimit, uc.cfg.UserWindow)
		if rErr != nil {
			uc.logger.WarnContext(ctx, "rate limiter unavailable; failing open", slog.String("route", "uploads_presign"), slog.Any("error", rErr))
		} else if !allowed {
			return PresignedUpload{}, &domain.RateLimitError{RetryAfter: retryAfter}
		}
	}

	id, err := newUUIDv7()
	if err != nil {
		return PresignedUpload{}, err
	}
	objectKey := id + ext
	expiresAt := uc.now().Add(uc.cfg.PresignTTL)
	return uc.storage.PresignPut(ctx, objectKey, normalizedMIME, contentLength, expiresAt)
}
