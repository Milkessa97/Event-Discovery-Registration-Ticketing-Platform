// Package postgres implements ticketing's PostgreSQL repositories for read models and catalog configuration.
package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"event-platform/services/ticketing/internal/adapters/postgres/sqlcdb"
	"event-platform/services/ticketing/internal/app"
	"event-platform/services/ticketing/internal/domain"
)

// Store implements ticketing's Postgres persistence and transaction management.
type Store struct {
	pool *pgxpool.Pool
	q    *sqlcdb.Queries
}

// NewStore constructs a Store backed by pool.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{
		pool: pool,
		q:    sqlcdb.New(pool),
	}
}

// NewReadModelTxRepo binds ReadModelRepo to an active inbox transaction so inbox_messages and
// read-model upserts commit atomically (R10).
func NewReadModelTxRepo(tx pgx.Tx) app.ReadModelRepo {
	return &txRepo{tx: tx, q: sqlcdb.New(tx)}
}

// RunInTx executes fn inside a single PostgreSQL transaction.
func (s *Store) RunInTx(ctx context.Context, fn func(ctx context.Context, repo app.CatalogRepo) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin ticketing tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	r := &txRepo{tx: tx, q: sqlcdb.New(tx)}
	if err := fn(ctx, r); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit ticketing tx: %w", err)
	}
	return nil
}

func (s *Store) nonTx() *txRepo {
	return &txRepo{q: s.q}
}

func (s *Store) GetOrganizationRMByID(ctx context.Context, orgID string) (domain.OrganizationRM, error) {
	return s.nonTx().GetOrganizationRMByID(ctx, orgID)
}

func (s *Store) GetOrganizationMemberRM(ctx context.Context, orgID, userID string) (domain.OrganizationMemberRM, error) {
	return s.nonTx().GetOrganizationMemberRM(ctx, orgID, userID)
}

func (s *Store) GetEventRMByID(ctx context.Context, eventID string) (domain.EventRM, error) {
	return s.nonTx().GetEventRMByID(ctx, eventID)
}

func (s *Store) ListTicketTypesByEvent(ctx context.Context, eventID string) ([]domain.TicketType, error) {
	return s.nonTx().ListTicketTypesByEvent(ctx, eventID)
}

func (s *Store) GetTicketTypeByIDForUpdate(ctx context.Context, ticketTypeID string) (domain.TicketType, error) {
	return s.nonTx().GetTicketTypeByIDForUpdate(ctx, ticketTypeID)
}

func (s *Store) InsertTicketType(ctx context.Context, tt domain.TicketType) (domain.TicketType, error) {
	return s.nonTx().InsertTicketType(ctx, tt)
}

func (s *Store) UpdateTicketType(ctx context.Context, tt domain.TicketType) (domain.TicketType, error) {
	return s.nonTx().UpdateTicketType(ctx, tt)
}

func (s *Store) DeleteTicketTypeIfUnused(ctx context.Context, ticketTypeID string) (bool, error) {
	return s.nonTx().DeleteTicketTypeIfUnused(ctx, ticketTypeID)
}

func (s *Store) GetRegistrationSettings(ctx context.Context, eventID string) (domain.RegistrationSettings, error) {
	return s.nonTx().GetRegistrationSettings(ctx, eventID)
}

func (s *Store) UpsertRegistrationSettings(ctx context.Context, settings domain.RegistrationSettings) (domain.RegistrationSettings, error) {
	return s.nonTx().UpsertRegistrationSettings(ctx, settings)
}

func (s *Store) ListRegistrationQuestions(ctx context.Context, eventID string) ([]domain.RegistrationQuestion, error) {
	return s.nonTx().ListRegistrationQuestions(ctx, eventID)
}

func (s *Store) ReplaceRegistrationQuestions(ctx context.Context, eventID string, questions []domain.RegistrationQuestion) ([]domain.RegistrationQuestion, error) {
	return s.nonTx().ReplaceRegistrationQuestions(ctx, eventID, questions)
}

type txRepo struct {
	tx pgx.Tx
	q  *sqlcdb.Queries
}

func (r *txRepo) UpsertOrganizationRM(ctx context.Context, org domain.OrganizationRM) error {
	oid, err := toPGUUID(org.OrganizationID)
	if err != nil {
		return err
	}
	return r.q.UpsertOrganizationRM(ctx, sqlcdb.UpsertOrganizationRMParams{
		OrganizationID: oid,
		Slug:           org.Slug,
		Name:           org.Name,
		Verified:       org.Verified,
		UpdatedAt:      toPGTime(org.UpdatedAt),
	})
}

func (r *txRepo) GetOrganizationRMByID(ctx context.Context, orgID string) (domain.OrganizationRM, error) {
	oid, err := toPGUUID(orgID)
	if err != nil {
		return domain.OrganizationRM{}, domain.ErrNotFound
	}
	row, err := r.q.GetOrganizationRMByID(ctx, oid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.OrganizationRM{}, domain.ErrNotFound
		}
		return domain.OrganizationRM{}, err
	}
	return domain.OrganizationRM{
		OrganizationID: fromPGUUID(row.OrganizationID),
		Slug:           row.Slug,
		Name:           row.Name,
		Verified:       row.Verified,
		UpdatedAt:      row.UpdatedAt.Time.UTC(),
	}, nil
}

func (r *txRepo) UpsertOrganizationMemberRM(ctx context.Context, member domain.OrganizationMemberRM) error {
	oid, err := toPGUUID(member.OrganizationID)
	if err != nil {
		return err
	}
	uid, err := toPGUUID(member.UserID)
	if err != nil {
		return err
	}
	return r.q.UpsertOrganizationMemberRM(ctx, sqlcdb.UpsertOrganizationMemberRMParams{
		OrganizationID: oid,
		UserID:         uid,
		Role:           string(member.Role),
		UpdatedAt:      toPGTime(member.UpdatedAt),
	})
}

func (r *txRepo) DeleteOrganizationMemberRM(ctx context.Context, orgID, userID string, updatedAt time.Time) error {
	oid, err := toPGUUID(orgID)
	if err != nil {
		return err
	}
	uid, err := toPGUUID(userID)
	if err != nil {
		return err
	}
	return r.q.DeleteOrganizationMemberRM(ctx, sqlcdb.DeleteOrganizationMemberRMParams{
		OrganizationID: oid,
		UserID:         uid,
		UpdatedAt:      toPGTime(updatedAt),
	})
}

func (r *txRepo) GetOrganizationMemberRM(ctx context.Context, orgID, userID string) (domain.OrganizationMemberRM, error) {
	oid, err := toPGUUID(orgID)
	if err != nil {
		return domain.OrganizationMemberRM{}, domain.ErrNotFound
	}
	uid, err := toPGUUID(userID)
	if err != nil {
		return domain.OrganizationMemberRM{}, domain.ErrNotFound
	}
	row, err := r.q.GetOrganizationMemberRM(ctx, sqlcdb.GetOrganizationMemberRMParams{
		OrganizationID: oid,
		UserID:         uid,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.OrganizationMemberRM{}, domain.ErrNotFound
		}
		return domain.OrganizationMemberRM{}, err
	}
	return domain.OrganizationMemberRM{
		OrganizationID: fromPGUUID(row.OrganizationID),
		UserID:         fromPGUUID(row.UserID),
		Role:           domain.OrgRole(row.Role),
		UpdatedAt:      row.UpdatedAt.Time.UTC(),
	}, nil
}

func (r *txRepo) UpsertEventRM(ctx context.Context, ev domain.EventRM) error {
	eid, err := toPGUUID(ev.EventID)
	if err != nil {
		return err
	}
	oid, err := toPGUUID(ev.OrganizationID)
	if err != nil {
		return err
	}
	return r.q.UpsertEventRM(ctx, sqlcdb.UpsertEventRMParams{
		EventID:        eid,
		OrganizationID: oid,
		Slug:           ev.Slug,
		Title:          ev.Title,
		Status:         string(ev.Status),
		StartsAt:       toPGTime(ev.StartsAt),
		EndsAt:         toPGTime(ev.EndsAt),
		Timezone:       ev.Timezone,
		UpdatedAt:      toPGTime(ev.UpdatedAt),
	})
}

func (r *txRepo) UpsertEventRMStatus(ctx context.Context, eventID, orgID, slug, title string, status domain.EventStatus, startsAt, updatedAt time.Time) error {
	eid, err := toPGUUID(eventID)
	if err != nil {
		return err
	}
	oid, err := toPGUUID(orgID)
	if err != nil {
		return err
	}
	return r.q.UpsertEventRMStatus(ctx, sqlcdb.UpsertEventRMStatusParams{
		EventID:        eid,
		OrganizationID: oid,
		Slug:           slug,
		Title:          title,
		Status:         string(status),
		StartsAt:       toPGTime(startsAt),
		UpdatedAt:      toPGTime(updatedAt),
	})
}

func (r *txRepo) GetEventRMByID(ctx context.Context, eventID string) (domain.EventRM, error) {
	eid, err := toPGUUID(eventID)
	if err != nil {
		return domain.EventRM{}, domain.ErrNotFound
	}
	row, err := r.q.GetEventRMByID(ctx, eid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.EventRM{}, domain.ErrNotFound
		}
		return domain.EventRM{}, err
	}
	return domain.EventRM{
		EventID:        fromPGUUID(row.EventID),
		OrganizationID: fromPGUUID(row.OrganizationID),
		Slug:           row.Slug,
		Title:          row.Title,
		Status:         domain.EventStatus(row.Status),
		StartsAt:       row.StartsAt.Time.UTC(),
		EndsAt:         row.EndsAt.Time.UTC(),
		Timezone:       row.Timezone,
		UpdatedAt:      row.UpdatedAt.Time.UTC(),
	}, nil
}

func (r *txRepo) UpsertUserRM(ctx context.Context, u domain.UserRM) error {
	uid, err := toPGUUID(u.UserID)
	if err != nil {
		return err
	}
	return r.q.UpsertUserRM(ctx, sqlcdb.UpsertUserRMParams{
		UserID:      uid,
		DisplayName: u.DisplayName,
		UpdatedAt:   toPGTime(u.UpdatedAt),
	})
}

func (r *txRepo) ListTicketTypesByEvent(ctx context.Context, eventID string) ([]domain.TicketType, error) {
	eid, err := toPGUUID(eventID)
	if err != nil {
		return nil, domain.ErrNotFound
	}
	rows, err := r.q.ListTicketTypesByEvent(ctx, eid)
	if err != nil {
		return nil, err
	}
	out := make([]domain.TicketType, 0, len(rows))
	for _, row := range rows {
		out = append(out, mapTicketType(row))
	}
	return out, nil
}

func (r *txRepo) GetTicketTypeByIDForUpdate(ctx context.Context, ticketTypeID string) (domain.TicketType, error) {
	tid, err := toPGUUID(ticketTypeID)
	if err != nil {
		return domain.TicketType{}, domain.ErrNotFound
	}
	row, err := r.q.GetTicketTypeByIDForUpdate(ctx, tid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.TicketType{}, domain.ErrNotFound
		}
		return domain.TicketType{}, err
	}
	return mapTicketType(row), nil
}

func (r *txRepo) InsertTicketType(ctx context.Context, tt domain.TicketType) (domain.TicketType, error) {
	id, err := toPGUUID(tt.ID)
	if err != nil {
		return domain.TicketType{}, err
	}
	eid, err := toPGUUID(tt.EventID)
	if err != nil {
		return domain.TicketType{}, err
	}
	row, err := r.q.InsertTicketType(ctx, sqlcdb.InsertTicketTypeParams{
		ID:               id,
		EventID:          eid,
		Name:             tt.Name,
		Description:      tt.Description,
		PriceAmountMinor: tt.Price.AmountMinor,
		Currency:         tt.Price.Currency,
		Capacity:         toPGInt4Ptr(tt.Capacity),
		SalesStartAt:     toPGTimePtr(tt.SalesStart),
		SalesEndAt:       toPGTimePtr(tt.SalesEnd),
		Position:         tt.Position,
		CreatedAt:        toPGTime(tt.CreatedAt),
		UpdatedAt:        toPGTime(tt.UpdatedAt),
	})
	if err != nil {
		return domain.TicketType{}, mapPGError(err)
	}
	return mapTicketType(row), nil
}

func (r *txRepo) UpdateTicketType(ctx context.Context, tt domain.TicketType) (domain.TicketType, error) {
	id, err := toPGUUID(tt.ID)
	if err != nil {
		return domain.TicketType{}, domain.ErrNotFound
	}
	row, err := r.q.UpdateTicketType(ctx, sqlcdb.UpdateTicketTypeParams{
		ID:               id,
		Name:             tt.Name,
		Description:      tt.Description,
		PriceAmountMinor: tt.Price.AmountMinor,
		Currency:         tt.Price.Currency,
		Capacity:         toPGInt4Ptr(tt.Capacity),
		SalesStartAt:     toPGTimePtr(tt.SalesStart),
		SalesEndAt:       toPGTimePtr(tt.SalesEnd),
		Position:         tt.Position,
		UpdatedAt:        toPGTime(tt.UpdatedAt),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.TicketType{}, &domain.ConflictError{
				Code:    "capacity_below_committed",
				Message: "capacity cannot be lower than already sold and held tickets",
			}
		}
		return domain.TicketType{}, mapPGError(err)
	}
	return mapTicketType(row), nil
}

func (r *txRepo) DeleteTicketTypeIfUnused(ctx context.Context, ticketTypeID string) (bool, error) {
	id, err := toPGUUID(ticketTypeID)
	if err != nil {
		return false, domain.ErrNotFound
	}
	n, err := r.q.DeleteTicketTypeIfUnused(ctx, id)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return false, &domain.ConflictError{
				Code:    "ticket_type_in_use",
				Message: "ticket type is referenced by existing registrations",
			}
		}
		return false, mapPGError(err)
	}
	return n > 0, nil
}

func (r *txRepo) GetRegistrationSettings(ctx context.Context, eventID string) (domain.RegistrationSettings, error) {
	eid, err := toPGUUID(eventID)
	if err != nil {
		return domain.RegistrationSettings{}, domain.ErrNotFound
	}
	row, err := r.q.GetRegistrationSettings(ctx, eid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.RegistrationSettings{}, domain.ErrNotFound
		}
		return domain.RegistrationSettings{}, err
	}
	return domain.RegistrationSettings{
		EventID:         fromPGUUID(row.EventID),
		Mode:            domain.RegistrationMode(row.Mode),
		EventCapacity:   fromPGInt4Ptr(row.EventCapacity),
		WaitlistEnabled: row.WaitlistEnabled,
		UpdatedAt:       row.UpdatedAt.Time.UTC(),
	}, nil
}

func (r *txRepo) UpsertRegistrationSettings(ctx context.Context, s domain.RegistrationSettings) (domain.RegistrationSettings, error) {
	eid, err := toPGUUID(s.EventID)
	if err != nil {
		return domain.RegistrationSettings{}, domain.ErrNotFound
	}
	row, err := r.q.UpsertRegistrationSettings(ctx, sqlcdb.UpsertRegistrationSettingsParams{
		EventID:         eid,
		Mode:            string(s.Mode),
		EventCapacity:   toPGInt4Ptr(s.EventCapacity),
		WaitlistEnabled: s.WaitlistEnabled,
		CreatedAt:       toPGTime(s.UpdatedAt),
		UpdatedAt:       toPGTime(s.UpdatedAt),
	})
	if err != nil {
		return domain.RegistrationSettings{}, mapPGError(err)
	}
	return domain.RegistrationSettings{
		EventID:         fromPGUUID(row.EventID),
		Mode:            domain.RegistrationMode(row.Mode),
		EventCapacity:   fromPGInt4Ptr(row.EventCapacity),
		WaitlistEnabled: row.WaitlistEnabled,
		UpdatedAt:       row.UpdatedAt.Time.UTC(),
	}, nil
}

func (r *txRepo) ListRegistrationQuestions(ctx context.Context, eventID string) ([]domain.RegistrationQuestion, error) {
	eid, err := toPGUUID(eventID)
	if err != nil {
		return nil, domain.ErrNotFound
	}
	rows, err := r.q.ListRegistrationQuestions(ctx, eid)
	if err != nil {
		return nil, err
	}
	out := make([]domain.RegistrationQuestion, 0, len(rows))
	for _, row := range rows {
		out = append(out, mapQuestion(row))
	}
	return out, nil
}

func (r *txRepo) ReplaceRegistrationQuestions(ctx context.Context, eventID string, questions []domain.RegistrationQuestion) ([]domain.RegistrationQuestion, error) {
	eid, err := toPGUUID(eventID)
	if err != nil {
		return nil, domain.ErrNotFound
	}
	if err := r.q.DeleteRegistrationQuestionsByEvent(ctx, eid); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return nil, &domain.ConflictError{
				Code:    "questions_in_use",
				Message: "registration questions cannot be replaced after answers have been submitted",
			}
		}
		return nil, mapPGError(err)
	}
	out := make([]domain.RegistrationQuestion, 0, len(questions))
	for _, q := range questions {
		qid, err := toPGUUID(q.ID)
		if err != nil {
			return nil, err
		}
		var optsJSON []byte
		if len(q.Options) > 0 {
			optsJSON, err = json.Marshal(q.Options)
			if err != nil {
				return nil, fmt.Errorf("marshal question options: %w", err)
			}
		}
		row, err := r.q.InsertRegistrationQuestion(ctx, sqlcdb.InsertRegistrationQuestionParams{
			ID:           qid,
			EventID:      eid,
			Position:     q.Position,
			Label:        q.Label,
			QuestionType: string(q.QuestionType),
			Required:     q.Required,
			Options:      optsJSON,
			CreatedAt:    toPGTime(q.CreatedAt),
			UpdatedAt:    toPGTime(q.UpdatedAt),
		})
		if err != nil {
			return nil, mapPGError(err)
		}
		out = append(out, mapQuestion(row))
	}
	return out, nil
}

func mapTicketType(row sqlcdb.TicketType) domain.TicketType {
	return domain.TicketType{
		ID:          fromPGUUID(row.ID),
		EventID:     fromPGUUID(row.EventID),
		Name:        row.Name,
		Description: row.Description,
		Price: domain.Money{
			AmountMinor: row.PriceAmountMinor,
			Currency:    row.Currency,
		},
		Capacity:   fromPGInt4Ptr(row.Capacity),
		SoldCount:  row.SoldCount,
		HeldCount:  row.HeldCount,
		SalesStart: fromPGTimePtr(row.SalesStartAt),
		SalesEnd:   fromPGTimePtr(row.SalesEndAt),
		Position:   row.Position,
		CreatedAt:  row.CreatedAt.Time.UTC(),
		UpdatedAt:  row.UpdatedAt.Time.UTC(),
	}
}

func mapQuestion(row sqlcdb.RegistrationQuestion) domain.RegistrationQuestion {
	var opts []string
	if len(row.Options) > 0 {
		_ = json.Unmarshal(row.Options, &opts)
	}
	return domain.RegistrationQuestion{
		ID:           fromPGUUID(row.ID),
		EventID:      fromPGUUID(row.EventID),
		Position:     row.Position,
		Label:        row.Label,
		QuestionType: domain.QuestionType(row.QuestionType),
		Required:     row.Required,
		Options:      opts,
		CreatedAt:    row.CreatedAt.Time.UTC(),
		UpdatedAt:    row.UpdatedAt.Time.UTC(),
	}
}

func mapPGError(err error) error {
	if err == nil {
		return nil
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23514":
			if pgErr.ConstraintName == "ck_ticket_types_capacity" {
				return &domain.ConflictError{
					Code:    "capacity_conflict",
					Message: "capacity invariant violated (sold + held <= capacity)",
				}
			}
			return fmt.Errorf("%w: input violates a validation constraint", domain.ErrValidation)
		case "23505":
			if pgErr.ConstraintName == "uq_registrations_active_user_event" {
				return &domain.ConflictError{
					Code:    "already_registered",
					Message: "you already have an active registration for this event",
				}
			}
			return &domain.ConflictError{Code: "conflict", Message: "duplicate resource"}
		case "23503":
			return &domain.ConflictError{Code: "conflict", Message: "operation violates a resource reference constraint"}
		}
	}
	return err
}

func toPGUUID(s string) (pgtype.UUID, error) {
	u, err := uuid.Parse(s)
	if err != nil {
		return pgtype.UUID{}, fmt.Errorf("invalid uuid %q: %w", s, err)
	}
	return pgtype.UUID{Bytes: [16]byte(u), Valid: true}, nil
}

func fromPGUUID(u pgtype.UUID) string {
	if !u.Valid {
		return ""
	}
	return uuid.UUID(u.Bytes).String()
}

func toPGInt4Ptr(v *int32) pgtype.Int4 {
	if v == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: *v, Valid: true}
}

func fromPGInt4Ptr(v pgtype.Int4) *int32 {
	if !v.Valid {
		return nil
	}
	x := v.Int32
	return &x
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
	u := t.Time.UTC()
	return &u
}
