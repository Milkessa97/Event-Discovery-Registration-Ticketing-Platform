package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"event-platform/services/core/internal/domain"
)

const (
	// LoginCodeTTL is the lifetime of a 6-digit email verification code (API-CONTRACT-DRAFT.md §13).
	LoginCodeTTL = 10 * time.Minute
	// LoginCodeMaxAttempts limits wrong guesses per issued 6-digit code.
	LoginCodeMaxAttempts = 5
	// DefaultRefreshTokenTTL is the rolling session window for refresh cookies.
	DefaultRefreshTokenTTL = 30 * 24 * time.Hour
)

// OutboxEvent represents a domain event written inside the same DB transaction as business state.
type OutboxEvent struct {
	ID            string
	EventType     string
	SchemaVersion int
	Subject       string
	CorrelationID string
	Payload       json.RawMessage
}

// AuthRepo defines all persistence operations required by auth and profile use cases.
type AuthRepo interface {
	GetUserByID(ctx context.Context, id string) (domain.User, error)
	GetUserByEmail(ctx context.Context, email string) (domain.User, error)
	GetUserByIdentity(ctx context.Context, provider domain.AuthProvider, subject string) (domain.User, error)
	InsertUser(ctx context.Context, user domain.User) (domain.User, error)
	UpdateUserProfile(ctx context.Context, userID, name string, city *string, language string, phone *string, updatedAt time.Time) (domain.User, error)
	InsertAuthIdentity(ctx context.Context, id domain.AuthIdentity) error

	InvalidateActiveLoginCodes(ctx context.Context, email string, now time.Time) error
	InsertEmailLoginCode(ctx context.Context, code domain.EmailLoginCode) error
	LockLatestActiveLoginCode(ctx context.Context, email string) (domain.EmailLoginCode, error)
	IncrementLoginCodeAttempts(ctx context.Context, codeID string, exhaustedAt *time.Time) error
	ConsumeLoginCode(ctx context.Context, codeID string, now time.Time) (bool, error)

	InsertRefreshToken(ctx context.Context, rt domain.RefreshToken) error
	LockRefreshTokenByHash(ctx context.Context, tokenHash string) (domain.RefreshToken, error)
	MarkRefreshTokenRotated(ctx context.Context, tokenID string, now time.Time) (bool, error)
	RevokeRefreshTokenFamily(ctx context.Context, familyID string, now time.Time) error
	RevokeRefreshTokenByHash(ctx context.Context, userID, tokenHash string, now time.Time) error

	SaveOutboxEvent(ctx context.Context, evt OutboxEvent) error
}

// AuthTxManager runs a callback inside a single PostgreSQL transaction (AGENTs rule: RunInTx port).
type AuthTxManager interface {
	RunInTx(ctx context.Context, fn func(ctx context.Context, repo AuthRepo) error) error
}

// AuthMailer delivers secret-bearing emails directly from core without touching RabbitMQ.
type AuthMailer interface {
	SendLoginCode(ctx context.Context, toEmail, code string, ttl time.Duration) error
}

// GoogleIdentity contains verified claims from a Google ID token.
type GoogleIdentity struct {
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
}

// GoogleTokenVerifier verifies a raw Google ID token outside any DB transaction.
type GoogleTokenVerifier interface {
	VerifyIDToken(ctx context.Context, idToken string) (GoogleIdentity, error)
}

// TokenService issues signed access tokens and exposes core's public JWKS entries.
type TokenService interface {
	IssueAccessToken(user domain.User) (token string, expiresInSeconds int, err error)
	JWKS() []domain.JWK
}

// RateLimiter checks per-route request throttles (implemented by Redis in production/Compose).
type RateLimiter interface {
	Allow(ctx context.Context, route, subject string, limit int, window time.Duration) (allowed bool, retryAfter time.Duration, err error)
}

// UpdateMeInput carries partial profile edits for PATCH /v1/me.
type UpdateMeInput struct {
	Name     *string
	City     *string
	Language *string
	Phone    *string
}

// AuthConfig tunes token lifetimes, hashing pepper, and login/session rate limits.
type AuthConfig struct {
	SecretPepper          string
	RefreshTTL            time.Duration
	LoginCodeEmailLimit   int
	LoginCodeEmailWindow  time.Duration
	LoginCodeIPRateLimit  int
	LoginCodeIPRateWindow time.Duration
	VerifyEmailLimit      int
	VerifyIPLimit         int
	GoogleIPLimit         int
	RefreshIPLimit        int
	AuthWindow            time.Duration
	Logger                *slog.Logger
}

// AuthUseCase orchestrates core's login codes, Google auth, refresh rotation, and user profiles.
type AuthUseCase struct {
	tx      AuthTxManager
	repo    AuthRepo
	mailer  AuthMailer
	google  GoogleTokenVerifier
	tokens  TokenService
	limiter RateLimiter
	cfg     AuthConfig
	logger  *slog.Logger
	now     func() time.Time
}

// NewAuthUseCase constructs an AuthUseCase with safe defaults for lifetimes and throttles.
func NewAuthUseCase(
	tx AuthTxManager,
	repo AuthRepo,
	mailer AuthMailer,
	google GoogleTokenVerifier,
	tokens TokenService,
	limiter RateLimiter,
	cfg AuthConfig,
) *AuthUseCase {
	if cfg.RefreshTTL <= 0 {
		cfg.RefreshTTL = DefaultRefreshTokenTTL
	}
	if cfg.LoginCodeEmailLimit <= 0 {
		cfg.LoginCodeEmailLimit = 5
	}
	if cfg.LoginCodeEmailWindow <= 0 {
		cfg.LoginCodeEmailWindow = 15 * time.Minute
	}
	if cfg.LoginCodeIPRateLimit <= 0 {
		cfg.LoginCodeIPRateLimit = 20
	}
	if cfg.LoginCodeIPRateWindow <= 0 {
		cfg.LoginCodeIPRateWindow = 15 * time.Minute
	}
	if cfg.VerifyEmailLimit <= 0 {
		cfg.VerifyEmailLimit = 10
	}
	if cfg.VerifyIPLimit <= 0 {
		cfg.VerifyIPLimit = 30
	}
	if cfg.GoogleIPLimit <= 0 {
		cfg.GoogleIPLimit = 30
	}
	if cfg.RefreshIPLimit <= 0 {
		cfg.RefreshIPLimit = 60
	}
	if cfg.AuthWindow <= 0 {
		cfg.AuthWindow = 15 * time.Minute
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &AuthUseCase{
		tx:      tx,
		repo:    repo,
		mailer:  mailer,
		google:  google,
		tokens:  tokens,
		limiter: limiter,
		cfg:     cfg,
		logger:  logger,
		now:     func() time.Time { return time.Now().UTC() },
	}
}

// JWKS returns public verification keys served at GET /.well-known/jwks.json.
func (uc *AuthUseCase) JWKS() []domain.JWK {
	return uc.tokens.JWKS()
}

// RequestLoginCode creates a 6-digit login code in Postgres and emails it after the commit.
// Callers receive an identical response whether or not the email has an account.
func (uc *AuthUseCase) RequestLoginCode(ctx context.Context, rawEmail, clientIP string) (int, error) {
	email, err := domain.NormalizeEmail(rawEmail)
	if err != nil {
		return 0, err
	}

	if err := uc.enforceLoginCodeLimits(ctx, email, clientIP); err != nil {
		return 0, err
	}

	code, err := domain.GenerateSixDigitCode()
	if err != nil {
		return 0, err
	}
	codeID, err := newUUIDv7()
	if err != nil {
		return 0, err
	}

	now := uc.now()
	rec := domain.EmailLoginCode{
		ID:          codeID,
		Email:       email,
		CodeHash:    domain.HashSecret(uc.cfg.SecretPepper, email+":"+code),
		Attempts:    0,
		MaxAttempts: LoginCodeMaxAttempts,
		ExpiresAt:   now.Add(LoginCodeTTL),
		CreatedAt:   now,
	}

	if err := uc.tx.RunInTx(ctx, func(txCtx context.Context, r AuthRepo) error {
		if err := r.InvalidateActiveLoginCodes(txCtx, email, now); err != nil {
			return err
		}
		return r.InsertEmailLoginCode(txCtx, rec)
	}); err != nil {
		return 0, err
	}

	// Send outbound email strictly outside the DB transaction (AGENTS.md §3).
	if uc.mailer != nil {
		sendCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if err := uc.mailer.SendLoginCode(sendCtx, email, code, LoginCodeTTL); err != nil {
			return 0, fmt.Errorf("send login code email: %w", err)
		}
	}

	return int(LoginCodeTTL.Seconds()), nil
}

// VerifyLoginCode exchanges a valid 6-digit email code for a JWT + rotating refresh token.
func (uc *AuthUseCase) VerifyLoginCode(ctx context.Context, correlationID, rawEmail, rawCode, clientIP string) (domain.AuthSession, error) {
	email, err := domain.NormalizeEmail(rawEmail)
	if err != nil {
		return domain.AuthSession{}, err
	}
	if err := uc.enforceVerifyLimits(ctx, email, clientIP); err != nil {
		return domain.AuthSession{}, err
	}
	code, err := domain.ValidateSixDigitCode(rawCode)
	if err != nil {
		return domain.AuthSession{}, err
	}

	var (
		session      domain.AuthSession
		invalidCreds bool
	)

	now := uc.now()
	expectedHash := domain.HashSecret(uc.cfg.SecretPepper, email+":"+code)

	err = uc.tx.RunInTx(ctx, func(txCtx context.Context, r AuthRepo) error {
		locked, lockErr := r.LockLatestActiveLoginCode(txCtx, email)
		if lockErr != nil {
			if errors.Is(lockErr, domain.ErrNotFound) {
				invalidCreds = true
				return nil
			}
			return lockErr
		}
		if !domain.IsLoginCodeUsable(locked, now) {
			invalidCreds = true
			return nil
		}

		if !domain.ConstantTimeHashEqual(locked.CodeHash, expectedHash) {
			// Commit the attempt increment by returning nil from RunInTx, then fail with ErrInvalidCredentials.
			var exhaustedAt *time.Time
			if locked.Attempts+1 >= locked.MaxAttempts {
				exhaustedAt = &now
			}
			if incErr := r.IncrementLoginCodeAttempts(txCtx, locked.ID, exhaustedAt); incErr != nil {
				return incErr
			}
			invalidCreds = true
			return nil
		}

		consumed, consumeErr := r.ConsumeLoginCode(txCtx, locked.ID, now)
		if consumeErr != nil {
			return consumeErr
		}
		if !consumed {
			invalidCreds = true
			return nil
		}

		user, findErr := r.GetUserByEmail(txCtx, email)
		if errors.Is(findErr, domain.ErrNotFound) {
			var createErr error
			user, createErr = uc.createUserWithOutbox(txCtx, r, correlationID, email, "", domain.ProviderEmailCode, email, now)
			if createErr != nil {
				return createErr
			}
		} else if findErr != nil {
			return findErr
		} else {
			identID, idErr := newUUIDv7()
			if idErr != nil {
				return idErr
			}
			if insErr := r.InsertAuthIdentity(txCtx, domain.AuthIdentity{
				ID:              identID,
				UserID:          user.ID,
				Provider:        domain.ProviderEmailCode,
				ProviderSubject: email,
				CreatedAt:       now,
			}); insErr != nil {
				return insErr
			}
		}

		var rtErr error
		session, rtErr = uc.mintSessionTx(txCtx, r, user, "", now)
		return rtErr
	})
	if err != nil {
		return domain.AuthSession{}, err
	}
	if invalidCreds {
		return domain.AuthSession{}, domain.ErrInvalidCredentials
	}

	return uc.signSession(session)
}

// SignInWithGoogle verifies a Google ID token outside Postgres and links/creates the user atomically.
func (uc *AuthUseCase) SignInWithGoogle(ctx context.Context, correlationID, rawIDToken, clientIP string) (domain.AuthSession, error) {
	if err := uc.enforceIPLimit(ctx, "google_signin_ip", clientIP, uc.cfg.GoogleIPLimit, uc.cfg.AuthWindow); err != nil {
		return domain.AuthSession{}, err
	}
	if strings.TrimSpace(rawIDToken) == "" {
		return domain.AuthSession{}, fmt.Errorf("%w: id_token is required", domain.ErrValidation)
	}
	if uc.google == nil {
		return domain.AuthSession{}, domain.ErrInvalidCredentials
	}

	ident, err := uc.google.VerifyIDToken(ctx, rawIDToken)
	if err != nil || !ident.EmailVerified || strings.TrimSpace(ident.Subject) == "" {
		return domain.AuthSession{}, domain.ErrInvalidCredentials
	}
	email, err := domain.NormalizeEmail(ident.Email)
	if err != nil {
		return domain.AuthSession{}, domain.ErrInvalidCredentials
	}

	now := uc.now()
	var session domain.AuthSession

	if err := uc.tx.RunInTx(ctx, func(txCtx context.Context, r AuthRepo) error {
		user, findErr := r.GetUserByIdentity(txCtx, domain.ProviderGoogle, ident.Subject)
		if errors.Is(findErr, domain.ErrNotFound) {
			userByEmail, emailErr := r.GetUserByEmail(txCtx, email)
			if errors.Is(emailErr, domain.ErrNotFound) {
				var createErr error
				user, createErr = uc.createUserWithOutbox(txCtx, r, correlationID, email, strings.TrimSpace(ident.Name), domain.ProviderGoogle, ident.Subject, now)
				if createErr != nil {
					return createErr
				}
			} else if emailErr != nil {
				return emailErr
			} else {
				// Account linking by verified email (API-CONTRACT-DRAFT.md §5).
				user = userByEmail
				idVal, idErr := newUUIDv7()
				if idErr != nil {
					return idErr
				}
				if insErr := r.InsertAuthIdentity(txCtx, domain.AuthIdentity{
					ID:              idVal,
					UserID:          user.ID,
					Provider:        domain.ProviderGoogle,
					ProviderSubject: ident.Subject,
					CreatedAt:       now,
				}); insErr != nil {
					return insErr
				}
			}
		} else if findErr != nil {
			return findErr
		}

		var rtErr error
		session, rtErr = uc.mintSessionTx(txCtx, r, user, "", now)
		return rtErr
	}); err != nil {
		return domain.AuthSession{}, err
	}

	return uc.signSession(session)
}

// RefreshSession rotates a valid refresh token cookie and revokes the entire token family if
// an already-rotated token is presented again (reuse detection).
func (uc *AuthUseCase) RefreshSession(ctx context.Context, rawRefreshToken, clientIP string) (domain.AuthSession, error) {
	if err := uc.enforceIPLimit(ctx, "refresh_ip", clientIP, uc.cfg.RefreshIPLimit, uc.cfg.AuthWindow); err != nil {
		return domain.AuthSession{}, err
	}
	if strings.TrimSpace(rawRefreshToken) == "" {
		return domain.AuthSession{}, domain.ErrInvalidCredentials
	}

	now := uc.now()
	tokenHash := domain.HashSecret(uc.cfg.SecretPepper, rawRefreshToken)

	var (
		session      domain.AuthSession
		invalidCreds bool
	)

	err := uc.tx.RunInTx(ctx, func(txCtx context.Context, r AuthRepo) error {
		locked, lockErr := r.LockRefreshTokenByHash(txCtx, tokenHash)
		if lockErr != nil {
			if errors.Is(lockErr, domain.ErrNotFound) {
				invalidCreds = true
				return nil
			}
			return lockErr
		}

		switch domain.ClassifyRefreshToken(locked, now) {
		case domain.RefreshReused:
			// Commit the family revocation so stolen refresh tokens cannot be used anywhere.
			if revErr := r.RevokeRefreshTokenFamily(txCtx, locked.FamilyID, now); revErr != nil {
				return revErr
			}
			invalidCreds = true
			return nil
		case domain.RefreshRevokedOrExpired:
			invalidCreds = true
			return nil
		}

		rotated, rotErr := r.MarkRefreshTokenRotated(txCtx, locked.ID, now)
		if rotErr != nil {
			return rotErr
		}
		if !rotated {
			invalidCreds = true
			return nil
		}

		user, userErr := r.GetUserByID(txCtx, locked.UserID)
		if userErr != nil {
			return userErr
		}

		var mintErr error
		session, mintErr = uc.mintSessionTx(txCtx, r, user, locked.FamilyID, now)
		return mintErr
	})
	if err != nil {
		return domain.AuthSession{}, err
	}
	if invalidCreds {
		return domain.AuthSession{}, domain.ErrInvalidCredentials
	}

	return uc.signSession(session)
}

// Logout revokes the caller's presented refresh token if it belongs to userID.
func (uc *AuthUseCase) Logout(ctx context.Context, userID, rawRefreshToken string) error {
	if strings.TrimSpace(rawRefreshToken) == "" || strings.TrimSpace(userID) == "" {
		return nil
	}
	tokenHash := domain.HashSecret(uc.cfg.SecretPepper, rawRefreshToken)
	now := uc.now()
	return uc.tx.RunInTx(ctx, func(txCtx context.Context, r AuthRepo) error {
		return r.RevokeRefreshTokenByHash(txCtx, userID, tokenHash, now)
	})
}

// GetMe fetches the authenticated user's profile.
func (uc *AuthUseCase) GetMe(ctx context.Context, userID string) (domain.User, error) {
	return uc.repo.GetUserByID(ctx, userID)
}

// UpdateMe updates mutable user profile fields and writes core.user.updated atomically.
func (uc *AuthUseCase) UpdateMe(ctx context.Context, correlationID, userID string, in UpdateMeInput) (domain.User, error) {
	var updated domain.User
	now := uc.now()

	err := uc.tx.RunInTx(ctx, func(txCtx context.Context, r AuthRepo) error {
		current, err := r.GetUserByID(txCtx, userID)
		if err != nil {
			return err
		}

		name := current.Name
		if in.Name != nil {
			var nErr error
			name, nErr = domain.NormalizeName(*in.Name)
			if nErr != nil {
				return nErr
			}
		}

		city := current.City
		if in.City != nil {
			var cErr error
			city, cErr = domain.NormalizeOptionalField(in.City, 100, "city")
			if cErr != nil {
				return cErr
			}
		}

		language := current.Language
		if in.Language != nil {
			var lErr error
			language, lErr = domain.NormalizeLanguage(*in.Language)
			if lErr != nil {
				return lErr
			}
		}

		phone := current.Phone
		if in.Phone != nil {
			var pErr error
			phone, pErr = domain.NormalizePhone(in.Phone)
			if pErr != nil {
				return pErr
			}
		}

		updated, err = r.UpdateUserProfile(txCtx, userID, name, city, language, phone, now)
		if err != nil {
			return err
		}

		evtID, err := newUUIDv7()
		if err != nil {
			return err
		}
		if correlationID == "" {
			correlationID = evtID
		}

		// Notice email and phone are deliberately excluded from event payloads (API-CONTRACT-DRAFT.md §12).
		payload, err := json.Marshal(struct {
			UserID      string  `json:"user_id"`
			DisplayName string  `json:"display_name"`
			City        *string `json:"city"`
			Language    string  `json:"language"`
			UpdatedAt   string  `json:"updated_at"`
		}{
			UserID:      updated.ID,
			DisplayName: updated.Name,
			City:        updated.City,
			Language:    updated.Language,
			UpdatedAt:   updated.UpdatedAt.UTC().Format(time.RFC3339Nano),
		})
		if err != nil {
			return fmt.Errorf("marshal core.user.updated payload: %w", err)
		}

		return r.SaveOutboxEvent(txCtx, OutboxEvent{
			ID:            evtID,
			EventType:     "core.user.updated",
			SchemaVersion: 1,
			Subject:       "user:" + updated.ID,
			CorrelationID: correlationID,
			Payload:       payload,
		})
	})
	if err != nil {
		return domain.User{}, err
	}
	return updated, nil
}

func (uc *AuthUseCase) createUserWithOutbox(
	ctx context.Context,
	r AuthRepo,
	correlationID string,
	email, name string,
	provider domain.AuthProvider,
	providerSubject string,
	now time.Time,
) (domain.User, error) {
	userID, err := newUUIDv7()
	if err != nil {
		return domain.User{}, err
	}
	identID, err := newUUIDv7()
	if err != nil {
		return domain.User{}, err
	}
	evtID, err := newUUIDv7()
	if err != nil {
		return domain.User{}, err
	}
	if correlationID == "" {
		correlationID = evtID
	}

	created, err := r.InsertUser(ctx, domain.User{
		ID:        userID,
		Email:     email,
		Name:      name,
		Language:  "en",
		CreatedAt: now,
		UpdatedAt: now,
	})
	if err != nil {
		return domain.User{}, err
	}

	if err := r.InsertAuthIdentity(ctx, domain.AuthIdentity{
		ID:              identID,
		UserID:          created.ID,
		Provider:        provider,
		ProviderSubject: providerSubject,
		CreatedAt:       now,
	}); err != nil {
		return domain.User{}, err
	}

	payload, err := json.Marshal(struct {
		UserID      string `json:"user_id"`
		DisplayName string `json:"display_name"`
		Language    string `json:"language"`
		CreatedAt   string `json:"created_at"`
	}{
		UserID:      created.ID,
		DisplayName: created.Name,
		Language:    created.Language,
		CreatedAt:   created.CreatedAt.UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		return domain.User{}, fmt.Errorf("marshal core.user.created payload: %w", err)
	}

	if err := r.SaveOutboxEvent(ctx, OutboxEvent{
		ID:            evtID,
		EventType:     "core.user.created",
		SchemaVersion: 1,
		Subject:       "user:" + created.ID,
		CorrelationID: correlationID,
		Payload:       payload,
	}); err != nil {
		return domain.User{}, err
	}

	return created, nil
}

func (uc *AuthUseCase) mintSessionTx(ctx context.Context, r AuthRepo, user domain.User, familyID string, now time.Time) (domain.AuthSession, error) {
	if familyID == "" {
		var err error
		familyID, err = newUUIDv7()
		if err != nil {
			return domain.AuthSession{}, err
		}
	}
	rtID, err := newUUIDv7()
	if err != nil {
		return domain.AuthSession{}, err
	}
	rawRefresh, err := domain.GenerateOpaqueToken()
	if err != nil {
		return domain.AuthSession{}, err
	}

	refreshExpires := now.Add(uc.cfg.RefreshTTL)
	if err := r.InsertRefreshToken(ctx, domain.RefreshToken{
		ID:        rtID,
		UserID:    user.ID,
		FamilyID:  familyID,
		TokenHash: domain.HashSecret(uc.cfg.SecretPepper, rawRefresh),
		ExpiresAt: refreshExpires,
		CreatedAt: now,
	}); err != nil {
		return domain.AuthSession{}, err
	}

	return domain.AuthSession{
		RefreshToken:     rawRefresh,
		RefreshExpiresAt: refreshExpires,
		User:             user,
	}, nil
}

func (uc *AuthUseCase) signSession(session domain.AuthSession) (domain.AuthSession, error) {
	accessToken, expiresIn, err := uc.tokens.IssueAccessToken(session.User)
	if err != nil {
		return domain.AuthSession{}, fmt.Errorf("issue access token: %w", err)
	}
	session.AccessToken = accessToken
	session.ExpiresInSeconds = expiresIn
	return session, nil
}

func (uc *AuthUseCase) enforceLoginCodeLimits(ctx context.Context, email, clientIP string) error {
	emailHash := domain.HashSecret("login_code_rate_limit", email)
	if err := uc.enforceKeyLimit(ctx, "login_code_email", emailHash, uc.cfg.LoginCodeEmailLimit, uc.cfg.LoginCodeEmailWindow); err != nil {
		return err
	}
	return uc.enforceIPLimit(ctx, "login_code_ip", clientIP, uc.cfg.LoginCodeIPRateLimit, uc.cfg.LoginCodeIPRateWindow)
}

func (uc *AuthUseCase) enforceVerifyLimits(ctx context.Context, email, clientIP string) error {
	emailHash := domain.HashSecret("login_code_verify_rate_limit", email)
	if err := uc.enforceKeyLimit(ctx, "login_verify_email", emailHash, uc.cfg.VerifyEmailLimit, uc.cfg.AuthWindow); err != nil {
		return err
	}
	return uc.enforceIPLimit(ctx, "login_verify_ip", clientIP, uc.cfg.VerifyIPLimit, uc.cfg.AuthWindow)
}

func (uc *AuthUseCase) enforceIPLimit(ctx context.Context, route, clientIP string, limit int, window time.Duration) error {
	ip := strings.TrimSpace(clientIP)
	if ip == "" {
		return nil
	}
	return uc.enforceKeyLimit(ctx, route, ip, limit, window)
}

// enforceKeyLimit checks Redis throttles and fails open on transient Redis outages (logging
// the infrastructure error) so login availability survives a Redis restart while Postgres
// constraints (max_attempts = 5, expires_at) continue enforcing code security.
func (uc *AuthUseCase) enforceKeyLimit(ctx context.Context, route, subject string, limit int, window time.Duration) error {
	if uc.limiter == nil {
		return nil
	}
	allowed, retryAfter, err := uc.limiter.Allow(ctx, route, subject, limit, window)
	if err != nil {
		uc.logger.WarnContext(ctx, "rate limiter unavailable; failing open", slog.String("route", route), slog.Any("error", err))
		return nil
	}
	if !allowed {
		return &domain.RateLimitError{RetryAfter: retryAfter}
	}
	return nil
}

func newUUIDv7() (string, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return "", fmt.Errorf("generate UUIDv7: %w", err)
	}
	return id.String(), nil
}
