package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"event-platform/services/ticketing/internal/adapters/postgres/sqlcdb"
	"event-platform/services/ticketing/internal/app"
	"event-platform/services/ticketing/internal/domain"
)

// RunCheckInTx executes check-in mutations atomically inside a single PostgreSQL transaction.
func (s *Store) RunCheckInTx(ctx context.Context, fn func(ctx context.Context, repo app.CheckInRepo) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin checkin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	r := &txRepo{tx: tx, q: sqlcdb.New(tx)}
	if err := fn(ctx, r); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit checkin tx: %w", err)
	}
	return nil
}

func (s *Store) HasAnyCheckInRole(ctx context.Context, userID string) (bool, error) {
	return s.nonTx().HasAnyCheckInRole(ctx, userID)
}

func (s *Store) UpsertQRSigningKey(ctx context.Context, key domain.QRSigningKey) (domain.QRSigningKey, error) {
	return s.nonTx().UpsertQRSigningKey(ctx, key)
}

func (s *Store) ListQRSigningKeys(ctx context.Context) ([]domain.QRSigningKey, error) {
	return s.nonTx().ListQRSigningKeys(ctx)
}

func (s *Store) ListOfflineManifestTickets(ctx context.Context, eventID string) ([]domain.ManifestTicket, error) {
	return s.nonTx().ListOfflineManifestTickets(ctx, eventID)
}

func (s *Store) CheckInTicketOnline(ctx context.Context, ticketID, eventID string, at time.Time, byUserID, deviceID string) (domain.Ticket, error) {
	return s.nonTx().CheckInTicketOnline(ctx, ticketID, eventID, at, byUserID, deviceID)
}

func (s *Store) GetTicketByIDForUpdate(ctx context.Context, ticketID string) (domain.Ticket, error) {
	return s.nonTx().GetTicketByIDForUpdate(ctx, ticketID)
}

func (s *Store) ReplaceEarlierCheckIn(ctx context.Context, ticketID, eventID string, newAt time.Time, byUserID, deviceID string, now time.Time) (domain.Ticket, error) {
	return s.nonTx().ReplaceEarlierCheckIn(ctx, ticketID, eventID, newAt, byUserID, deviceID, now)
}

func (s *Store) InsertCheckInConflict(ctx context.Context, conflict domain.CheckInConflict) error {
	return s.nonTx().InsertCheckInConflict(ctx, conflict)
}

func (r *txRepo) HasAnyCheckInRole(ctx context.Context, userID string) (bool, error) {
	uid, err := toPGUUID(userID)
	if err != nil {
		return false, domain.ErrUnauthorized
	}
	return r.q.HasAnyCheckInRole(ctx, uid)
}

func (r *txRepo) UpsertQRSigningKey(ctx context.Context, key domain.QRSigningKey) (domain.QRSigningKey, error) {
	row, err := r.q.UpsertQRSigningKey(ctx, sqlcdb.UpsertQRSigningKeyParams{
		KeyID:        key.KeyID,
		PublicKeyB64: key.PublicKeyB64,
		Active:       key.Active,
		CreatedAt:    toPGTime(key.CreatedAt),
	})
	if err != nil {
		return domain.QRSigningKey{}, mapPGError(err)
	}
	return mapQRKey(row), nil
}

func (r *txRepo) ListQRSigningKeys(ctx context.Context) ([]domain.QRSigningKey, error) {
	rows, err := r.q.ListQRSigningKeys(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.QRSigningKey, 0, len(rows))
	for _, row := range rows {
		out = append(out, mapQRKey(row))
	}
	return out, nil
}

func (r *txRepo) ListOfflineManifestTickets(ctx context.Context, eventID string) ([]domain.ManifestTicket, error) {
	eid, err := toPGUUID(eventID)
	if err != nil {
		return nil, domain.ErrNotFound
	}
	rows, err := r.q.ListOfflineManifestTickets(ctx, eid)
	if err != nil {
		return nil, err
	}
	out := make([]domain.ManifestTicket, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.ManifestTicket{
			ID:             fromPGUUID(row.ID),
			RegistrationID: fromPGUUID(row.RegistrationID),
			TicketTypeID:   fromPGUUID(row.TicketTypeID),
			TicketTypeName: row.TicketTypeName,
			HolderName:     row.HolderName,
			Status:         domain.TicketStatus(row.Status),
			CheckedInAt:    fromPGTimePtr(row.CheckedInAt),
			UpdatedAt:      row.UpdatedAt.Time.UTC(),
		})
	}
	return out, nil
}

func (r *txRepo) CheckInTicketOnline(ctx context.Context, ticketID, eventID string, at time.Time, byUserID, deviceID string) (domain.Ticket, error) {
	tid, err := toPGUUID(ticketID)
	if err != nil {
		return domain.Ticket{}, domain.ErrNotFound
	}
	eid, err := toPGUUID(eventID)
	if err != nil {
		return domain.Ticket{}, domain.ErrNotFound
	}
	uid, err := toPGUUID(byUserID)
	if err != nil {
		return domain.Ticket{}, domain.ErrUnauthorized
	}
	row, err := r.q.CheckInTicketOnline(ctx, sqlcdb.CheckInTicketOnlineParams{
		ID:              tid,
		EventID:         eid,
		CheckedInAt:     toPGTime(at),
		CheckedInBy:     uid,
		CheckinDeviceID: pgtype.Text{String: deviceID, Valid: deviceID != ""},
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Ticket{}, domain.ErrNotFound
		}
		return domain.Ticket{}, mapPGError(err)
	}
	return mapTicket(row), nil
}

func (r *txRepo) GetTicketByIDForUpdate(ctx context.Context, ticketID string) (domain.Ticket, error) {
	tid, err := toPGUUID(ticketID)
	if err != nil {
		return domain.Ticket{}, domain.ErrNotFound
	}
	row, err := r.q.GetTicketByIDForUpdate(ctx, tid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Ticket{}, domain.ErrNotFound
		}
		return domain.Ticket{}, err
	}
	return mapTicket(row), nil
}

func (r *txRepo) ReplaceEarlierCheckIn(ctx context.Context, ticketID, eventID string, newAt time.Time, byUserID, deviceID string, now time.Time) (domain.Ticket, error) {
	tid, err := toPGUUID(ticketID)
	if err != nil {
		return domain.Ticket{}, domain.ErrNotFound
	}
	eid, err := toPGUUID(eventID)
	if err != nil {
		return domain.Ticket{}, domain.ErrNotFound
	}
	uid, err := toPGUUID(byUserID)
	if err != nil {
		return domain.Ticket{}, domain.ErrUnauthorized
	}
	row, err := r.q.ReplaceEarlierCheckIn(ctx, sqlcdb.ReplaceEarlierCheckInParams{
		ID:              tid,
		EventID:         eid,
		CheckedInAt:     toPGTime(newAt),
		CheckedInBy:     uid,
		CheckinDeviceID: pgtype.Text{String: deviceID, Valid: deviceID != ""},
		UpdatedAt:       toPGTime(now),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Ticket{}, domain.ErrConflict
		}
		return domain.Ticket{}, mapPGError(err)
	}
	return mapTicket(row), nil
}

func (r *txRepo) InsertCheckInConflict(ctx context.Context, c domain.CheckInConflict) error {
	id, err := toPGUUID(c.ID)
	if err != nil {
		return err
	}
	eid, err := toPGUUID(c.EventID)
	if err != nil {
		return err
	}
	tid, err := toPGUUID(c.TicketID)
	if err != nil {
		return err
	}
	var winnerDev pgtype.Text
	if c.WinnerDeviceID != nil {
		winnerDev = pgtype.Text{String: *c.WinnerDeviceID, Valid: true}
	}
	_, err = r.q.InsertCheckInConflict(ctx, sqlcdb.InsertCheckInConflictParams{
		ID:              id,
		EventID:         eid,
		TicketID:        tid,
		DeviceID:        c.DeviceID,
		ScannedAt:       toPGTime(c.ScannedAt),
		WinnerScannedAt: toPGTime(c.WinnerScannedAt),
		WinnerDeviceID:  winnerDev,
		Resolution:      string(c.Resolution),
		RecordedAt:      toPGTime(c.RecordedAt),
	})
	return mapPGError(err)
}

func mapQRKey(row sqlcdb.QrSigningKey) domain.QRSigningKey {
	return domain.QRSigningKey{
		KeyID:        row.KeyID,
		PublicKeyB64: row.PublicKeyB64,
		Algorithm:    row.Algorithm,
		Active:       row.Active,
		CreatedAt:    row.CreatedAt.Time.UTC(),
		RetiredAt:    fromPGTimePtr(row.RetiredAt),
	}
}
