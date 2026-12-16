// Package domain holds core's framework-free entities, rules, and value validations.
package domain

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net/mail"
	"strings"
	"time"
)

// Domain errors mapped cleanly to HTTP ProblemError responses by adapters.
var (
	ErrValidation         = errors.New("validation failed")
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrNotFound           = errors.New("not found")
	ErrRateLimited        = errors.New("rate limited")
)

// RateLimitError preserves RetryAfter when an operation is throttled.
type RateLimitError struct {
	RetryAfter time.Duration
}

func (e *RateLimitError) Error() string {
	return ErrRateLimited.Error()
}

func (e *RateLimitError) Unwrap() error {
	return ErrRateLimited
}

// AuthProvider identifies how a user proved ownership of an account.
type AuthProvider string

const (
	ProviderEmailCode AuthProvider = "email_code"
	ProviderGoogle    AuthProvider = "google"
)

// User represents a platform account owned by core.
type User struct {
	ID        string
	Email     string
	Name      string
	City      *string
	Language  string
	Phone     *string
	IsAdmin   bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// AuthIdentity links an external or passwordless login factor to a User.
type AuthIdentity struct {
	ID              string
	UserID          string
	Provider        AuthProvider
	ProviderSubject string
	CreatedAt       time.Time
}

// EmailLoginCode represents a short-lived 6-digit login challenge stored as a keyed hash.
type EmailLoginCode struct {
	ID          string
	Email       string
	CodeHash    string
	Attempts    int
	MaxAttempts int
	ExpiresAt   time.Time
	ConsumedAt  *time.Time
	CreatedAt   time.Time
}

// RefreshToken represents a rotating session credential belonging to a token family.
type RefreshToken struct {
	ID        string
	UserID    string
	FamilyID  string
	TokenHash string
	ExpiresAt time.Time
	RotatedAt *time.Time
	RevokedAt *time.Time
	CreatedAt time.Time
}

// RefreshState classifies a refresh token lookup under rotation reuse detection.
type RefreshState int

const (
	RefreshValid RefreshState = iota
	// RefreshReused means an already-rotated token was presented again, indicating theft or replay.
	RefreshReused
	RefreshRevokedOrExpired
)

// JWK describes a public verification key served at /.well-known/jwks.json.
type JWK struct {
	Kty string
	Crv string
	X   string
	Kid string
	Use string
	Alg string
}

// AuthSession is returned after a successful login, Google sign-in, or refresh rotation.
type AuthSession struct {
	AccessToken      string
	ExpiresInSeconds int
	RefreshToken     string
	RefreshExpiresAt time.Time
	User             User
}

// NormalizeEmail trims, lowercases, and validates an email address.
func NormalizeEmail(raw string) (string, error) {
	cleaned := strings.ToLower(strings.TrimSpace(raw))
	if cleaned == "" || len(cleaned) > 254 {
		return "", fmt.Errorf("%w: invalid email address", ErrValidation)
	}
	parsed, err := mail.ParseAddress(cleaned)
	if err != nil || parsed.Address != cleaned || !strings.Contains(cleaned, "@") {
		return "", fmt.Errorf("%w: invalid email address", ErrValidation)
	}
	return cleaned, nil
}

// ValidateSixDigitCode checks that a submitted login code is exactly 6 ASCII digits.
func ValidateSixDigitCode(raw string) (string, error) {
	code := strings.TrimSpace(raw)
	if len(code) != 6 {
		return "", fmt.Errorf("%w: login code must be 6 digits", ErrValidation)
	}
	for i := 0; i < len(code); i++ {
		if code[i] < '0' || code[i] > '9' {
			return "", fmt.Errorf("%w: login code must contain digits only", ErrValidation)
		}
	}
	return code, nil
}

// NormalizeName validates display names while blocking control characters.
func NormalizeName(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) > 120 {
		return "", fmt.Errorf("%w: name exceeds 120 characters", ErrValidation)
	}
	if hasControlChars(trimmed) {
		return "", fmt.Errorf("%w: name contains invalid characters", ErrValidation)
	}
	return trimmed, nil
}

// NormalizeLanguage validates a 2..10 character BCP-47/ISO language tag (default "en").
func NormalizeLanguage(raw string) (string, error) {
	lang := strings.TrimSpace(raw)
	if lang == "" {
		return "", fmt.Errorf("%w: language must not be empty", ErrValidation)
	}
	if len(lang) < 2 || len(lang) > 10 || hasControlChars(lang) {
		return "", fmt.Errorf("%w: language must be 2..10 valid characters", ErrValidation)
	}
	return lang, nil
}

// NormalizeOptionalField trims optional profile strings, maps blank strings to nil,
// and rejects control characters.
func NormalizeOptionalField(raw *string, maxLen int, fieldName string) (*string, error) {
	if raw == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return nil, nil
	}
	if len(trimmed) > maxLen {
		return nil, fmt.Errorf("%w: %s exceeds maximum length %d", ErrValidation, fieldName, maxLen)
	}
	if hasControlChars(trimmed) {
		return nil, fmt.Errorf("%w: %s contains invalid characters", ErrValidation, fieldName)
	}
	return &trimmed, nil
}

// NormalizePhone validates optional phone strings (7..20 chars, at least 7 digits).
func NormalizePhone(raw *string) (*string, error) {
	cleaned, err := NormalizeOptionalField(raw, 20, "phone")
	if err != nil || cleaned == nil {
		return cleaned, err
	}
	digits := 0
	for i := 0; i < len(*cleaned); i++ {
		ch := (*cleaned)[i]
		switch {
		case ch >= '0' && ch <= '9':
			digits++
		case ch == '+' || ch == '-' || ch == ' ' || ch == '(' || ch == ')':
		default:
			return nil, fmt.Errorf("%w: phone contains invalid characters", ErrValidation)
		}
	}
	if digits < 7 {
		return nil, fmt.Errorf("%w: phone must contain at least 7 digits", ErrValidation)
	}
	return cleaned, nil
}

func hasControlChars(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7f {
			return true
		}
	}
	return false
}

// GenerateSixDigitCode draws a cryptographically random, unbiased 6-digit login code.
func GenerateSixDigitCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", fmt.Errorf("generate 6-digit code: %w", err)
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

// GenerateOpaqueToken generates a 256-bit URL-safe random token for refresh cookies.
func GenerateOpaqueToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate opaque token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

// HashSecret computes an HMAC-SHA256 hex digest using a server-side pepper so codes and
// refresh tokens cannot be recovered from database backups.
func HashSecret(pepper, secret string) string {
	mac := hmac.New(sha256.New, []byte(pepper))
	mac.Write([]byte(secret))
	return hex.EncodeToString(mac.Sum(nil))
}

// ConstantTimeHashEqual compares two secret digests without leaking timing information.
func ConstantTimeHashEqual(a, b string) bool {
	return hmac.Equal([]byte(a), []byte(b))
}

// IsLoginCodeUsable verifies that a locked login code has not been consumed, exhausted, or expired.
func IsLoginCodeUsable(code EmailLoginCode, now time.Time) bool {
	if code.ConsumedAt != nil {
		return false
	}
	if code.Attempts >= code.MaxAttempts {
		return false
	}
	return now.Before(code.ExpiresAt)
}

// ClassifyRefreshToken evaluates whether a refresh token is valid, expired/revoked, or reused.
func ClassifyRefreshToken(tok RefreshToken, now time.Time) RefreshState {
	if tok.RotatedAt != nil {
		return RefreshReused
	}
	if tok.RevokedAt != nil || !now.Before(tok.ExpiresAt) {
		return RefreshRevokedOrExpired
	}
	return RefreshValid
}
