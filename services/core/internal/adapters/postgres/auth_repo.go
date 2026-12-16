package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"event-platform/libs/outbox"
	"event-platform/services/core/internal/adapters/postgres/sqlcdb"
	"event-platform/services/core/internal/app"
	"event-platform/services/core/internal/domain"
)

// AuthStore implements app.AuthTxManager and app.AuthRepo using sqlc over pgx/v5.
type AuthStore struct {
	pool *pgxpool.Pool
	q    *sqlcdb.Queries
}

// NewAuthStore constructs an AuthStore backed by pool.
func NewAuthStore(pool *pgxpool.Pool) *AuthStore {
	return &AuthStore{
		pool: pool,
		q:    sqlcdb.New(pool),
	}
}

// RunInTx executes fn inside a single PostgreSQL transaction, rolling back on error or panic.
func (s *AuthStore) RunInTx(ctx context.Context, fn func(ctx context.Context, repo app.AuthRepo) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin auth tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	txRepo := &authTxRepo{
		tx: tx,
		q:  sqlcdb.New(tx),
	}
	if err := fn(ctx, txRepo); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit auth tx: %w", err)
	}
	return nil
}

// Non-tx methods delegate to authTxRepo with nil tx so read-only calls stay terse.

func (s *AuthStore) GetUserByID(ctx context.Context, id string) (domain.User, error) {
	return (&authTxRepo{q: s.q}).GetUserByID(ctx, id)
}

func (s *AuthStore) GetUserByEmail(ctx context.Context, email string) (domain.User, error) {
	return (&authTxRepo{q: s.q}).GetUserByEmail(ctx, email)
}

func (s *AuthStore) GetUserByIdentity(ctx context.Context, provider domain.AuthProvider, subject string) (domain.User, error) {
	return (&authTxRepo{q: s.q}).GetUserByIdentity(ctx, provider, subject)
}

func (s *AuthStore) InsertUser(ctx context.Context, user domain.User) (domain.User, error) {
	return (&authTxRepo{q: s.q}).InsertUser(ctx, user)
}

func (s *AuthStore) UpdateUserProfile(ctx context.Context, userID, name string, city *string, language string, phone *string, updatedAt time.Time) (domain.User, error) {
	return (&authTxRepo{q: s.q}).UpdateUserProfile(ctx, userID, name, city, language, phone, updatedAt)
}

func (s *AuthStore) InsertAuthIdentity(ctx context.Context, id domain.AuthIdentity) error {
	return (&authTxRepo{q: s.q}).InsertAuthIdentity(ctx, id)
}

func (s *AuthStore) InvalidateActiveLoginCodes(ctx context.Context, email string, now time.Time) error {
	return (&authTxRepo{q: s.q}).InvalidateActiveLoginCodes(ctx, email, now)
}

func (s *AuthStore) InsertEmailLoginCode(ctx context.Context, code domain.EmailLoginCode) error {
	return (&authTxRepo{q: s.q}).InsertEmailLoginCode(ctx, code)
}

func (s *AuthStore) LockLatestActiveLoginCode(ctx context.Context, email string) (domain.EmailLoginCode, error) {
	return (&authTxRepo{q: s.q}).LockLatestActiveLoginCode(ctx, email)
}

func (s *AuthStore) IncrementLoginCodeAttempts(ctx context.Context, codeID string, exhaustedAt *time.Time) error {
	return (&authTxRepo{q: s.q}).IncrementLoginCodeAttempts(ctx, codeID, exhaustedAt)
}

func (s *AuthStore) ConsumeLoginCode(ctx context.Context, codeID string, now time.Time) (bool, error) {
	return (&authTxRepo{q: s.q}).ConsumeLoginCode(ctx, codeID, now)
}

func (s *AuthStore) InsertRefreshToken(ctx context.Context, rt domain.RefreshToken) error {
	return (&authTxRepo{q: s.q}).InsertRefreshToken(ctx, rt)
}

func (s *AuthStore) LockRefreshTokenByHash(ctx context.Context, tokenHash string) (domain.RefreshToken, error) {
	return (&authTxRepo{q: s.q}).LockRefreshTokenByHash(ctx, tokenHash)
}

func (s *AuthStore) MarkRefreshTokenRotated(ctx context.Context, tokenID string, now time.Time) (bool, error) {
	return (&authTxRepo{q: s.q}).MarkRefreshTokenRotated(ctx, tokenID, now)
}

func (s *AuthStore) RevokeRefreshTokenFamily(ctx context.Context, familyID string, now time.Time) error {
	return (&authTxRepo{q: s.q}).RevokeRefreshTokenFamily(ctx, familyID, now)
}

func (s *AuthStore) RevokeRefreshTokenByHash(ctx context.Context, userID, tokenHash string, now time.Time) error {
	return (&authTxRepo{q: s.q}).RevokeRefreshTokenByHash(ctx, userID, tokenHash, now)
}

func (s *AuthStore) SaveOutboxEvent(ctx context.Context, evt app.OutboxEvent) error {
	return outbox.Insert(ctx, s.pool, outbox.Record{
		ID:            evt.ID,
		EventType:     evt.EventType,
		SchemaVersion: evt.SchemaVersion,
		Subject:       evt.Subject,
		CorrelationID: evt.CorrelationID,
		Payload:       evt.Payload,
	})
}

type authTxRepo struct {
	tx pgx.Tx
	q  *sqlcdb.Queries
}

func (r *authTxRepo) GetUserByID(ctx context.Context, id string) (domain.User, error) {
	uid, err := toPGUUID(id)
	if err != nil {
		return domain.User{}, fmt.Errorf("%w: invalid user id", domain.ErrNotFound)
	}
	row, err := r.q.GetUserByID(ctx, uid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.User{}, domain.ErrNotFound
		}
		return domain.User{}, err
	}
	return mapUser(row), nil
}

func (r *authTxRepo) GetUserByEmail(ctx context.Context, email string) (domain.User, error) {
	row, err := r.q.GetUserByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.User{}, domain.ErrNotFound
		}
		return domain.User{}, err
	}
	return mapUser(row), nil
}

func (r *authTxRepo) GetUserByIdentity(ctx context.Context, provider domain.AuthProvider, subject string) (domain.User, error) {
	row, err := r.q.GetUserByIdentity(ctx, sqlcdb.GetUserByIdentityParams{
		Provider:        string(provider),
		ProviderSubject: subject,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.User{}, domain.ErrNotFound
		}
		return domain.User{}, err
	}
	return mapUser(row), nil
}

func (r *authTxRepo) InsertUser(ctx context.Context, user domain.User) (domain.User, error) {
	uid, err := toPGUUID(user.ID)
	if err != nil {
		return domain.User{}, err
	}
	row, err := r.q.InsertUser(ctx, sqlcdb.InsertUserParams{
		ID:        uid,
		Email:     user.Email,
		Name:      user.Name,
		City:      toPGText(user.City),
		Language:  user.Language,
		Phone:     toPGText(user.Phone),
		IsAdmin:   user.IsAdmin,
		CreatedAt: toPGTime(user.CreatedAt),
		UpdatedAt: toPGTime(user.UpdatedAt),
	})
	if err != nil {
		return domain.User{}, err
	}
	return mapUser(row), nil
}

func (r *authTxRepo) UpdateUserProfile(ctx context.Context, userID, name string, city *string, language string, phone *string, updatedAt time.Time) (domain.User, error) {
	uid, err := toPGUUID(userID)
	if err != nil {
		return domain.User{}, domain.ErrNotFound
	}
	row, err := r.q.UpdateUserProfile(ctx, sqlcdb.UpdateUserProfileParams{
		ID:        uid,
		Name:      name,
		City:      toPGText(city),
		Language:  language,
		Phone:     toPGText(phone),
		UpdatedAt: toPGTime(updatedAt),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.User{}, domain.ErrNotFound
		}
		return domain.User{}, err
	}
	return mapUser(row), nil
}

func (r *authTxRepo) InsertAuthIdentity(ctx context.Context, id domain.AuthIdentity) error {
	identUUID, err := toPGUUID(id.ID)
	if err != nil {
		return err
	}
	userUUID, err := toPGUUID(id.UserID)
	if err != nil {
		return err
	}
	return r.q.InsertAuthIdentity(ctx, sqlcdb.InsertAuthIdentityParams{
		ID:              identUUID,
		UserID:          userUUID,
		Provider:        string(id.Provider),
		ProviderSubject: id.ProviderSubject,
		CreatedAt:       toPGTime(id.CreatedAt),
	})
}

func (r *authTxRepo) InvalidateActiveLoginCodes(ctx context.Context, email string, now time.Time) error {
	return r.q.InvalidateActiveLoginCodesForEmail(ctx, sqlcdb.InvalidateActiveLoginCodesForEmailParams{
		Email:      email,
		ConsumedAt: toPGTime(now),
	})
}

func (r *authTxRepo) InsertEmailLoginCode(ctx context.Context, code domain.EmailLoginCode) error {
	cid, err := toPGUUID(code.ID)
	if err != nil {
		return err
	}
	return r.q.InsertEmailLoginCode(ctx, sqlcdb.InsertEmailLoginCodeParams{
		ID:          cid,
		Email:       code.Email,
		CodeHash:    code.CodeHash,
		MaxAttempts: int32(code.MaxAttempts),
		ExpiresAt:   toPGTime(code.ExpiresAt),
		CreatedAt:   toPGTime(code.CreatedAt),
	})
}

func (r *authTxRepo) LockLatestActiveLoginCode(ctx context.Context, email string) (domain.EmailLoginCode, error) {
	row, err := r.q.LockLatestActiveLoginCodeForUpdate(ctx, email)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.EmailLoginCode{}, domain.ErrNotFound
		}
		return domain.EmailLoginCode{}, err
	}
	return domain.EmailLoginCode{
		ID:          fromPGUUID(row.ID),
		Email:       row.Email,
		CodeHash:    row.CodeHash,
		Attempts:    int(row.Attempts),
		MaxAttempts: int(row.MaxAttempts),
		ExpiresAt:   row.ExpiresAt.Time.UTC(),
		ConsumedAt:  fromPGTimePtr(row.ConsumedAt),
		CreatedAt:   row.CreatedAt.Time.UTC(),
	}, nil
}

func (r *authTxRepo) IncrementLoginCodeAttempts(ctx context.Context, codeID string, exhaustedAt *time.Time) error {
	cid, err := toPGUUID(codeID)
	if err != nil {
		return err
	}
	return r.q.IncrementLoginCodeAttempts(ctx, sqlcdb.IncrementLoginCodeAttemptsParams{
		ID:         cid,
		ConsumedAt: toPGTimePtr(exhaustedAt),
	})
}

func (r *authTxRepo) ConsumeLoginCode(ctx context.Context, codeID string, now time.Time) (bool, error) {
	cid, err := toPGUUID(codeID)
	if err != nil {
		return false, err
	}
	rows, err := r.q.ConsumeLoginCode(ctx, sqlcdb.ConsumeLoginCodeParams{
		ID:         cid,
		ConsumedAt: toPGTime(now),
	})
	return rows == 1, err
}

func (r *authTxRepo) InsertRefreshToken(ctx context.Context, rt domain.RefreshToken) error {
	rtID, err := toPGUUID(rt.ID)
	if err != nil {
		return err
	}
	userID, err := toPGUUID(rt.UserID)
	if err != nil {
		return err
	}
	familyID, err := toPGUUID(rt.FamilyID)
	if err != nil {
		return err
	}
	return r.q.InsertRefreshToken(ctx, sqlcdb.InsertRefreshTokenParams{
		ID:        rtID,
		UserID:    userID,
		FamilyID:  familyID,
		TokenHash: rt.TokenHash,
		ExpiresAt: toPGTime(rt.ExpiresAt),
		CreatedAt: toPGTime(rt.CreatedAt),
	})
}

func (r *authTxRepo) LockRefreshTokenByHash(ctx context.Context, tokenHash string) (domain.RefreshToken, error) {
	row, err := r.q.LockRefreshTokenByHashForUpdate(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.RefreshToken{}, domain.ErrNotFound
		}
		return domain.RefreshToken{}, err
	}
	return domain.RefreshToken{
		ID:        fromPGUUID(row.ID),
		UserID:    fromPGUUID(row.UserID),
		FamilyID:  fromPGUUID(row.FamilyID),
		TokenHash: row.TokenHash,
		ExpiresAt: row.ExpiresAt.Time.UTC(),
		RotatedAt: fromPGTimePtr(row.RotatedAt),
		RevokedAt: fromPGTimePtr(row.RevokedAt),
		CreatedAt: row.CreatedAt.Time.UTC(),
	}, nil
}

func (r *authTxRepo) MarkRefreshTokenRotated(ctx context.Context, tokenID string, now time.Time) (bool, error) {
	tid, err := toPGUUID(tokenID)
	if err != nil {
		return false, err
	}
	rows, err := r.q.MarkRefreshTokenRotated(ctx, sqlcdb.MarkRefreshTokenRotatedParams{
		ID:        tid,
		RotatedAt: toPGTime(now),
	})
	return rows == 1, err
}

func (r *authTxRepo) RevokeRefreshTokenFamily(ctx context.Context, familyID string, now time.Time) error {
	fid, err := toPGUUID(familyID)
	if err != nil {
		return err
	}
	return r.q.RevokeRefreshTokenFamily(ctx, sqlcdb.RevokeRefreshTokenFamilyParams{
		FamilyID:  fid,
		RevokedAt: toPGTime(now),
	})
}

func (r *authTxRepo) RevokeRefreshTokenByHash(ctx context.Context, userID, tokenHash string, now time.Time) error {
	uid, err := toPGUUID(userID)
	if err != nil {
		return domain.ErrNotFound
	}
	return r.q.RevokeRefreshTokenByHash(ctx, sqlcdb.RevokeRefreshTokenByHashParams{
		TokenHash: tokenHash,
		UserID:    uid,
		RevokedAt: toPGTime(now),
	})
}

func (r *authTxRepo) SaveOutboxEvent(ctx context.Context, evt app.OutboxEvent) error {
	return outbox.Insert(ctx, r.tx, outbox.Record{
		ID:            evt.ID,
		EventType:     evt.EventType,
		SchemaVersion: evt.SchemaVersion,
		Subject:       evt.Subject,
		CorrelationID: evt.CorrelationID,
		Payload:       evt.Payload,
	})
}

func mapUser(row sqlcdb.User) domain.User {
	return domain.User{
		ID:        fromPGUUID(row.ID),
		Email:     row.Email,
		Name:      row.Name,
		City:      fromPGText(row.City),
		Language:  row.Language,
		Phone:     fromPGText(row.Phone),
		IsAdmin:   row.IsAdmin,
		CreatedAt: row.CreatedAt.Time.UTC(),
		UpdatedAt: row.UpdatedAt.Time.UTC(),
	}
}

func toPGUUID(s string) (pgtype.UUID, error) {
	u, err := uuid.Parse(s)
	if err != nil {
		return pgtype.UUID{}, fmt.Errorf("parse uuid %q: %w", s, err)
	}
	return pgtype.UUID{Bytes: u, Valid: true}, nil
}

func fromPGUUID(u pgtype.UUID) string {
	return uuid.UUID(u.Bytes).String()
}

func toPGText(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
}

func fromPGText(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	val := t.String
	return &val
}

func toPGTime(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t.UTC(), Valid: true}
}

func toPGTimePtr(t *time.Time) pgtype.Timestamptz {
	if t == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: t.UTC(), Valid: true}
}

func fromPGTimePtr(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	val := t.Time.UTC()
	return &val
}
