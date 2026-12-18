package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"encoding/json"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"event-platform/libs/idempotency"
	"event-platform/libs/outbox"
	"event-platform/services/ticketing/internal/adapters/postgres/sqlcdb"
	"event-platform/services/ticketing/internal/app"
	"event-platform/services/ticketing/internal/domain"
)

// RunRegistrationTx executes fn inside a single PostgreSQL transaction spanning
// idempotency keys, inventory updates, registrations, tickets, and outbox rows.
func (s *Store) RunRegistrationTx(ctx context.Context, fn func(ctx context.Context, repo app.RegistrationRepo) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin registration tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	r := &txRepo{tx: tx, q: sqlcdb.New(tx)}
	if err := fn(ctx, r); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit registration tx: %w", err)
	}
	return nil
}

func (s *Store) LockEventRMForUpdate(ctx context.Context, eventID string) (domain.EventRM, error) {
	return s.nonTx().LockEventRMForUpdate(ctx, eventID)
}

func (s *Store) GetUserDisplayNameRM(ctx context.Context, userID string) (string, error) {
	return s.nonTx().GetUserDisplayNameRM(ctx, userID)
}

func (s *Store) SumEventCommittedSeats(ctx context.Context, eventID string) (int64, error) {
	return s.nonTx().SumEventCommittedSeats(ctx, eventID)
}

func (s *Store) ReserveTicketTypeSeat(ctx context.Context, ticketTypeID, eventID string, now time.Time) (domain.TicketType, error) {
	return s.nonTx().ReserveTicketTypeSeat(ctx, ticketTypeID, eventID, now)
}

func (s *Store) ReleaseTicketTypeSeat(ctx context.Context, ticketTypeID string, now time.Time) (bool, error) {
	return s.nonTx().ReleaseTicketTypeSeat(ctx, ticketTypeID, now)
}

func (s *Store) InsertRegistration(ctx context.Context, reg domain.Registration) (domain.Registration, error) {
	return s.nonTx().InsertRegistration(ctx, reg)
}

func (s *Store) GetRegistrationByID(ctx context.Context, regID string) (domain.Registration, error) {
	return s.nonTx().GetRegistrationByID(ctx, regID)
}

func (s *Store) GetRegistrationByIDForUpdate(ctx context.Context, regID string) (domain.Registration, error) {
	return s.nonTx().GetRegistrationByIDForUpdate(ctx, regID)
}

func (s *Store) UpdateRegistrationDecision(ctx context.Context, regID string, status domain.RegistrationStatus, decidedBy string, decidedAt time.Time) (domain.Registration, error) {
	return s.nonTx().UpdateRegistrationDecision(ctx, regID, status, decidedBy, decidedAt)
}

func (s *Store) CancelRegistration(ctx context.Context, regID string, cancelledAt time.Time) (domain.Registration, error) {
	return s.nonTx().CancelRegistration(ctx, regID, cancelledAt)
}

func (s *Store) InsertRegistrationAnswers(ctx context.Context, answers []domain.RegistrationAnswer) error {
	return s.nonTx().InsertRegistrationAnswers(ctx, answers)
}

func (s *Store) ListRegistrationAnswersByRegistrationID(ctx context.Context, regID string) ([]domain.RegistrationAnswer, error) {
	return s.nonTx().ListRegistrationAnswersByRegistrationID(ctx, regID)
}

func (s *Store) ListRegistrationAnswersByRegistrationIDs(ctx context.Context, regIDs []string) (map[string][]domain.RegistrationAnswer, error) {
	return s.nonTx().ListRegistrationAnswersByRegistrationIDs(ctx, regIDs)
}

func (s *Store) ListMyRegistrations(ctx context.Context, userID string, eventID *string, afterTime *time.Time, afterID string, limit int) ([]domain.Registration, error) {
	return s.nonTx().ListMyRegistrations(ctx, userID, eventID, afterTime, afterID, limit)
}

func (s *Store) ListEventRegistrations(ctx context.Context, eventID string, status *domain.RegistrationStatus, ticketTypeID *string, afterTime *time.Time, afterID string, limit int) ([]domain.Registration, error) {
	return s.nonTx().ListEventRegistrations(ctx, eventID, status, ticketTypeID, afterTime, afterID, limit)
}

func (s *Store) ListEventRegistrationsForExport(ctx context.Context, eventID string, status *domain.RegistrationStatus, ticketTypeID *string) ([]domain.ExportRegistrationRow, error) {
	return s.nonTx().ListEventRegistrationsForExport(ctx, eventID, status, ticketTypeID)
}

func (s *Store) InsertTicket(ctx context.Context, ticket domain.Ticket) (domain.Ticket, error) {
	return s.nonTx().InsertTicket(ctx, ticket)
}

func (s *Store) GetTicketByID(ctx context.Context, ticketID string) (domain.Ticket, error) {
	return s.nonTx().GetTicketByID(ctx, ticketID)
}

func (s *Store) ListTicketsByRegistrationIDs(ctx context.Context, regIDs []string) (map[string]domain.Ticket, error) {
	return s.nonTx().ListTicketsByRegistrationIDs(ctx, regIDs)
}

func (s *Store) GetTicketByRegistrationIDForUpdate(ctx context.Context, regID string) (domain.Ticket, error) {
	return s.nonTx().GetTicketByRegistrationIDForUpdate(ctx, regID)
}

func (s *Store) CancelTicketByRegistrationID(ctx context.Context, regID string, cancelledAt time.Time) (bool, error) {
	return s.nonTx().CancelTicketByRegistrationID(ctx, regID, cancelledAt)
}

func (s *Store) ListMyTickets(ctx context.Context, userID string, afterTime *time.Time, afterID string, limit int) ([]domain.Ticket, error) {
	return s.nonTx().ListMyTickets(ctx, userID, afterTime, afterID, limit)
}

func (s *Store) BeginIdempotency(ctx context.Context, scope, key, operation, requestHash string) (app.IdempotencyClaim, error) {
	return s.nonTx().BeginIdempotency(ctx, scope, key, operation, requestHash)
}

func (s *Store) CompleteIdempotency(ctx context.Context, scope, key string, status int, body json.RawMessage) error {
	return s.nonTx().CompleteIdempotency(ctx, scope, key, status, body)
}

func (s *Store) InsertOutbox(ctx context.Context, msg app.OutboxMessage) error {
	return s.nonTx().InsertOutbox(ctx, msg)
}

func (r *txRepo) LockEventRMForUpdate(ctx context.Context, eventID string) (domain.EventRM, error) {
	eid, err := toPGUUID(eventID)
	if err != nil {
		return domain.EventRM{}, domain.ErrNotFound
	}
	row, err := r.q.LockEventRMForUpdate(ctx, eid)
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

func (r *txRepo) GetUserDisplayNameRM(ctx context.Context, userID string) (string, error) {
	uid, err := toPGUUID(userID)
	if err != nil {
		return "", nil
	}
	row, err := r.q.GetUserDisplayNameRM(ctx, uid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", nil
		}
		return "", err
	}
	return row.DisplayName, nil
}

func (r *txRepo) SumEventCommittedSeats(ctx context.Context, eventID string) (int64, error) {
	eid, err := toPGUUID(eventID)
	if err != nil {
		return 0, domain.ErrNotFound
	}
	return r.q.SumEventCommittedSeats(ctx, eid)
}

func (r *txRepo) ReserveTicketTypeSeat(ctx context.Context, ticketTypeID, eventID string, now time.Time) (domain.TicketType, error) {
	tid, err := toPGUUID(ticketTypeID)
	if err != nil {
		return domain.TicketType{}, domain.ErrNotFound
	}
	eid, err := toPGUUID(eventID)
	if err != nil {
		return domain.TicketType{}, domain.ErrNotFound
	}
	row, err := r.q.ReserveTicketTypeSeat(ctx, sqlcdb.ReserveTicketTypeSeatParams{
		ID:        tid,
		UpdatedAt: toPGTime(now),
		EventID:   eid,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.TicketType{}, &domain.ConflictError{
				Code:    "sold_out",
				Message: "ticket tier capacity is sold out",
			}
		}
		return domain.TicketType{}, mapPGError(err)
	}
	return mapTicketType(row), nil
}

func (r *txRepo) ReleaseTicketTypeSeat(ctx context.Context, ticketTypeID string, now time.Time) (bool, error) {
	tid, err := toPGUUID(ticketTypeID)
	if err != nil {
		return false, domain.ErrNotFound
	}
	n, err := r.q.ReleaseTicketTypeSeat(ctx, sqlcdb.ReleaseTicketTypeSeatParams{
		ID:        tid,
		UpdatedAt: toPGTime(now),
	})
	if err != nil {
		return false, mapPGError(err)
	}
	return n > 0, nil
}

func (r *txRepo) InsertRegistration(ctx context.Context, reg domain.Registration) (domain.Registration, error) {
	id, err := toPGUUID(reg.ID)
	if err != nil {
		return domain.Registration{}, err
	}
	eid, err := toPGUUID(reg.EventID)
	if err != nil {
		return domain.Registration{}, err
	}
	tid, err := toPGUUID(reg.TicketTypeID)
	if err != nil {
		return domain.Registration{}, err
	}
	uid, err := toPGUUID(reg.UserID)
	if err != nil {
		return domain.Registration{}, err
	}
	decBy, err := toOptionalPGUUIDPtr(reg.DecidedBy)
	if err != nil {
		return domain.Registration{}, err
	}
	row, err := r.q.InsertRegistration(ctx, sqlcdb.InsertRegistrationParams{
		ID:           id,
		EventID:      eid,
		TicketTypeID: tid,
		UserID:       uid,
		HolderName:   reg.HolderName,
		Status:       string(reg.Status),
		DecidedBy:    decBy,
		DecidedAt:    toPGTimePtr(reg.DecidedAt),
		CancelledAt:  toPGTimePtr(reg.CancelledAt),
		CreatedAt:    toPGTime(reg.CreatedAt),
		UpdatedAt:    toPGTime(reg.UpdatedAt),
	})
	if err != nil {
		return domain.Registration{}, mapPGError(err)
	}
	return mapRegistration(row), nil
}

func (r *txRepo) GetRegistrationByID(ctx context.Context, regID string) (domain.Registration, error) {
	id, err := toPGUUID(regID)
	if err != nil {
		return domain.Registration{}, domain.ErrNotFound
	}
	row, err := r.q.GetRegistrationByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Registration{}, domain.ErrNotFound
		}
		return domain.Registration{}, err
	}
	return domain.Registration{
		ID:             fromPGUUID(row.ID),
		EventID:        fromPGUUID(row.EventID),
		TicketTypeID:   fromPGUUID(row.TicketTypeID),
		TicketTypeName: row.TicketTypeName,
		EventTitle:     row.EventTitle,
		EventSlug:      row.EventSlug,
		EventStartsAt:  row.EventStartsAt.Time.UTC(),
		UserID:         fromPGUUID(row.UserID),
		HolderName:     row.HolderName,
		Status:         domain.RegistrationStatus(row.Status),
		TicketID:       fromOptionalPGUUID(row.TicketID),
		DecidedBy:      fromOptionalPGUUID(row.DecidedBy),
		DecidedAt:      fromPGTimePtr(row.DecidedAt),
		CancelledAt:    fromPGTimePtr(row.CancelledAt),
		CreatedAt:      row.CreatedAt.Time.UTC(),
		UpdatedAt:      row.UpdatedAt.Time.UTC(),
	}, nil
}

func (r *txRepo) GetRegistrationByIDForUpdate(ctx context.Context, regID string) (domain.Registration, error) {
	id, err := toPGUUID(regID)
	if err != nil {
		return domain.Registration{}, domain.ErrNotFound
	}
	row, err := r.q.GetRegistrationByIDForUpdate(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Registration{}, domain.ErrNotFound
		}
		return domain.Registration{}, err
	}
	return mapRegistration(row), nil
}

func (r *txRepo) UpdateRegistrationDecision(ctx context.Context, regID string, status domain.RegistrationStatus, decidedBy string, decidedAt time.Time) (domain.Registration, error) {
	id, err := toPGUUID(regID)
	if err != nil {
		return domain.Registration{}, domain.ErrNotFound
	}
	decBy, err := toPGUUID(decidedBy)
	if err != nil {
		return domain.Registration{}, err
	}
	row, err := r.q.UpdateRegistrationDecision(ctx, sqlcdb.UpdateRegistrationDecisionParams{
		ID:        id,
		Status:    string(status),
		DecidedBy: decBy,
		DecidedAt: toPGTime(decidedAt),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Registration{}, &domain.ConflictError{
				Code:    "invalid_state",
				Message: "registration can no longer be decided",
			}
		}
		return domain.Registration{}, mapPGError(err)
	}
	return mapRegistration(row), nil
}

func (r *txRepo) CancelRegistration(ctx context.Context, regID string, cancelledAt time.Time) (domain.Registration, error) {
	id, err := toPGUUID(regID)
	if err != nil {
		return domain.Registration{}, domain.ErrNotFound
	}
	row, err := r.q.CancelRegistration(ctx, sqlcdb.CancelRegistrationParams{
		ID:          id,
		CancelledAt: toPGTime(cancelledAt),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Registration{}, &domain.ConflictError{
				Code:    "invalid_state",
				Message: "registration is not active",
			}
		}
		return domain.Registration{}, mapPGError(err)
	}
	return mapRegistration(row), nil
}

func (r *txRepo) InsertRegistrationAnswers(ctx context.Context, answers []domain.RegistrationAnswer) error {
	for _, a := range answers {
		rid, err := toPGUUID(a.RegistrationID)
		if err != nil {
			return err
		}
		qid, err := toPGUUID(a.QuestionID)
		if err != nil {
			return err
		}
		if _, err := r.q.InsertRegistrationAnswer(ctx, sqlcdb.InsertRegistrationAnswerParams{
			RegistrationID: rid,
			QuestionID:     qid,
			AnswerValue:    a.Value,
			CreatedAt:      toPGTime(a.CreatedAt),
		}); err != nil {
			return mapPGError(err)
		}
	}
	return nil
}

func (r *txRepo) ListRegistrationAnswersByRegistrationID(ctx context.Context, regID string) ([]domain.RegistrationAnswer, error) {
	id, err := toPGUUID(regID)
	if err != nil {
		return nil, domain.ErrNotFound
	}
	rows, err := r.q.ListRegistrationAnswersByRegistrationID(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]domain.RegistrationAnswer, 0, len(rows))
	for _, row := range rows {
		out = append(out, mapAnswer(row))
	}
	return out, nil
}

func (r *txRepo) ListRegistrationAnswersByRegistrationIDs(ctx context.Context, regIDs []string) (map[string][]domain.RegistrationAnswer, error) {
	out := make(map[string][]domain.RegistrationAnswer, len(regIDs))
	if len(regIDs) == 0 {
		return out, nil
	}
	ids := make([]pgtype.UUID, 0, len(regIDs))
	for _, rid := range regIDs {
		u, err := toPGUUID(rid)
		if err != nil {
			continue
		}
		ids = append(ids, u)
	}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.q.ListRegistrationAnswersByRegistrationIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		a := mapAnswer(row)
		out[a.RegistrationID] = append(out[a.RegistrationID], a)
	}
	return out, nil
}

func (r *txRepo) ListMyRegistrations(
	ctx context.Context,
	userID string,
	eventID *string,
	afterTime *time.Time,
	afterID string,
	limit int,
) ([]domain.Registration, error) {
	uid, err := toPGUUID(userID)
	if err != nil {
		return nil, domain.ErrUnauthorized
	}
	evPG, err := toOptionalPGUUIDPtr(eventID)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid event_id", domain.ErrValidation)
	}
	aid, err := toOptionalPGUUID(afterID)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid cursor", domain.ErrValidation)
	}
	rows, err := r.q.ListMyRegistrations(ctx, sqlcdb.ListMyRegistrationsParams{
		UserID:         uid,
		Limit:          int32(limit),
		EventID:        evPG,
		AfterCreatedAt: toPGTimePtr(afterTime),
		AfterID:        aid,
	})
	if err != nil {
		return nil, err
	}
	out := make([]domain.Registration, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.Registration{
			ID:             fromPGUUID(row.ID),
			EventID:        fromPGUUID(row.EventID),
			TicketTypeID:   fromPGUUID(row.TicketTypeID),
			TicketTypeName: row.TicketTypeName,
			EventTitle:     row.EventTitle,
			EventSlug:      row.EventSlug,
			EventStartsAt:  row.EventStartsAt.Time.UTC(),
			UserID:         fromPGUUID(row.UserID),
			HolderName:     row.HolderName,
			Status:         domain.RegistrationStatus(row.Status),
			TicketID:       fromOptionalPGUUID(row.TicketID),
			DecidedBy:      fromOptionalPGUUID(row.DecidedBy),
			DecidedAt:      fromPGTimePtr(row.DecidedAt),
			CancelledAt:    fromPGTimePtr(row.CancelledAt),
			CreatedAt:      row.CreatedAt.Time.UTC(),
			UpdatedAt:      row.UpdatedAt.Time.UTC(),
		})
	}
	return out, nil
}

func (r *txRepo) ListEventRegistrations(
	ctx context.Context,
	eventID string,
	status *domain.RegistrationStatus,
	ticketTypeID *string,
	afterTime *time.Time,
	afterID string,
	limit int,
) ([]domain.Registration, error) {
	eid, err := toPGUUID(eventID)
	if err != nil {
		return nil, domain.ErrNotFound
	}
	var stPG pgtype.Text
	if status != nil {
		stPG = pgtype.Text{String: string(*status), Valid: true}
	}
	ttPG, err := toOptionalPGUUIDPtr(ticketTypeID)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid ticket_type_id", domain.ErrValidation)
	}
	aid, err := toOptionalPGUUID(afterID)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid cursor", domain.ErrValidation)
	}
	rows, err := r.q.ListEventRegistrations(ctx, sqlcdb.ListEventRegistrationsParams{
		EventID:        eid,
		Limit:          int32(limit),
		Status:         stPG,
		TicketTypeID:   ttPG,
		AfterCreatedAt: toPGTimePtr(afterTime),
		AfterID:        aid,
	})
	if err != nil {
		return nil, err
	}
	out := make([]domain.Registration, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.Registration{
			ID:             fromPGUUID(row.ID),
			EventID:        fromPGUUID(row.EventID),
			TicketTypeID:   fromPGUUID(row.TicketTypeID),
			TicketTypeName: row.TicketTypeName,
			EventTitle:     row.EventTitle,
			EventSlug:      row.EventSlug,
			EventStartsAt:  row.EventStartsAt.Time.UTC(),
			UserID:         fromPGUUID(row.UserID),
			HolderName:     row.HolderName,
			Status:         domain.RegistrationStatus(row.Status),
			TicketID:       fromOptionalPGUUID(row.TicketID),
			DecidedBy:      fromOptionalPGUUID(row.DecidedBy),
			DecidedAt:      fromPGTimePtr(row.DecidedAt),
			CancelledAt:    fromPGTimePtr(row.CancelledAt),
			CreatedAt:      row.CreatedAt.Time.UTC(),
			UpdatedAt:      row.UpdatedAt.Time.UTC(),
		})
	}
	return out, nil
}

func (r *txRepo) ListEventRegistrationsForExport(
	ctx context.Context,
	eventID string,
	status *domain.RegistrationStatus,
	ticketTypeID *string,
) ([]domain.ExportRegistrationRow, error) {
	eid, err := toPGUUID(eventID)
	if err != nil {
		return nil, domain.ErrNotFound
	}
	var stPG pgtype.Text
	if status != nil {
		stPG = pgtype.Text{String: string(*status), Valid: true}
	}
	ttPG, err := toOptionalPGUUIDPtr(ticketTypeID)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid ticket_type_id", domain.ErrValidation)
	}
	rows, err := r.q.ListEventRegistrationsForExport(ctx, sqlcdb.ListEventRegistrationsForExportParams{
		EventID:      eid,
		Status:       stPG,
		TicketTypeID: ttPG,
	})
	if err != nil {
		return nil, err
	}
	out := make([]domain.ExportRegistrationRow, 0, len(rows))
	for _, row := range rows {
		var tkStatus *domain.TicketStatus
		if row.TicketStatus.Valid {
			st := domain.TicketStatus(row.TicketStatus.String)
			tkStatus = &st
		}
		out = append(out, domain.ExportRegistrationRow{
			RegistrationID: fromPGUUID(row.ID),
			EventID:        fromPGUUID(row.EventID),
			TicketTypeID:   fromPGUUID(row.TicketTypeID),
			TicketTypeName: row.TicketTypeName,
			UserID:         fromPGUUID(row.UserID),
			HolderName:     row.HolderName,
			Status:         domain.RegistrationStatus(row.Status),
			TicketID:       fromOptionalPGUUID(row.TicketID),
			TicketStatus:   tkStatus,
			CheckedInAt:    fromPGTimePtr(row.CheckedInAt),
			DecidedAt:      fromPGTimePtr(row.DecidedAt),
			CancelledAt:    fromPGTimePtr(row.CancelledAt),
			CreatedAt:      row.CreatedAt.Time.UTC(),
		})
	}
	return out, nil
}

func (r *txRepo) InsertTicket(ctx context.Context, ticket domain.Ticket) (domain.Ticket, error) {
	id, err := toPGUUID(ticket.ID)
	if err != nil {
		return domain.Ticket{}, err
	}
	rid, err := toPGUUID(ticket.RegistrationID)
	if err != nil {
		return domain.Ticket{}, err
	}
	eid, err := toPGUUID(ticket.EventID)
	if err != nil {
		return domain.Ticket{}, err
	}
	tid, err := toPGUUID(ticket.TicketTypeID)
	if err != nil {
		return domain.Ticket{}, err
	}
	uid, err := toPGUUID(ticket.UserID)
	if err != nil {
		return domain.Ticket{}, err
	}
	row, err := r.q.InsertTicket(ctx, sqlcdb.InsertTicketParams{
		ID:             id,
		RegistrationID: rid,
		EventID:        eid,
		TicketTypeID:   tid,
		UserID:         uid,
		HolderName:     ticket.HolderName,
		Status:         string(ticket.Status),
		QrKeyID:        ticket.QRKeyID,
		QrToken:        ticket.QRToken,
		IssuedAt:       toPGTime(ticket.IssuedAt),
	})
	if err != nil {
		return domain.Ticket{}, mapPGError(err)
	}
	return mapTicket(row), nil
}

func (r *txRepo) GetTicketByID(ctx context.Context, ticketID string) (domain.Ticket, error) {
	id, err := toPGUUID(ticketID)
	if err != nil {
		return domain.Ticket{}, domain.ErrNotFound
	}
	row, err := r.q.GetTicketByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Ticket{}, domain.ErrNotFound
		}
		return domain.Ticket{}, err
	}
	return domain.Ticket{
		ID:              fromPGUUID(row.ID),
		RegistrationID:  fromPGUUID(row.RegistrationID),
		EventID:         fromPGUUID(row.EventID),
		TicketTypeID:    fromPGUUID(row.TicketTypeID),
		TicketTypeName:  row.TicketTypeName,
		EventTitle:      row.EventTitle,
		EventSlug:       row.EventSlug,
		EventStartsAt:   row.EventStartsAt.Time.UTC(),
		EventEndsAt:     row.EventEndsAt.Time.UTC(),
		EventTimezone:   row.EventTimezone,
		UserID:          fromPGUUID(row.UserID),
		HolderName:      row.HolderName,
		Status:          domain.TicketStatus(row.Status),
		QRKeyID:         row.QrKeyID,
		QRToken:         row.QrToken,
		CheckedInAt:     fromPGTimePtr(row.CheckedInAt),
		CheckedInBy:     fromOptionalPGUUID(row.CheckedInBy),
		CheckinDeviceID: fromPGText(row.CheckinDeviceID),
		IssuedAt:        row.IssuedAt.Time.UTC(),
		CancelledAt:     fromPGTimePtr(row.CancelledAt),
		CreatedAt:       row.CreatedAt.Time.UTC(),
		UpdatedAt:       row.UpdatedAt.Time.UTC(),
	}, nil
}

func (r *txRepo) GetTicketByRegistrationIDForUpdate(ctx context.Context, regID string) (domain.Ticket, error) {
	rid, err := toPGUUID(regID)
	if err != nil {
		return domain.Ticket{}, domain.ErrNotFound
	}
	row, err := r.q.GetTicketByRegistrationIDForUpdate(ctx, rid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Ticket{}, domain.ErrNotFound
		}
		return domain.Ticket{}, err
	}
	return mapTicket(row), nil
}

func (r *txRepo) CancelTicketByRegistrationID(ctx context.Context, regID string, cancelledAt time.Time) (bool, error) {
	rid, err := toPGUUID(regID)
	if err != nil {
		return false, domain.ErrNotFound
	}
	n, err := r.q.CancelTicketByRegistrationID(ctx, sqlcdb.CancelTicketByRegistrationIDParams{
		RegistrationID: rid,
		CancelledAt:    toPGTime(cancelledAt),
	})
	if err != nil {
		return false, mapPGError(err)
	}
	return n > 0, nil
}

func (r *txRepo) ListMyTickets(ctx context.Context, userID string, afterTime *time.Time, afterID string, limit int) ([]domain.Ticket, error) {
	uid, err := toPGUUID(userID)
	if err != nil {
		return nil, domain.ErrUnauthorized
	}
	aid, err := toOptionalPGUUID(afterID)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid cursor", domain.ErrValidation)
	}
	rows, err := r.q.ListMyTickets(ctx, sqlcdb.ListMyTicketsParams{
		UserID:        uid,
		Limit:         int32(limit),
		AfterIssuedAt: toPGTimePtr(afterTime),
		AfterID:       aid,
	})
	if err != nil {
		return nil, err
	}
	out := make([]domain.Ticket, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.Ticket{
			ID:              fromPGUUID(row.ID),
			RegistrationID:  fromPGUUID(row.RegistrationID),
			EventID:         fromPGUUID(row.EventID),
			TicketTypeID:    fromPGUUID(row.TicketTypeID),
			TicketTypeName:  row.TicketTypeName,
			EventTitle:      row.EventTitle,
			EventSlug:       row.EventSlug,
			EventStartsAt:   row.EventStartsAt.Time.UTC(),
			EventEndsAt:     row.EventEndsAt.Time.UTC(),
			EventTimezone:   row.EventTimezone,
			UserID:          fromPGUUID(row.UserID),
			HolderName:      row.HolderName,
			Status:          domain.TicketStatus(row.Status),
			QRKeyID:         row.QrKeyID,
			QRToken:         row.QrToken,
			CheckedInAt:     fromPGTimePtr(row.CheckedInAt),
			CheckedInBy:     fromOptionalPGUUID(row.CheckedInBy),
			CheckinDeviceID: fromPGText(row.CheckinDeviceID),
			IssuedAt:        row.IssuedAt.Time.UTC(),
			CancelledAt:     fromPGTimePtr(row.CancelledAt),
			CreatedAt:       row.CreatedAt.Time.UTC(),
			UpdatedAt:       row.UpdatedAt.Time.UTC(),
		})
	}
	return out, nil
}

func (r *txRepo) ListTicketsByRegistrationIDs(ctx context.Context, regIDs []string) (map[string]domain.Ticket, error) {
	out := make(map[string]domain.Ticket, len(regIDs))
	if len(regIDs) == 0 {
		return out, nil
	}
	ids := make([]pgtype.UUID, 0, len(regIDs))
	for _, rid := range regIDs {
		u, err := toPGUUID(rid)
		if err != nil {
			continue
		}
		ids = append(ids, u)
	}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.q.ListTicketsByRegistrationIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		tk := domain.Ticket{
			ID:              fromPGUUID(row.ID),
			RegistrationID:  fromPGUUID(row.RegistrationID),
			EventID:         fromPGUUID(row.EventID),
			TicketTypeID:    fromPGUUID(row.TicketTypeID),
			TicketTypeName:  row.TicketTypeName,
			EventTitle:      row.EventTitle,
			EventSlug:       row.EventSlug,
			EventStartsAt:   row.EventStartsAt.Time.UTC(),
			EventEndsAt:     row.EventEndsAt.Time.UTC(),
			EventTimezone:   row.EventTimezone,
			UserID:          fromPGUUID(row.UserID),
			HolderName:      row.HolderName,
			Status:          domain.TicketStatus(row.Status),
			QRKeyID:         row.QrKeyID,
			QRToken:         row.QrToken,
			CheckedInAt:     fromPGTimePtr(row.CheckedInAt),
			CheckedInBy:     fromOptionalPGUUID(row.CheckedInBy),
			CheckinDeviceID: fromPGText(row.CheckinDeviceID),
			IssuedAt:        row.IssuedAt.Time.UTC(),
			CancelledAt:     fromPGTimePtr(row.CancelledAt),
			CreatedAt:       row.CreatedAt.Time.UTC(),
			UpdatedAt:       row.UpdatedAt.Time.UTC(),
		}
		out[tk.RegistrationID] = tk
	}
	return out, nil
}

func (r *txRepo) BeginIdempotency(ctx context.Context, scope, key, operation, requestHash string) (app.IdempotencyClaim, error) {
	if r.tx == nil {
		return app.IdempotencyClaim{}, errors.New("BeginIdempotency must run inside a transaction")
	}
	res, err := idempotency.Begin(ctx, r.tx, idempotency.Request{
		Scope:       scope,
		Key:         key,
		Operation:   operation,
		RequestHash: requestHash,
	})
	if err != nil {
		return app.IdempotencyClaim{}, err
	}
	return app.IdempotencyClaim{
		Outcome:        res.Outcome,
		ResponseStatus: res.ResponseStatus,
		ResponseBody:   res.ResponseBody,
	}, nil
}

func (r *txRepo) CompleteIdempotency(ctx context.Context, scope, key string, status int, body json.RawMessage) error {
	if r.tx == nil {
		return errors.New("CompleteIdempotency must run inside a transaction")
	}
	return idempotency.Complete(ctx, r.tx, scope, key, status, body)
}

func (r *txRepo) InsertOutbox(ctx context.Context, msg app.OutboxMessage) error {
	if r.tx == nil {
		return errors.New("InsertOutbox must run inside a transaction")
	}
	return outbox.Insert(ctx, r.tx, outbox.Record{
		ID:            msg.ID,
		EventType:     msg.EventType,
		SchemaVersion: 1,
		Subject:       msg.Subject,
		CorrelationID: msg.CorrelationID,
		Payload:       msg.Payload,
	})
}

func mapRegistration(row sqlcdb.Registration) domain.Registration {
	return domain.Registration{
		ID:           fromPGUUID(row.ID),
		EventID:      fromPGUUID(row.EventID),
		TicketTypeID: fromPGUUID(row.TicketTypeID),
		UserID:       fromPGUUID(row.UserID),
		HolderName:   row.HolderName,
		Status:       domain.RegistrationStatus(row.Status),
		DecidedBy:    fromOptionalPGUUID(row.DecidedBy),
		DecidedAt:    fromPGTimePtr(row.DecidedAt),
		CancelledAt:  fromPGTimePtr(row.CancelledAt),
		CreatedAt:    row.CreatedAt.Time.UTC(),
		UpdatedAt:    row.UpdatedAt.Time.UTC(),
	}
}

func mapAnswer(row sqlcdb.RegistrationAnswer) domain.RegistrationAnswer {
	return domain.RegistrationAnswer{
		RegistrationID: fromPGUUID(row.RegistrationID),
		QuestionID:     fromPGUUID(row.QuestionID),
		Value:          row.AnswerValue,
		CreatedAt:      row.CreatedAt.Time.UTC(),
	}
}

func mapTicket(row sqlcdb.Ticket) domain.Ticket {
	return domain.Ticket{
		ID:              fromPGUUID(row.ID),
		RegistrationID:  fromPGUUID(row.RegistrationID),
		EventID:         fromPGUUID(row.EventID),
		TicketTypeID:    fromPGUUID(row.TicketTypeID),
		UserID:          fromPGUUID(row.UserID),
		HolderName:      row.HolderName,
		Status:          domain.TicketStatus(row.Status),
		QRKeyID:         row.QrKeyID,
		QRToken:         row.QrToken,
		CheckedInAt:     fromPGTimePtr(row.CheckedInAt),
		CheckedInBy:     fromOptionalPGUUID(row.CheckedInBy),
		CheckinDeviceID: fromPGText(row.CheckinDeviceID),
		IssuedAt:        row.IssuedAt.Time.UTC(),
		CancelledAt:     fromPGTimePtr(row.CancelledAt),
		CreatedAt:       row.CreatedAt.Time.UTC(),
		UpdatedAt:       row.UpdatedAt.Time.UTC(),
	}
}

func toOptionalPGUUID(s string) (pgtype.UUID, error) {
	if s == "" {
		return pgtype.UUID{}, nil
	}
	return toPGUUID(s)
}

func toOptionalPGUUIDPtr(s *string) (pgtype.UUID, error) {
	if s == nil || *s == "" {
		return pgtype.UUID{}, nil
	}
	return toPGUUID(*s)
}

func fromOptionalPGUUID(u pgtype.UUID) *string {
	if !u.Valid {
		return nil
	}
	s := fromPGUUID(u)
	return &s
}

func fromPGText(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	s := t.String
	return &s
}
