package domain_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"event-platform/services/core/internal/domain"
)

func TestNormalizeEmail(t *testing.T) {
	got, err := domain.NormalizeEmail("  Abebe.K@Example.COM ")
	require.NoError(t, err)
	require.Equal(t, "abebe.k@example.com", got)

	for _, bad := range []string{"", "not-an-email", "a@b@c", "Abebe <abebe@example.com>"} {
		_, err := domain.NormalizeEmail(bad)
		require.ErrorIs(t, err, domain.ErrValidation, "input: %q", bad)
	}
}

func TestValidateSixDigitCode(t *testing.T) {
	got, err := domain.ValidateSixDigitCode(" 042918 ")
	require.NoError(t, err)
	require.Equal(t, "042918", got)

	for _, bad := range []string{"", "12345", "1234567", "12ab56"} {
		_, err := domain.ValidateSixDigitCode(bad)
		require.ErrorIs(t, err, domain.ErrValidation)
	}
}

func TestClassifyRefreshToken(t *testing.T) {
	now := time.Unix(1700000000, 0).UTC()
	rotatedAt := now.Add(-time.Minute)
	revokedAt := now.Add(-time.Minute)

	require.Equal(t, domain.RefreshValid, domain.ClassifyRefreshToken(domain.RefreshToken{
		ExpiresAt: now.Add(time.Hour),
	}, now))

	require.Equal(t, domain.RefreshReused, domain.ClassifyRefreshToken(domain.RefreshToken{
		ExpiresAt: now.Add(time.Hour),
		RotatedAt: &rotatedAt,
	}, now))

	require.Equal(t, domain.RefreshRevokedOrExpired, domain.ClassifyRefreshToken(domain.RefreshToken{
		ExpiresAt: now.Add(time.Hour),
		RevokedAt: &revokedAt,
	}, now))

	require.Equal(t, domain.RefreshRevokedOrExpired, domain.ClassifyRefreshToken(domain.RefreshToken{
		ExpiresAt: now.Add(-time.Second),
	}, now))
}

func TestHashSecret_AndConstantTimeEqual(t *testing.T) {
	h1 := domain.HashSecret("pepper", "123456")
	h2 := domain.HashSecret("pepper", "123456")
	h3 := domain.HashSecret("other", "123456")

	require.True(t, domain.ConstantTimeHashEqual(h1, h2))
	require.False(t, domain.ConstantTimeHashEqual(h1, h3))
}

func TestNormalizeNameAndPhone_RejectsBadInput(t *testing.T) {
	name, err := domain.NormalizeName("  Hanna T.  ")
	require.NoError(t, err)
	require.Equal(t, "Hanna T.", name)

	_, err = domain.NormalizeName("Hanna\r\nInjected")
	require.ErrorIs(t, err, domain.ErrValidation)

	cityArg := "Addis\x00Ababa"
	_, err = domain.NormalizeOptionalField(&cityArg, 100, "city")
	require.ErrorIs(t, err, domain.ErrValidation)

	goodPhone := "+251 911-000000"
	p, err := domain.NormalizePhone(&goodPhone)
	require.NoError(t, err)
	require.NotNil(t, p)

	for _, bad := range []string{"abc", "12345", "+251\n911000000"} {
		b := bad
		_, err := domain.NormalizePhone(&b)
		require.ErrorIs(t, err, domain.ErrValidation, "phone: %q", bad)
	}
}
