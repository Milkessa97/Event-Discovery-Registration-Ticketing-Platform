package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"event-platform/libs/outbox"
	"event-platform/services/core/internal/adapters/postgres/sqlcdb"
	"event-platform/services/core/internal/app"
	"event-platform/services/core/internal/domain"
)

// OrgStore implements app.OrgTxManager and app.OrgRepo using sqlc over pgx/v5.
type OrgStore struct {
	pool *pgxpool.Pool
	q    *sqlcdb.Queries
}

// NewOrgStore constructs an OrgStore backed by pool.
func NewOrgStore(pool *pgxpool.Pool) *OrgStore {
	return &OrgStore{
		pool: pool,
		q:    sqlcdb.New(pool),
	}
}

// RunInTx executes fn inside one PostgreSQL transaction, rolling back on any error.
func (s *OrgStore) RunInTx(ctx context.Context, fn func(ctx context.Context, repo app.OrgRepo) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin org tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	txRepo := &orgTxRepo{
		tx: tx,
		q:  sqlcdb.New(tx),
	}
	if err := fn(ctx, txRepo); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit org tx: %w", err)
	}
	return nil
}

func (s *OrgStore) GetUserByID(ctx context.Context, id string) (domain.User, error) {
	return (&authTxRepo{q: s.q}).GetUserByID(ctx, id)
}

func (s *OrgStore) GetUserByEmail(ctx context.Context, email string) (domain.User, error) {
	return (&authTxRepo{q: s.q}).GetUserByEmail(ctx, email)
}

func (s *OrgStore) InsertOrganization(ctx context.Context, org domain.Organization) (domain.Organization, error) {
	return (&orgTxRepo{q: s.q}).InsertOrganization(ctx, org)
}

func (s *OrgStore) GetOrganizationByID(ctx context.Context, id string) (domain.Organization, error) {
	return (&orgTxRepo{q: s.q}).GetOrganizationByID(ctx, id)
}

func (s *OrgStore) GetOrganizationByIDForUpdate(ctx context.Context, id string) (domain.Organization, error) {
	return (&orgTxRepo{q: s.q}).GetOrganizationByIDForUpdate(ctx, id)
}

func (s *OrgStore) GetOrganizationBySlug(ctx context.Context, slug string) (domain.Organization, error) {
	return (&orgTxRepo{q: s.q}).GetOrganizationBySlug(ctx, slug)
}

func (s *OrgStore) UpdateOrganization(ctx context.Context, orgID, slug, name, description string, logoURL *string, updatedAt time.Time) (domain.Organization, error) {
	return (&orgTxRepo{q: s.q}).UpdateOrganization(ctx, orgID, slug, name, description, logoURL, updatedAt)
}

func (s *OrgStore) CountOrganizationFollowers(ctx context.Context, orgID string) (int64, error) {
	return (&orgTxRepo{q: s.q}).CountOrganizationFollowers(ctx, orgID)
}

func (s *OrgStore) CountOrganizationUpcomingPublishedEvents(ctx context.Context, orgID string, now time.Time) (int64, error) {
	return (&orgTxRepo{q: s.q}).CountOrganizationUpcomingPublishedEvents(ctx, orgID, now)
}

func (s *OrgStore) GetOrganizationFeaturedEvent(ctx context.Context, orgID string, now time.Time) (*domain.EventSummary, error) {
	return (&orgTxRepo{q: s.q}).GetOrganizationFeaturedEvent(ctx, orgID, now)
}

func (s *OrgStore) IsUserFollowingOrganization(ctx context.Context, userID, orgID string) (bool, error) {
	return (&orgTxRepo{q: s.q}).IsUserFollowingOrganization(ctx, userID, orgID)
}

func (s *OrgStore) InsertOrganizationMember(ctx context.Context, m domain.OrganizationMember) error {
	return (&orgTxRepo{q: s.q}).InsertOrganizationMember(ctx, m)
}

func (s *OrgStore) GetOrganizationMember(ctx context.Context, orgID, userID string) (domain.OrganizationMember, error) {
	return (&orgTxRepo{q: s.q}).GetOrganizationMember(ctx, orgID, userID)
}

func (s *OrgStore) ListMyOrganizations(ctx context.Context, userID, afterID string, limit int) ([]domain.MyOrganization, error) {
	return (&orgTxRepo{q: s.q}).ListMyOrganizations(ctx, userID, afterID, limit)
}

func (s *OrgStore) ListOrganizationMembers(ctx context.Context, orgID string) ([]domain.MemberDetails, error) {
	return (&orgTxRepo{q: s.q}).ListOrganizationMembers(ctx, orgID)
}

func (s *OrgStore) CountOrganizationOwners(ctx context.Context, orgID string) (int64, error) {
	return (&orgTxRepo{q: s.q}).CountOrganizationOwners(ctx, orgID)
}

func (s *OrgStore) DeleteOrganizationMember(ctx context.Context, orgID, userID string) (bool, error) {
	return (&orgTxRepo{q: s.q}).DeleteOrganizationMember(ctx, orgID, userID)
}

func (s *OrgStore) InsertOrganizationInvitation(ctx context.Context, inv domain.OrganizationInvitation) (domain.OrganizationInvitation, error) {
	return (&orgTxRepo{q: s.q}).InsertOrganizationInvitation(ctx, inv)
}

func (s *OrgStore) ListPendingOrganizationInvitations(ctx context.Context, orgID string, now time.Time) ([]domain.OrganizationInvitation, error) {
	return (&orgTxRepo{q: s.q}).ListPendingOrganizationInvitations(ctx, orgID, now)
}

func (s *OrgStore) RevokeOrganizationInvitation(ctx context.Context, invitationID, orgID string, now time.Time) (bool, error) {
	return (&orgTxRepo{q: s.q}).RevokeOrganizationInvitation(ctx, invitationID, orgID, now)
}

func (s *OrgStore) RevokeExpiredInvitationsForEmail(ctx context.Context, orgID, email string, now time.Time) error {
	return (&orgTxRepo{q: s.q}).RevokeExpiredInvitationsForEmail(ctx, orgID, email, now)
}

func (s *OrgStore) GetInvitationPreviewByTokenHash(ctx context.Context, tokenHash string, now time.Time) (domain.InvitationPreview, error) {
	return (&orgTxRepo{q: s.q}).GetInvitationPreviewByTokenHash(ctx, tokenHash, now)
}

func (s *OrgStore) LockInvitationByTokenHash(ctx context.Context, tokenHash string) (domain.OrganizationInvitation, error) {
	return (&orgTxRepo{q: s.q}).LockInvitationByTokenHash(ctx, tokenHash)
}

func (s *OrgStore) MarkInvitationAccepted(ctx context.Context, invitationID string, now time.Time) (bool, error) {
	return (&orgTxRepo{q: s.q}).MarkInvitationAccepted(ctx, invitationID, now)
}

func (s *OrgStore) InsertOrganizationFollow(ctx context.Context, userID, orgID string, now time.Time) (bool, error) {
	return (&orgTxRepo{q: s.q}).InsertOrganizationFollow(ctx, userID, orgID, now)
}

func (s *OrgStore) DeleteOrganizationFollow(ctx context.Context, userID, orgID string) (bool, error) {
	return (&orgTxRepo{q: s.q}).DeleteOrganizationFollow(ctx, userID, orgID)
}

func (s *OrgStore) ListMyFollowingOrganizations(ctx context.Context, userID, afterID string, limit int) ([]domain.FollowedOrganization, error) {
	return (&orgTxRepo{q: s.q}).ListMyFollowingOrganizations(ctx, userID, afterID, limit)
}

func (s *OrgStore) SaveOutboxEvent(ctx context.Context, evt app.OutboxEvent) error {
	return outbox.Insert(ctx, s.pool, outbox.Record{
		ID:            evt.ID,
		EventType:     evt.EventType,
		SchemaVersion: evt.SchemaVersion,
		Subject:       evt.Subject,
		CorrelationID: evt.CorrelationID,
		Payload:       evt.Payload,
	})
}

type orgTxRepo struct {
	tx pgx.Tx
	q  *sqlcdb.Queries
}

func (r *orgTxRepo) GetUserByID(ctx context.Context, id string) (domain.User, error) {
	return (&authTxRepo{q: r.q}).GetUserByID(ctx, id)
}

func (r *orgTxRepo) GetUserByEmail(ctx context.Context, email string) (domain.User, error) {
	return (&authTxRepo{q: r.q}).GetUserByEmail(ctx, email)
}

func (r *orgTxRepo) InsertOrganization(ctx context.Context, org domain.Organization) (domain.Organization, error) {
	oid, err := toPGUUID(org.ID)
	if err != nil {
		return domain.Organization{}, err
	}
	cb, err := toPGUUID(org.CreatedBy)
	if err != nil {
		return domain.Organization{}, err
	}
	row, err := r.q.InsertOrganization(ctx, sqlcdb.InsertOrganizationParams{
		ID:          oid,
		Slug:        org.Slug,
		Name:        org.Name,
		Description: org.Description,
		LogoUrl:     toPGText(org.LogoURL),
		Verified:    org.Verified,
		CreatedBy:   cb,
		CreatedAt:   toPGTime(org.CreatedAt),
		UpdatedAt:   toPGTime(org.UpdatedAt),
	})
	if err != nil {
		return domain.Organization{}, mapPGOrgError(err)
	}
	return mapOrg(row), nil
}

func (r *orgTxRepo) GetOrganizationByID(ctx context.Context, id string) (domain.Organization, error) {
	oid, err := toPGUUID(id)
	if err != nil {
		return domain.Organization{}, domain.ErrNotFound
	}
	row, err := r.q.GetOrganizationByID(ctx, oid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Organization{}, domain.ErrNotFound
		}
		return domain.Organization{}, err
	}
	return mapOrg(row), nil
}

func (r *orgTxRepo) GetOrganizationByIDForUpdate(ctx context.Context, id string) (domain.Organization, error) {
	oid, err := toPGUUID(id)
	if err != nil {
		return domain.Organization{}, domain.ErrNotFound
	}
	row, err := r.q.GetOrganizationByIDForUpdate(ctx, oid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Organization{}, domain.ErrNotFound
		}
		return domain.Organization{}, err
	}
	return mapOrg(row), nil
}

func (r *orgTxRepo) GetOrganizationBySlug(ctx context.Context, slug string) (domain.Organization, error) {
	row, err := r.q.GetOrganizationBySlug(ctx, slug)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Organization{}, domain.ErrNotFound
		}
		return domain.Organization{}, err
	}
	return mapOrg(row), nil
}

func (r *orgTxRepo) UpdateOrganization(ctx context.Context, orgID, slug, name, description string, logoURL *string, updatedAt time.Time) (domain.Organization, error) {
	oid, err := toPGUUID(orgID)
	if err != nil {
		return domain.Organization{}, domain.ErrNotFound
	}
	row, err := r.q.UpdateOrganization(ctx, sqlcdb.UpdateOrganizationParams{
		ID:          oid,
		Slug:        slug,
		Name:        name,
		Description: description,
		LogoUrl:     toPGText(logoURL),
		UpdatedAt:   toPGTime(updatedAt),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Organization{}, domain.ErrNotFound
		}
		return domain.Organization{}, mapPGOrgError(err)
	}
	return mapOrg(row), nil
}

func (r *orgTxRepo) CountOrganizationFollowers(ctx context.Context, orgID string) (int64, error) {
	oid, err := toPGUUID(orgID)
	if err != nil {
		return 0, domain.ErrNotFound
	}
	return r.q.CountOrganizationFollowers(ctx, oid)
}

func (r *orgTxRepo) CountOrganizationUpcomingPublishedEvents(ctx context.Context, orgID string, now time.Time) (int64, error) {
	oid, err := toPGUUID(orgID)
	if err != nil {
		return 0, domain.ErrNotFound
	}
	return r.q.CountOrganizationUpcomingPublishedEvents(ctx, sqlcdb.CountOrganizationUpcomingPublishedEventsParams{
		OrganizationID: oid,
		EndsAt:         toPGTime(now),
	})
}

func (r *orgTxRepo) GetOrganizationFeaturedEvent(ctx context.Context, orgID string, now time.Time) (*domain.EventSummary, error) {
	oid, err := toPGUUID(orgID)
	if err != nil {
		return nil, domain.ErrNotFound
	}
	row, err := r.q.GetOrganizationFeaturedEvent(ctx, sqlcdb.GetOrganizationFeaturedEventParams{
		OrganizationID: oid,
		EndsAt:         toPGTime(now),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	summary := mapSummaryFields(
		row.ID, row.OrganizationID, row.Slug, row.Title, row.Status,
		row.StartsAt, row.EndsAt, row.Timezone, row.City, row.Format,
		row.CoverImage, row.OrgSlug, row.OrgName, row.OrgLogoUrl, row.OrgVerified,
	)
	return &summary, nil
}

func (r *orgTxRepo) IsUserFollowingOrganization(ctx context.Context, userID, orgID string) (bool, error) {
	uid, err := toPGUUID(userID)
	if err != nil {
		return false, nil
	}
	oid, err := toPGUUID(orgID)
	if err != nil {
		return false, nil
	}
	return r.q.IsUserFollowingOrganization(ctx, sqlcdb.IsUserFollowingOrganizationParams{
		UserID:         uid,
		OrganizationID: oid,
	})
}

func (r *orgTxRepo) InsertOrganizationMember(ctx context.Context, m domain.OrganizationMember) error {
	oid, err := toPGUUID(m.OrganizationID)
	if err != nil {
		return err
	}
	uid, err := toPGUUID(m.UserID)
	if err != nil {
		return err
	}
	err = r.q.InsertOrganizationMember(ctx, sqlcdb.InsertOrganizationMemberParams{
		OrganizationID: oid,
		UserID:         uid,
		Role:           string(m.Role),
		CreatedAt:      toPGTime(m.CreatedAt),
		UpdatedAt:      toPGTime(m.UpdatedAt),
	})
	return mapPGOrgError(err)
}

func (r *orgTxRepo) GetOrganizationMember(ctx context.Context, orgID, userID string) (domain.OrganizationMember, error) {
	oid, err := toPGUUID(orgID)
	if err != nil {
		return domain.OrganizationMember{}, domain.ErrNotFound
	}
	uid, err := toPGUUID(userID)
	if err != nil {
		return domain.OrganizationMember{}, domain.ErrNotFound
	}
	row, err := r.q.GetOrganizationMember(ctx, sqlcdb.GetOrganizationMemberParams{
		OrganizationID: oid,
		UserID:         uid,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.OrganizationMember{}, domain.ErrNotFound
		}
		return domain.OrganizationMember{}, err
	}
	return domain.OrganizationMember{
		OrganizationID: fromPGUUID(row.OrganizationID),
		UserID:         fromPGUUID(row.UserID),
		Role:           domain.OrgRole(row.Role),
		CreatedAt:      row.CreatedAt.Time.UTC(),
		UpdatedAt:      row.UpdatedAt.Time.UTC(),
	}, nil
}

func (r *orgTxRepo) ListMyOrganizations(ctx context.Context, userID, afterID string, limit int) ([]domain.MyOrganization, error) {
	uid, err := toPGUUID(userID)
	if err != nil {
		return nil, err
	}
	after, err := toOptionalPGUUID(afterID)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ListMyOrganizations(ctx, sqlcdb.ListMyOrganizationsParams{
		UserID:  uid,
		AfterID: after,
		Limit:   int32(limit),
	})
	if err != nil {
		return nil, err
	}
	out := make([]domain.MyOrganization, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.MyOrganization{
			Organization: domain.Organization{
				ID:          fromPGUUID(row.ID),
				Slug:        row.Slug,
				Name:        row.Name,
				Description: row.Description,
				LogoURL:     fromPGText(row.LogoUrl),
				Verified:    row.Verified,
				CreatedAt:   row.CreatedAt.Time.UTC(),
				UpdatedAt:   row.UpdatedAt.Time.UTC(),
			},
			Role: domain.OrgRole(row.Role),
		})
	}
	return out, nil
}

func (r *orgTxRepo) ListOrganizationMembers(ctx context.Context, orgID string) ([]domain.MemberDetails, error) {
	oid, err := toPGUUID(orgID)
	if err != nil {
		return nil, domain.ErrNotFound
	}
	rows, err := r.q.ListOrganizationMembers(ctx, oid)
	if err != nil {
		return nil, err
	}
	out := make([]domain.MemberDetails, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.MemberDetails{
			UserID:    fromPGUUID(row.UserID),
			Email:     row.Email,
			Name:      row.Name,
			Role:      domain.OrgRole(row.Role),
			CreatedAt: row.CreatedAt.Time.UTC(),
		})
	}
	return out, nil
}

func (r *orgTxRepo) CountOrganizationOwners(ctx context.Context, orgID string) (int64, error) {
	oid, err := toPGUUID(orgID)
	if err != nil {
		return 0, domain.ErrNotFound
	}
	return r.q.CountOrganizationOwners(ctx, oid)
}

func (r *orgTxRepo) DeleteOrganizationMember(ctx context.Context, orgID, userID string) (bool, error) {
	oid, err := toPGUUID(orgID)
	if err != nil {
		return false, domain.ErrNotFound
	}
	uid, err := toPGUUID(userID)
	if err != nil {
		return false, domain.ErrNotFound
	}
	rows, err := r.q.DeleteOrganizationMember(ctx, sqlcdb.DeleteOrganizationMemberParams{
		OrganizationID: oid,
		UserID:         uid,
	})
	return rows == 1, err
}

func (r *orgTxRepo) InsertOrganizationInvitation(ctx context.Context, inv domain.OrganizationInvitation) (domain.OrganizationInvitation, error) {
	iid, err := toPGUUID(inv.ID)
	if err != nil {
		return domain.OrganizationInvitation{}, err
	}
	oid, err := toPGUUID(inv.OrganizationID)
	if err != nil {
		return domain.OrganizationInvitation{}, err
	}
	byID, err := toPGUUID(inv.InvitedBy)
	if err != nil {
		return domain.OrganizationInvitation{}, err
	}
	row, err := r.q.InsertOrganizationInvitation(ctx, sqlcdb.InsertOrganizationInvitationParams{
		ID:             iid,
		OrganizationID: oid,
		Email:          inv.Email,
		Role:           string(inv.Role),
		TokenHash:      inv.TokenHash,
		InvitedBy:      byID,
		ExpiresAt:      toPGTime(inv.ExpiresAt),
		CreatedAt:      toPGTime(inv.CreatedAt),
	})
	if err != nil {
		return domain.OrganizationInvitation{}, mapPGOrgError(err)
	}
	return mapInvitation(row), nil
}

func (r *orgTxRepo) ListPendingOrganizationInvitations(ctx context.Context, orgID string, now time.Time) ([]domain.OrganizationInvitation, error) {
	oid, err := toPGUUID(orgID)
	if err != nil {
		return nil, domain.ErrNotFound
	}
	rows, err := r.q.ListPendingOrganizationInvitations(ctx, sqlcdb.ListPendingOrganizationInvitationsParams{
		OrganizationID: oid,
		ExpiresAt:      toPGTime(now),
	})
	if err != nil {
		return nil, err
	}
	out := make([]domain.OrganizationInvitation, 0, len(rows))
	for _, row := range rows {
		out = append(out, mapInvitation(row))
	}
	return out, nil
}

func (r *orgTxRepo) RevokeOrganizationInvitation(ctx context.Context, invitationID, orgID string, now time.Time) (bool, error) {
	iid, err := toPGUUID(invitationID)
	if err != nil {
		return false, domain.ErrNotFound
	}
	oid, err := toPGUUID(orgID)
	if err != nil {
		return false, domain.ErrNotFound
	}
	rows, err := r.q.RevokeOrganizationInvitation(ctx, sqlcdb.RevokeOrganizationInvitationParams{
		ID:             iid,
		OrganizationID: oid,
		RevokedAt:      toPGTime(now),
	})
	return rows == 1, err
}

func (r *orgTxRepo) RevokeExpiredInvitationsForEmail(ctx context.Context, orgID, email string, now time.Time) error {
	oid, err := toPGUUID(orgID)
	if err != nil {
		return domain.ErrNotFound
	}
	return r.q.RevokeExpiredOrganizationInvitationsForEmail(ctx, sqlcdb.RevokeExpiredOrganizationInvitationsForEmailParams{
		OrganizationID: oid,
		Email:          email,
		RevokedAt:      toPGTime(now),
	})
}

func (r *orgTxRepo) GetInvitationPreviewByTokenHash(ctx context.Context, tokenHash string, now time.Time) (domain.InvitationPreview, error) {
	row, err := r.q.GetInvitationPreviewByTokenHash(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.InvitationPreview{}, domain.ErrNotFound
		}
		return domain.InvitationPreview{}, err
	}
	exp := row.ExpiresAt.Time.UTC()
	return domain.InvitationPreview{
		ID: fromPGUUID(row.ID),
		Organization: domain.Organization{
			ID:       fromPGUUID(row.OrganizationID),
			Slug:     row.OrgSlug,
			Name:     row.OrgName,
			LogoURL:  fromPGText(row.OrgLogoUrl),
			Verified: row.OrgVerified,
		},
		Role:      domain.OrgRole(row.Role),
		Status:    domain.ClassifyInvitationStatus(exp, fromPGTimePtr(row.AcceptedAt), fromPGTimePtr(row.RevokedAt), now),
		ExpiresAt: exp,
	}, nil
}

func (r *orgTxRepo) LockInvitationByTokenHash(ctx context.Context, tokenHash string) (domain.OrganizationInvitation, error) {
	row, err := r.q.LockInvitationByTokenHashForUpdate(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.OrganizationInvitation{}, domain.ErrNotFound
		}
		return domain.OrganizationInvitation{}, err
	}
	return mapInvitation(row), nil
}

func (r *orgTxRepo) MarkInvitationAccepted(ctx context.Context, invitationID string, now time.Time) (bool, error) {
	iid, err := toPGUUID(invitationID)
	if err != nil {
		return false, err
	}
	rows, err := r.q.MarkInvitationAccepted(ctx, sqlcdb.MarkInvitationAcceptedParams{
		ID:         iid,
		AcceptedAt: toPGTime(now),
	})
	return rows == 1, err
}

func (r *orgTxRepo) InsertOrganizationFollow(ctx context.Context, userID, orgID string, now time.Time) (bool, error) {
	uid, err := toPGUUID(userID)
	if err != nil {
		return false, err
	}
	oid, err := toPGUUID(orgID)
	if err != nil {
		return false, domain.ErrNotFound
	}
	rows, err := r.q.InsertOrganizationFollow(ctx, sqlcdb.InsertOrganizationFollowParams{
		UserID:         uid,
		OrganizationID: oid,
		CreatedAt:      toPGTime(now),
	})
	return rows == 1, err
}

func (r *orgTxRepo) DeleteOrganizationFollow(ctx context.Context, userID, orgID string) (bool, error) {
	uid, err := toPGUUID(userID)
	if err != nil {
		return false, err
	}
	oid, err := toPGUUID(orgID)
	if err != nil {
		return false, domain.ErrNotFound
	}
	rows, err := r.q.DeleteOrganizationFollow(ctx, sqlcdb.DeleteOrganizationFollowParams{
		UserID:         uid,
		OrganizationID: oid,
	})
	return rows == 1, err
}

func (r *orgTxRepo) ListMyFollowingOrganizations(ctx context.Context, userID, afterID string, limit int) ([]domain.FollowedOrganization, error) {
	uid, err := toPGUUID(userID)
	if err != nil {
		return nil, err
	}
	after, err := toOptionalPGUUID(afterID)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ListMyFollowingOrganizations(ctx, sqlcdb.ListMyFollowingOrganizationsParams{
		UserID:  uid,
		AfterID: after,
		Limit:   int32(limit),
	})
	if err != nil {
		return nil, err
	}
	out := make([]domain.FollowedOrganization, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.FollowedOrganization{
			Organization: domain.Organization{
				ID:          fromPGUUID(row.ID),
				Slug:        row.Slug,
				Name:        row.Name,
				Description: row.Description,
				LogoURL:     fromPGText(row.LogoUrl),
				Verified:    row.Verified,
			},
			FollowerCount: row.FollowerCount,
			FollowedAt:    row.FollowedAt.Time.UTC(),
		})
	}
	return out, nil
}

func (r *orgTxRepo) SaveOutboxEvent(ctx context.Context, evt app.OutboxEvent) error {
	return outbox.Insert(ctx, r.tx, outbox.Record{
		ID:            evt.ID,
		EventType:     evt.EventType,
		SchemaVersion: evt.SchemaVersion,
		Subject:       evt.Subject,
		CorrelationID: evt.CorrelationID,
		Payload:       evt.Payload,
	})
}

func mapOrg(row sqlcdb.Organization) domain.Organization {
	return domain.Organization{
		ID:          fromPGUUID(row.ID),
		Slug:        row.Slug,
		Name:        row.Name,
		Description: row.Description,
		LogoURL:     fromPGText(row.LogoUrl),
		Verified:    row.Verified,
		CreatedBy:   fromPGUUID(row.CreatedBy),
		CreatedAt:   row.CreatedAt.Time.UTC(),
		UpdatedAt:   row.UpdatedAt.Time.UTC(),
	}
}

func mapInvitation(row sqlcdb.OrganizationInvitation) domain.OrganizationInvitation {
	return domain.OrganizationInvitation{
		ID:             fromPGUUID(row.ID),
		OrganizationID: fromPGUUID(row.OrganizationID),
		Email:          row.Email,
		Role:           domain.OrgRole(row.Role),
		TokenHash:      row.TokenHash,
		InvitedBy:      fromPGUUID(row.InvitedBy),
		ExpiresAt:      row.ExpiresAt.Time.UTC(),
		AcceptedAt:     fromPGTimePtr(row.AcceptedAt),
		RevokedAt:      fromPGTimePtr(row.RevokedAt),
		CreatedAt:      row.CreatedAt.Time.UTC(),
	}
}

func toOptionalPGUUID(s string) (pgtype.UUID, error) {
	if s == "" {
		return pgtype.UUID{}, nil
	}
	return toPGUUID(s)
}

func mapPGOrgError(err error) error {
	if err == nil {
		return nil
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		switch pgErr.ConstraintName {
		case "uq_organizations_slug":
			return &domain.ConflictError{Code: "slug_taken", Message: "organization slug is already taken"}
		case "uq_organization_invitations_pending_email":
			return &domain.ConflictError{Code: "invitation_already_pending", Message: "a pending invitation already exists for this email"}
		case "pk_organization_members":
			return &domain.ConflictError{Code: "already_member", Message: "user is already a member of this organization"}
		default:
			return &domain.ConflictError{Code: "conflict", Message: "duplicate resource"}
		}
	}
	return err
}

func mapSummaryFields(
	id, orgID pgtype.UUID,
	slug, title, status string,
	startsAt, endsAt pgtype.Timestamptz,
	timezone, city, format string,
	coverJSON []byte,
	orgSlug, orgName string,
	orgLogoURL pgtype.Text,
	orgVerified bool,
) domain.EventSummary {
	return domain.EventSummary{
		ID:           fromPGUUID(id),
		Slug:         slug,
		Title:        title,
		Status:       domain.EventStatus(status),
		StartsAt:     startsAt.Time.UTC(),
		EndsAt:       endsAt.Time.UTC(),
		Timezone:     timezone,
		City:         city,
		Format:       domain.EventFormat(format),
		CoverImage:   unmarshalCoverImage(coverJSON),
		PriceSummary: domain.PriceSummary{IsFree: true},
		Organization: domain.Organization{
			ID:       fromPGUUID(orgID),
			Slug:     orgSlug,
			Name:     orgName,
			LogoURL:  fromPGText(orgLogoURL),
			Verified: orgVerified,
		},
	}
}

func marshalCoverImage(img *domain.CoverImage) ([]byte, error) {
	if img == nil {
		return nil, nil
	}
	return json.Marshal(img)
}

func unmarshalCoverImage(raw []byte) *domain.CoverImage {
	if len(raw) == 0 {
		return nil
	}
	var img domain.CoverImage
	if err := json.Unmarshal(raw, &img); err != nil {
		return nil
	}
	return &img
}
