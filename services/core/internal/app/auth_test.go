package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"event-platform/services/core/internal/app"
	"event-platform/services/core/internal/domain"
)

type memAuthState struct {
	usersByID    map[string]domain.User
	usersByEmail map[string]string
	identities   map[string]string // provider:sub -> userID
	codes        []domain.EmailLoginCode
	refresh      map[string]domain.RefreshToken // hash -> token
	outbox       []app.OutboxEvent
}

func newMemAuthState() *memAuthState {
	return &memAuthState{
		usersByID:    make(map[string]domain.User),
		usersByEmail: make(map[string]string),
		identities:   make(map[string]string),
		refresh:      make(map[string]domain.RefreshToken),
	}
}

type memAuthRepo struct {
	st *memAuthState
}

func (m *memAuthRepo) RunInTx(ctx context.Context, fn func(context.Context, app.AuthRepo) error) error {
	return fn(ctx, m)
}

func (m *memAuthRepo) GetUserByID(_ context.Context, id string) (domain.User, error) {
	u, ok := m.st.usersByID[id]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return u, nil
}

func (m *memAuthRepo) GetUserByEmail(_ context.Context, email string) (domain.User, error) {
	id, ok := m.st.usersByEmail[email]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return m.st.usersByID[id], nil
}

func (m *memAuthRepo) GetUserByIdentity(_ context.Context, provider domain.AuthProvider, subject string) (domain.User, error) {
	id, ok := m.st.identities[string(provider)+":"+subject]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return m.st.usersByID[id], nil
}

func (m *memAuthRepo) InsertUser(_ context.Context, user domain.User) (domain.User, error) {
	m.st.usersByID[user.ID] = user
	m.st.usersByEmail[user.Email] = user.ID
	return user, nil
}

func (m *memAuthRepo) UpdateUserProfile(_ context.Context, userID, name string, city *string, language string, phone *string, updatedAt time.Time) (domain.User, error) {
	u, ok := m.st.usersByID[userID]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	u.Name = name
	u.City = city
	u.Language = language
	u.Phone = phone
	u.UpdatedAt = updatedAt
	m.st.usersByID[userID] = u
	return u, nil
}

func (m *memAuthRepo) InsertAuthIdentity(_ context.Context, id domain.AuthIdentity) error {
	key := string(id.Provider) + ":" + id.ProviderSubject
	if _, exists := m.st.identities[key]; !exists {
		m.st.identities[key] = id.UserID
	}
	return nil
}

func (m *memAuthRepo) InvalidateActiveLoginCodes(_ context.Context, email string, now time.Time) error {
	for i := range m.st.codes {
		if m.st.codes[i].Email == email && m.st.codes[i].ConsumedAt == nil {
			t := now
			m.st.codes[i].ConsumedAt = &t
		}
	}
	return nil
}

func (m *memAuthRepo) InsertEmailLoginCode(_ context.Context, code domain.EmailLoginCode) error {
	m.st.codes = append(m.st.codes, code)
	return nil
}

func (m *memAuthRepo) LockLatestActiveLoginCode(_ context.Context, email string) (domain.EmailLoginCode, error) {
	for i := len(m.st.codes) - 1; i >= 0; i-- {
		if m.st.codes[i].Email == email && m.st.codes[i].ConsumedAt == nil {
			return m.st.codes[i], nil
		}
	}
	return domain.EmailLoginCode{}, domain.ErrNotFound
}

func (m *memAuthRepo) IncrementLoginCodeAttempts(_ context.Context, codeID string, exhaustedAt *time.Time) error {
	for i := range m.st.codes {
		if m.st.codes[i].ID == codeID {
			m.st.codes[i].Attempts++
			if exhaustedAt != nil {
				t := *exhaustedAt
				m.st.codes[i].ConsumedAt = &t
			}
			return nil
		}
	}
	return domain.ErrNotFound
}

func (m *memAuthRepo) ConsumeLoginCode(_ context.Context, codeID string, now time.Time) (bool, error) {
	for i := range m.st.codes {
		if m.st.codes[i].ID == codeID && m.st.codes[i].ConsumedAt == nil {
			t := now
			m.st.codes[i].ConsumedAt = &t
			return true, nil
		}
	}
	return false, nil
}

func (m *memAuthRepo) InsertRefreshToken(_ context.Context, rt domain.RefreshToken) error {
	m.st.refresh[rt.TokenHash] = rt
	return nil
}

func (m *memAuthRepo) LockRefreshTokenByHash(_ context.Context, tokenHash string) (domain.RefreshToken, error) {
	rt, ok := m.st.refresh[tokenHash]
	if !ok {
		return domain.RefreshToken{}, domain.ErrNotFound
	}
	return rt, nil
}

func (m *memAuthRepo) MarkRefreshTokenRotated(_ context.Context, tokenID string, now time.Time) (bool, error) {
	for k, rt := range m.st.refresh {
		if rt.ID == tokenID && rt.RotatedAt == nil && rt.RevokedAt == nil {
			t := now
			rt.RotatedAt = &t
			m.st.refresh[k] = rt
			return true, nil
		}
	}
	return false, nil
}

func (m *memAuthRepo) RevokeRefreshTokenFamily(_ context.Context, familyID string, now time.Time) error {
	for k, rt := range m.st.refresh {
		if rt.FamilyID == familyID && rt.RevokedAt == nil {
			t := now
			rt.RevokedAt = &t
			m.st.refresh[k] = rt
		}
	}
	return nil
}

func (m *memAuthRepo) RevokeRefreshTokenByHash(_ context.Context, userID, tokenHash string, now time.Time) error {
	if rt, ok := m.st.refresh[tokenHash]; ok && rt.UserID == userID && rt.RevokedAt == nil {
		t := now
		rt.RevokedAt = &t
		m.st.refresh[tokenHash] = rt
	}
	return nil
}

func (m *memAuthRepo) SaveOutboxEvent(_ context.Context, evt app.OutboxEvent) error {
	m.st.outbox = append(m.st.outbox, evt)
	return nil
}

type fakeMailer struct {
	sent []struct {
		to   string
		code string
	}
}

func (f *fakeMailer) SendLoginCode(_ context.Context, toEmail, code string, _ time.Duration) error {
	f.sent = append(f.sent, struct {
		to   string
		code string
	}{to: toEmail, code: code})
	return nil
}

type fakeTokens struct{}

func (fakeTokens) IssueAccessToken(user domain.User) (string, int, error) {
	return "jwt-" + user.ID, 900, nil
}

func (fakeTokens) JWKS() []domain.JWK {
	return []domain.JWK{{Kty: "OKP", Crv: "Ed25519", Kid: "k1", X: "abc", Use: "sig", Alg: "EdDSA"}}
}

type fakeGoogle struct {
	ident app.GoogleIdentity
	err   error
}

func (g fakeGoogle) VerifyIDToken(context.Context, string) (app.GoogleIdentity, error) {
	return g.ident, g.err
}

func TestAuthUseCase_LoginCodeGoogleLinkingRefreshReuseAndUpdateMe(t *testing.T) {
	ctx := context.Background()
	st := newMemAuthState()
	repo := &memAuthRepo{st: st}
	mailer := &fakeMailer{}
	google := &fakeGoogle{
		ident: app.GoogleIdentity{
			Subject:       "google-sub-1",
			Email:         "abebe@example.com",
			EmailVerified: true,
			Name:          "Abebe Kebede",
		},
	}

	uc := app.NewAuthUseCase(repo, repo, mailer, google, fakeTokens{}, nil, app.AuthConfig{
		SecretPepper: "test-pepper",
	})

	// 1. Request login code for brand-new email -> uniform 600s + code emailed outside tx
	ttlSec, err := uc.RequestLoginCode(ctx, "Abebe@example.com", "127.0.0.1")
	require.NoError(t, err)
	require.Equal(t, 600, ttlSec)
	require.Len(t, mailer.sent, 1)
	require.Equal(t, "abebe@example.com", mailer.sent[0].to)
	code := mailer.sent[0].code

	// Wrong guess increments attempts cleanly (and does NOT roll back attempt count!)
	_, err = uc.VerifyLoginCode(ctx, "corr-1", "abebe@example.com", "000000", "127.0.0.1")
	if code == "000000" {
		_, err = uc.VerifyLoginCode(ctx, "corr-1", "abebe@example.com", "999999", "127.0.0.1")
	}
	require.ErrorIs(t, err, domain.ErrInvalidCredentials)
	require.Equal(t, 1, st.codes[0].Attempts)

	// Correct verify creates user + emits core.user.created without PII email
	sess1, err := uc.VerifyLoginCode(ctx, "corr-2", "abebe@example.com", code, "127.0.0.1")
	require.NoError(t, err)
	require.NotEmpty(t, sess1.AccessToken)
	require.NotEmpty(t, sess1.RefreshToken)
	require.Len(t, st.outbox, 1)
	require.Equal(t, "core.user.created", st.outbox[0].EventType)
	require.NotContains(t, string(st.outbox[0].Payload), "abebe@example.com")

	// 2. Google login with same verified email links existing account (no duplicate user!)
	sessGoogle, err := uc.SignInWithGoogle(ctx, "corr-3", "valid-google-token", "127.0.0.1")
	require.NoError(t, err)
	require.Equal(t, sess1.User.ID, sessGoogle.User.ID)
	require.Len(t, st.usersByID, 1)

	// 3. Refresh rotation succeeds; replaying old token triggers family revocation!
	sess2, err := uc.RefreshSession(ctx, sess1.RefreshToken, "127.0.0.1")
	require.NoError(t, err)
	require.NotEqual(t, sess1.RefreshToken, sess2.RefreshToken)

	// Replay old sess1.RefreshToken -> fails and revokes sess2's family too
	_, err = uc.RefreshSession(ctx, sess1.RefreshToken, "127.0.0.1")
	require.ErrorIs(t, err, domain.ErrInvalidCredentials)
	_, err = uc.RefreshSession(ctx, sess2.RefreshToken, "127.0.0.1")
	require.ErrorIs(t, err, domain.ErrInvalidCredentials)

	// 4. UpdateMe emits core.user.updated with city & language, without email/phone
	newName := "Abebe K."
	city := "Addis Ababa"
	lang := "am"
	phone := "+251911000000"
	updated, err := uc.UpdateMe(ctx, "corr-4", sess1.User.ID, app.UpdateMeInput{
		Name:     &newName,
		City:     &city,
		Language: &lang,
		Phone:    &phone,
	})
	require.NoError(t, err)
	require.Equal(t, "Abebe K.", updated.Name)
	require.NotNil(t, updated.City)
	require.Equal(t, "Addis Ababa", *updated.City)
	require.Equal(t, "core.user.updated", st.outbox[1].EventType)
	require.NotContains(t, string(st.outbox[1].Payload), "abebe@example.com")
	require.NotContains(t, string(st.outbox[1].Payload), "+251911000000")
}

type flakyLimiter struct {
	err   error
	allow bool
}

func (f flakyLimiter) Allow(context.Context, string, string, int, time.Duration) (bool, time.Duration, error) {
	if f.err != nil {
		return false, 0, f.err
	}
	if !f.allow {
		return false, 30 * time.Second, nil
	}
	return true, 0, nil
}

func TestAuthUseCase_RateLimitEnforcementAndFailOpenOnRedisError(t *testing.T) {
	ctx := context.Background()
	st := newMemAuthState()
	repo := &memAuthRepo{st: st}
	mailer := &fakeMailer{}

	// 1. Limiter rejecting -> 429 RateLimitError across verify, Google, and refresh.
	ucBlocked := app.NewAuthUseCase(repo, repo, mailer, fakeGoogle{}, fakeTokens{}, flakyLimiter{allow: false}, app.AuthConfig{
		SecretPepper: "test-pepper",
	})
	_, err := ucBlocked.RequestLoginCode(ctx, "a@example.com", "127.0.0.1")
	require.ErrorIs(t, err, domain.ErrRateLimited)
	_, err = ucBlocked.VerifyLoginCode(ctx, "c", "a@example.com", "123456", "127.0.0.1")
	require.ErrorIs(t, err, domain.ErrRateLimited)
	_, err = ucBlocked.SignInWithGoogle(ctx, "c", "tok", "127.0.0.1")
	require.ErrorIs(t, err, domain.ErrRateLimited)
	_, err = ucBlocked.RefreshSession(ctx, "rt", "127.0.0.1")
	require.ErrorIs(t, err, domain.ErrRateLimited)

	// 2. Redis error -> fails open so users can still request and verify codes.
	ucDegraded := app.NewAuthUseCase(repo, repo, mailer, fakeGoogle{}, fakeTokens{}, flakyLimiter{err: context.DeadlineExceeded}, app.AuthConfig{
		SecretPepper: "test-pepper",
	})
	ttl, err := ucDegraded.RequestLoginCode(ctx, "failopen@example.com", "127.0.0.1")
	require.NoError(t, err)
	require.Equal(t, 600, ttl)
	_, err = ucDegraded.VerifyLoginCode(ctx, "c", "failopen@example.com", mailer.sent[0].code, "127.0.0.1")
	require.NoError(t, err)
}
