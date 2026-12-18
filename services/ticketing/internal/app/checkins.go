package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"event-platform/services/ticketing/internal/domain"
)

// QRVerifier verifies signed ticket QR tokens and signs offline check-in manifests.
type QRVerifier interface {
	TicketTokenSigner
	KeyID() string
	PublicKeyB64() string
	VerifyToken(token string, keys []domain.QRSigningKey) (domain.QRPayload, error)
	SignManifest(canonicalJSON []byte) (keyID string, signature string, err error)
}

// CheckInRepo defines persistence needed for QR key management, manifests, online check-in (R6),
// and offline batch reconciliation (R7).
type CheckInRepo interface {
	HasAnyCheckInRole(ctx context.Context, userID string) (bool, error)
	GetOrganizationMemberRM(ctx context.Context, orgID, userID string) (domain.OrganizationMemberRM, error)
	GetEventRMByID(ctx context.Context, eventID string) (domain.EventRM, error)

	UpsertQRSigningKey(ctx context.Context, key domain.QRSigningKey) (domain.QRSigningKey, error)
	ListQRSigningKeys(ctx context.Context) ([]domain.QRSigningKey, error)
	ListOfflineManifestTickets(ctx context.Context, eventID string) ([]domain.ManifestTicket, error)

	CheckInTicketOnline(ctx context.Context, ticketID, eventID string, at time.Time, byUserID, deviceID string) (domain.Ticket, error)
	GetTicketByIDForUpdate(ctx context.Context, ticketID string) (domain.Ticket, error)
	GetTicketByID(ctx context.Context, ticketID string) (domain.Ticket, error)
	ReplaceEarlierCheckIn(ctx context.Context, ticketID, eventID string, newAt time.Time, byUserID, deviceID string, now time.Time) (domain.Ticket, error)
	InsertCheckInConflict(ctx context.Context, conflict domain.CheckInConflict) error
	InsertOutbox(ctx context.Context, msg OutboxMessage) error
}

// CheckInTxManager executes check-in mutations inside one PostgreSQL transaction.
type CheckInTxManager interface {
	RunCheckInTx(ctx context.Context, fn func(ctx context.Context, repo CheckInRepo) error) error
}

// CheckInUseCase implements P1.6 QR verification, offline manifests, and online/batch/manual check-in.
type CheckInUseCase struct {
	tx       CheckInTxManager
	repo     CheckInRepo
	verifier QRVerifier
	now      func() time.Time
}

// NewCheckInUseCase constructs a CheckInUseCase.
func NewCheckInUseCase(tx CheckInTxManager, repo CheckInRepo, verifier QRVerifier) *CheckInUseCase {
	return &CheckInUseCase{
		tx:       tx,
		repo:     repo,
		verifier: verifier,
		now:      func() time.Time { return time.Now().UTC() },
	}
}

// ListKeys returns active and recently rotated Ed25519 QR public keys for door check-in staff.
func (uc *CheckInUseCase) ListKeys(ctx context.Context, actorUserID string) ([]domain.QRSigningKey, error) {
	if _, err := uuid.Parse(actorUserID); err != nil {
		return nil, domain.ErrUnauthorized
	}
	ok, err := uc.repo.HasAnyCheckInRole(ctx, actorUserID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, domain.ErrForbidden
	}
	return uc.repo.ListQRSigningKeys(ctx)
}

// GetManifest returns a signed snapshot of event tickets for offline scanner caching (checkin+).
func (uc *CheckInUseCase) GetManifest(ctx context.Context, actorUserID, eventID string) (domain.CheckInManifest, error) {
	if _, err := uuid.Parse(actorUserID); err != nil {
		return domain.CheckInManifest{}, domain.ErrUnauthorized
	}
	if _, err := uuid.Parse(eventID); err != nil {
		return domain.CheckInManifest{}, domain.ErrNotFound
	}
	ev, err := uc.requireCheckInRole(ctx, uc.repo, actorUserID, eventID)
	if err != nil {
		return domain.CheckInManifest{}, err
	}

	tickets, err := uc.repo.ListOfflineManifestTickets(ctx, ev.EventID)
	if err != nil {
		return domain.CheckInManifest{}, err
	}
	if tickets == nil {
		tickets = []domain.ManifestTicket{}
	}
	for i := range tickets {
		tickets[i].UpdatedAt = tickets[i].UpdatedAt.UTC()
		if tickets[i].CheckedInAt != nil {
			t := tickets[i].CheckedInAt.UTC()
			tickets[i].CheckedInAt = &t
		}
	}

	now := uc.now()
	canonical, err := json.Marshal(struct {
		EventID     string                  `json:"event_id"`
		EventStatus domain.EventStatus      `json:"event_status"`
		Tickets     []domain.ManifestTicket `json:"tickets"`
	}{
		EventID:     ev.EventID,
		EventStatus: ev.Status,
		Tickets:     tickets,
	})
	if err != nil {
		return domain.CheckInManifest{}, fmt.Errorf("marshal manifest payload: %w", err)
	}
	keyID, sig, err := uc.verifier.SignManifest(canonical)
	if err != nil {
		return domain.CheckInManifest{}, fmt.Errorf("sign manifest: %w", err)
	}

	return domain.CheckInManifest{
		EventID:     ev.EventID,
		EventTitle:  ev.Title,
		EventSlug:   ev.Slug,
		EventStatus: ev.Status,
		KeyID:       keyID,
		GeneratedAt: now,
		Tickets:     tickets,
		Signature:   sig,
	}, nil
}

// CheckInOnline atomically checks in a ticket using an Ed25519 QR token (R6).
func (uc *CheckInUseCase) CheckInOnline(
	ctx context.Context,
	actorUserID, eventID, qrToken string,
	rawDeviceID *string,
	correlationID string,
) (domain.Ticket, error) {
	if _, err := uuid.Parse(actorUserID); err != nil {
		return domain.Ticket{}, domain.ErrUnauthorized
	}
	if _, err := uuid.Parse(eventID); err != nil {
		return domain.Ticket{}, domain.ErrNotFound
	}
	deviceID, err := domain.NormalizeDeviceID(rawDeviceID, "online-scanner")
	if err != nil {
		return domain.Ticket{}, err
	}
	if strings.TrimSpace(qrToken) == "" {
		return domain.Ticket{}, fmt.Errorf("%w: qr_token is required", domain.ErrValidation)
	}

	ev, err := uc.requireCheckInRole(ctx, uc.repo, actorUserID, eventID)
	if err != nil {
		return domain.Ticket{}, err
	}
	if stErr := domain.CanCheckInEventStatus(ev.Status); stErr != nil {
		return domain.Ticket{}, stErr
	}

	keys, err := uc.repo.ListQRSigningKeys(ctx)
	if err != nil {
		return domain.Ticket{}, err
	}
	payload, vErr := uc.verifier.VerifyToken(qrToken, keys)
	if vErr != nil {
		return domain.Ticket{}, fmt.Errorf("%w: invalid or tampered QR token", domain.ErrValidation)
	}
	if payload.EventID != ev.EventID {
		return domain.Ticket{}, &domain.ConflictError{
			Code:    "wrong_event",
			Message: "ticket does not belong to this event",
		}
	}

	return uc.checkInSingleAtomic(ctx, actorUserID, ev, payload.TicketID, deviceID, "online", correlationID)
}

// CheckInManual atomically checks in a ticket by ticket_id as a door fallback (checkin+, R6).
func (uc *CheckInUseCase) CheckInManual(
	ctx context.Context,
	actorUserID, eventID, ticketID string,
	rawDeviceID *string,
	correlationID string,
) (domain.Ticket, error) {
	if _, err := uuid.Parse(actorUserID); err != nil {
		return domain.Ticket{}, domain.ErrUnauthorized
	}
	if _, err := uuid.Parse(eventID); err != nil {
		return domain.Ticket{}, domain.ErrNotFound
	}
	if _, err := uuid.Parse(ticketID); err != nil {
		return domain.Ticket{}, domain.ErrNotFound
	}
	deviceID, err := domain.NormalizeDeviceID(rawDeviceID, "manual-desk")
	if err != nil {
		return domain.Ticket{}, err
	}

	ev, err := uc.requireCheckInRole(ctx, uc.repo, actorUserID, eventID)
	if err != nil {
		return domain.Ticket{}, err
	}
	if stErr := domain.CanCheckInEventStatus(ev.Status); stErr != nil {
		return domain.Ticket{}, stErr
	}

	return uc.checkInSingleAtomic(ctx, actorUserID, ev, ticketID, deviceID, "manual", correlationID)
}

// CheckInBatch reconciles offline scans using earliest-valid-timestamp-wins conflict resolution (R7).
func (uc *CheckInUseCase) CheckInBatch(
	ctx context.Context,
	actorUserID, eventID, rawDeviceID string,
	scans []domain.OfflineScanInput,
	correlationID string,
) (domain.BatchCheckInResult, error) {
	if _, err := uuid.Parse(actorUserID); err != nil {
		return domain.BatchCheckInResult{}, domain.ErrUnauthorized
	}
	if _, err := uuid.Parse(eventID); err != nil {
		return domain.BatchCheckInResult{}, domain.ErrNotFound
	}
	if strings.TrimSpace(rawDeviceID) == "" {
		return domain.BatchCheckInResult{}, fmt.Errorf("%w: device_id is required", domain.ErrValidation)
	}
	deviceID, err := domain.NormalizeDeviceID(&rawDeviceID, "")
	if err != nil {
		return domain.BatchCheckInResult{}, err
	}
	if len(scans) == 0 || len(scans) > 500 {
		return domain.BatchCheckInResult{}, fmt.Errorf("%w: scans must contain 1..500 items", domain.ErrValidation)
	}

	ev, err := uc.requireCheckInRole(ctx, uc.repo, actorUserID, eventID)
	if err != nil {
		return domain.BatchCheckInResult{}, err
	}
	if stErr := domain.CanCheckInEventStatus(ev.Status); stErr != nil {
		return domain.BatchCheckInResult{}, stErr
	}

	keys, err := uc.repo.ListQRSigningKeys(ctx)
	if err != nil {
		return domain.BatchCheckInResult{}, err
	}

	now := uc.now()
	res := domain.BatchCheckInResult{
		Rejected: make([]domain.RejectedScan, 0),
	}

	type verifiedScan struct {
		idx       int
		ticketID  string
		scannedAt time.Time
	}
	candidates := make([]verifiedScan, 0, len(scans))
	ticketIDSet := make(map[string]struct{}, len(scans))

	for i, scan := range scans {
		payload, vErr := uc.verifier.VerifyToken(scan.QRToken, keys)
		if vErr != nil {
			res.Rejected = append(res.Rejected, domain.RejectedScan{
				Index:  i,
				Reason: "invalid_qr_token",
			})
			continue
		}
		if payload.EventID != ev.EventID {
			tid := payload.TicketID
			res.Rejected = append(res.Rejected, domain.RejectedScan{
				Index:    i,
				TicketID: &tid,
				Reason:   "wrong_event",
			})
			continue
		}
		scannedAt := scan.ScannedAt.UTC()
		if scannedAt.IsZero() {
			tid := payload.TicketID
			res.Rejected = append(res.Rejected, domain.RejectedScan{
				Index:    i,
				TicketID: &tid,
				Reason:   "missing_scanned_at",
			})
			continue
		}
		if scannedAt.After(now.Add(domain.MaxFutureCheckInSkew)) {
			tid := payload.TicketID
			res.Rejected = append(res.Rejected, domain.RejectedScan{
				Index:    i,
				TicketID: &tid,
				Reason:   "future_scanned_at",
			})
			continue
		}
		candidates = append(candidates, verifiedScan{
			idx:       i,
			ticketID:  payload.TicketID,
			scannedAt: scannedAt,
		})
		ticketIDSet[payload.TicketID] = struct{}{}
	}

	if len(candidates) == 0 {
		return res, nil
	}

	// Sort unique ticket IDs before locking rows (FOR UPDATE) to prevent cross-batch deadlocks.
	sortedTicketIDs := make([]string, 0, len(ticketIDSet))
	for tid := range ticketIDSet {
		sortedTicketIDs = append(sortedTicketIDs, tid)
	}
	sort.Strings(sortedTicketIDs)

	err = uc.tx.RunCheckInTx(ctx, func(txCtx context.Context, r CheckInRepo) error {
		lockedTickets := make(map[string]domain.Ticket, len(sortedTicketIDs))
		for _, tid := range sortedTicketIDs {
			tk, gErr := r.GetTicketByIDForUpdate(txCtx, tid)
			if gErr != nil {
				if errors.Is(gErr, domain.ErrNotFound) {
					continue
				}
				return gErr
			}
			lockedTickets[tid] = tk
		}

		for _, c := range candidates {
			tk, exists := lockedTickets[c.ticketID]
			if !exists || tk.EventID != ev.EventID {
				tid := c.ticketID
				res.Rejected = append(res.Rejected, domain.RejectedScan{
					Index:    c.idx,
					TicketID: &tid,
					Reason:   "ticket_not_found",
				})
				continue
			}
			if tk.Status == domain.TicketCancelled {
				tid := c.ticketID
				res.Rejected = append(res.Rejected, domain.RejectedScan{
					Index:    c.idx,
					TicketID: &tid,
					Reason:   "ticket_cancelled",
				})
				continue
			}
			if reason, ok := domain.ValidateBatchScanTime(c.scannedAt, tk.IssuedAt, now); !ok {
				tid := c.ticketID
				res.Rejected = append(res.Rejected, domain.RejectedScan{
					Index:    c.idx,
					TicketID: &tid,
					Reason:   reason,
				})
				continue
			}

			if tk.Status == domain.TicketValid && tk.CheckedInAt == nil {
				updated, uErr := r.CheckInTicketOnline(txCtx, tk.ID, ev.EventID, c.scannedAt, actorUserID, deviceID)
				if uErr != nil {
					return uErr
				}
				lockedTickets[tk.ID] = updated
				res.Accepted++

				if obErr := emitCheckInOutbox(txCtx, r, updated, ev.OrganizationID, actorUserID, deviceID, "batch", correlationID); obErr != nil {
					return obErr
				}
				continue
			}

			// Ticket is already used: resolve duplicate vs earliest-valid-timestamp-wins (R7).
			if tk.CheckedInAt == nil {
				continue
			}
			if tk.CheckinDeviceID != nil && *tk.CheckinDeviceID == deviceID && tk.CheckedInAt.UTC().Equal(c.scannedAt.UTC()) {
				res.Duplicates++
				continue
			}

			conflictID, idErr := newUUIDv7()
			if idErr != nil {
				return idErr
			}
			if c.scannedAt.Before(tk.CheckedInAt.UTC()) {
				updated, repErr := r.ReplaceEarlierCheckIn(txCtx, tk.ID, ev.EventID, c.scannedAt, actorUserID, deviceID, now)
				if repErr != nil {
					return repErr
				}
				lockedTickets[tk.ID] = updated
				winnerDev := deviceID
				if insErr := r.InsertCheckInConflict(txCtx, domain.CheckInConflict{
					ID:              conflictID,
					EventID:         ev.EventID,
					TicketID:        tk.ID,
					DeviceID:        deviceID,
					ScannedAt:       c.scannedAt,
					WinnerScannedAt: c.scannedAt,
					WinnerDeviceID:  &winnerDev,
					Resolution:      domain.ResolutionReplacedWithEarlier,
					RecordedAt:      now,
				}); insErr != nil {
					return insErr
				}
				res.Conflicts++
			} else {
				if insErr := r.InsertCheckInConflict(txCtx, domain.CheckInConflict{
					ID:              conflictID,
					EventID:         ev.EventID,
					TicketID:        tk.ID,
					DeviceID:        deviceID,
					ScannedAt:       c.scannedAt,
					WinnerScannedAt: tk.CheckedInAt.UTC(),
					WinnerDeviceID:  tk.CheckinDeviceID,
					Resolution:      domain.ResolutionKeptExisting,
					RecordedAt:      now,
				}); insErr != nil {
					return insErr
				}
				res.Conflicts++
			}
		}
		return nil
	})
	if err != nil {
		return domain.BatchCheckInResult{}, err
	}

	sort.Slice(res.Rejected, func(i, j int) bool {
		return res.Rejected[i].Index < res.Rejected[j].Index
	})
	return res, nil
}

func (uc *CheckInUseCase) checkInSingleAtomic(
	ctx context.Context,
	actorUserID string,
	ev domain.EventRM,
	ticketID, deviceID, sourceMode, correlationID string,
) (domain.Ticket, error) {
	now := uc.now()
	var checkedIn domain.Ticket

	err := uc.tx.RunCheckInTx(ctx, func(txCtx context.Context, r CheckInRepo) error {
		updated, uErr := r.CheckInTicketOnline(txCtx, ticketID, ev.EventID, now, actorUserID, deviceID)
		if uErr == nil {
			if obErr := emitCheckInOutbox(txCtx, r, updated, ev.OrganizationID, actorUserID, deviceID, sourceMode, correlationID); obErr != nil {
				return obErr
			}
			checkedIn = updated
			return nil
		}
		if !errors.Is(uErr, domain.ErrNotFound) {
			return uErr
		}

		// Atomic conditional UPDATE matched 0 rows: inspect why inside the row lock for exact 404/409 classification.
		existing, gErr := r.GetTicketByIDForUpdate(txCtx, ticketID)
		if gErr != nil {
			return gErr
		}
		if existing.EventID != ev.EventID {
			return domain.ErrNotFound
		}
		if existing.Status == domain.TicketCancelled {
			return &domain.ConflictError{
				Code:    "ticket_cancelled",
				Message: "cancelled tickets cannot be checked in",
			}
		}
		if existing.CheckedInAt != nil {
			return &domain.ConflictError{
				Code:    "already_checked_in",
				Message: fmt.Sprintf("ticket was already checked in at %s", existing.CheckedInAt.UTC().Format(time.RFC3339)),
			}
		}
		return &domain.ConflictError{
			Code:    "ticket_not_valid",
			Message: fmt.Sprintf("ticket in status %s cannot be checked in", existing.Status),
		}
	})
	if err != nil {
		return domain.Ticket{}, err
	}

	full, err := uc.repo.GetTicketByID(ctx, checkedIn.ID)
	if err == nil {
		return full, nil
	}
	return checkedIn, nil
}

func (uc *CheckInUseCase) requireCheckInRole(
	ctx context.Context,
	r CheckInRepo,
	actorUserID, eventID string,
) (domain.EventRM, error) {
	ev, err := r.GetEventRMByID(ctx, eventID)
	if err != nil {
		return domain.EventRM{}, err
	}
	member, err := r.GetOrganizationMemberRM(ctx, ev.OrganizationID, actorUserID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return domain.EventRM{}, domain.ErrForbidden
		}
		return domain.EventRM{}, err
	}
	if !domain.HasMinRole(member.Role, domain.RoleCheckin) {
		return domain.EventRM{}, domain.ErrForbidden
	}
	return ev, nil
}

func emitCheckInOutbox(
	ctx context.Context,
	r CheckInRepo,
	tk domain.Ticket,
	orgID, checkedInBy, deviceID, sourceMode, correlationID string,
) error {
	id, err := newUUIDv7()
	if err != nil {
		return err
	}
	if correlationID == "" {
		correlationID = id
	}
	checkedAt := time.Now().UTC()
	if tk.CheckedInAt != nil {
		checkedAt = tk.CheckedInAt.UTC()
	}
	raw, err := json.Marshal(map[string]any{
		"ticket_id":       tk.ID,
		"registration_id": tk.RegistrationID,
		"event_id":        tk.EventID,
		"organization_id": orgID,
		"ticket_type_id":  tk.TicketTypeID,
		"user_id":         tk.UserID,
		"checked_in_by":   checkedInBy,
		"device_id":       deviceID,
		"source_mode":     sourceMode,
		"checked_in_at":   checkedAt.Format(time.RFC3339Nano),
	})
	if err != nil {
		return fmt.Errorf("marshal ticket.checked_in payload: %w", err)
	}
	return r.InsertOutbox(ctx, OutboxMessage{
		ID:            id,
		EventType:     "ticketing.ticket.checked_in",
		Subject:       "ticket:" + tk.ID,
		CorrelationID: correlationID,
		Payload:       raw,
	})
}
