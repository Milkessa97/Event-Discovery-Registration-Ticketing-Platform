package app

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sort"
	"time"

	"github.com/google/uuid"

	"event-platform/libs/idempotency"
	"event-platform/services/ticketing/internal/domain"
)

const defaultPageLimit = 20

// OutboxMessage holds one domain event persisted atomically inside ticketing's PostgreSQL tx.
type OutboxMessage struct {
	ID            string
	EventType     string
	Subject       string
	CorrelationID string
	Payload       json.RawMessage
}

// IdempotencyClaim represents the result of claiming a request idempotency key inside a tx.
type IdempotencyClaim struct {
	Outcome        idempotency.Outcome
	ResponseStatus int
	ResponseBody   json.RawMessage
}

// TicketTokenSigner produces QR signing key ID and signed payload for issued tickets.
// P1.5 uses NoopTicketTokenSigner; P1.6 swaps in Ed25519 signing against qr_signing_keys.
type TicketTokenSigner interface {
	SignTicket(ticket domain.Ticket) (keyID string, token string, err error)
}

// NoopTicketTokenSigner returns empty QR fields until P1.6 introduces Ed25519 ticket QR signing.
type NoopTicketTokenSigner struct{}

func (NoopTicketTokenSigner) SignTicket(domain.Ticket) (string, string, error) {
	return "", "", nil
}

// RegistrationRepo defines local read-model lookups, registration/ticket persistence,
// idempotency keys, and outbox insertion inside ticketing's PostgreSQL database.
type RegistrationRepo interface {
	GetOrganizationMemberRM(ctx context.Context, orgID, userID string) (domain.OrganizationMemberRM, error)
	GetEventRMByID(ctx context.Context, eventID string) (domain.EventRM, error)
	LockEventRMForUpdate(ctx context.Context, eventID string) (domain.EventRM, error)
	GetUserDisplayNameRM(ctx context.Context, userID string) (string, error)

	GetTicketTypeByIDForUpdate(ctx context.Context, ticketTypeID string) (domain.TicketType, error)
	SumEventCommittedSeats(ctx context.Context, eventID string) (int64, error)
	ReserveTicketTypeSeat(ctx context.Context, ticketTypeID, eventID string, now time.Time) (domain.TicketType, error)
	ReleaseTicketTypeSeat(ctx context.Context, ticketTypeID string, now time.Time) (bool, error)

	GetRegistrationSettings(ctx context.Context, eventID string) (domain.RegistrationSettings, error)
	ListRegistrationQuestions(ctx context.Context, eventID string) ([]domain.RegistrationQuestion, error)

	InsertRegistration(ctx context.Context, reg domain.Registration) (domain.Registration, error)
	GetRegistrationByID(ctx context.Context, regID string) (domain.Registration, error)
	GetRegistrationByIDForUpdate(ctx context.Context, regID string) (domain.Registration, error)
	UpdateRegistrationDecision(ctx context.Context, regID string, status domain.RegistrationStatus, decidedBy string, decidedAt time.Time) (domain.Registration, error)
	CancelRegistration(ctx context.Context, regID string, cancelledAt time.Time) (domain.Registration, error)

	InsertRegistrationAnswers(ctx context.Context, answers []domain.RegistrationAnswer) error
	ListRegistrationAnswersByRegistrationID(ctx context.Context, regID string) ([]domain.RegistrationAnswer, error)
	ListRegistrationAnswersByRegistrationIDs(ctx context.Context, regIDs []string) (map[string][]domain.RegistrationAnswer, error)

	ListMyRegistrations(ctx context.Context, userID string, eventID *string, afterTime *time.Time, afterID string, limit int) ([]domain.Registration, error)
	ListEventRegistrations(ctx context.Context, eventID string, status *domain.RegistrationStatus, ticketTypeID *string, afterTime *time.Time, afterID string, limit int) ([]domain.Registration, error)
	ListEventRegistrationsForExport(ctx context.Context, eventID string, status *domain.RegistrationStatus, ticketTypeID *string) ([]domain.ExportRegistrationRow, error)

	InsertTicket(ctx context.Context, ticket domain.Ticket) (domain.Ticket, error)
	GetTicketByID(ctx context.Context, ticketID string) (domain.Ticket, error)
	ListTicketsByRegistrationIDs(ctx context.Context, regIDs []string) (map[string]domain.Ticket, error)
	GetTicketByRegistrationIDForUpdate(ctx context.Context, regID string) (domain.Ticket, error)
	CancelTicketByRegistrationID(ctx context.Context, regID string, cancelledAt time.Time) (bool, error)
	ListMyTickets(ctx context.Context, userID string, afterTime *time.Time, afterID string, limit int) ([]domain.Ticket, error)

	BeginIdempotency(ctx context.Context, scope, key, operation, requestHash string) (IdempotencyClaim, error)
	CompleteIdempotency(ctx context.Context, scope, key string, status int, body json.RawMessage) error
	InsertOutbox(ctx context.Context, msg OutboxMessage) error
}

// RegistrationTxManager executes registration operations atomically inside one PostgreSQL transaction.
type RegistrationTxManager interface {
	RunRegistrationTx(ctx context.Context, fn func(ctx context.Context, repo RegistrationRepo) error) error
}

// RegistrationUseCase implements P1.5 registrations, approvals, free ticket issuance, and CSV export.
type RegistrationUseCase struct {
	tx     RegistrationTxManager
	repo   RegistrationRepo
	signer TicketTokenSigner
	cfg    CatalogConfig
	logger *slog.Logger
	now    func() time.Time
}

// NewRegistrationUseCase constructs a RegistrationUseCase.
func NewRegistrationUseCase(
	tx RegistrationTxManager,
	repo RegistrationRepo,
	signer TicketTokenSigner,
	cfg CatalogConfig,
) *RegistrationUseCase {
	if signer == nil {
		signer = NoopTicketTokenSigner{}
	}
	if cfg.RegisterUserLimit <= 0 {
		cfg.RegisterUserLimit = 20
	}
	if cfg.RegisterUserWindow <= 0 {
		cfg.RegisterUserWindow = time.Minute
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &RegistrationUseCase{
		tx:     tx,
		repo:   repo,
		signer: signer,
		cfg:    cfg,
		logger: logger,
		now:    func() time.Time { return time.Now().UTC() },
	}
}

// CreateRegistrationInput holds caller inputs for POST /v1/events/{id}/registrations.
type CreateRegistrationInput struct {
	TicketTypeID   string
	HolderName     *string
	Answers        []domain.AnswerInput
	IdempotencyKey string
	CorrelationID  string
	TokenName      string
}

// CreateRegistrationResult holds either a fresh registration+ticket or an idempotent replay.
type CreateRegistrationResult struct {
	Registration domain.Registration
	Ticket       *domain.Ticket
	Replayed     bool
	ReplayStatus int
}

// Register creates an open (confirmed + ticket) or approval/application (submitted) registration.
// Idempotency retries (R2) replay the stored HTTP response; inventory caps (R1) never oversell.
func (uc *RegistrationUseCase) Register(
	ctx context.Context,
	actorUserID, eventID string,
	in CreateRegistrationInput,
) (CreateRegistrationResult, error) {
	if _, err := uuid.Parse(actorUserID); err != nil {
		return CreateRegistrationResult{}, domain.ErrUnauthorized
	}
	if _, err := uuid.Parse(eventID); err != nil {
		return CreateRegistrationResult{}, domain.ErrNotFound
	}
	if _, err := uuid.Parse(in.TicketTypeID); err != nil {
		return CreateRegistrationResult{}, fmt.Errorf("%w: invalid ticket_type_id", domain.ErrValidation)
	}
	if len(in.IdempotencyKey) == 0 || len(in.IdempotencyKey) > 255 {
		return CreateRegistrationResult{}, fmt.Errorf("%w: Idempotency-Key header is required (1..255 chars)", domain.ErrValidation)
	}

	reqHash, err := hashCreateRegistrationRequest(eventID, in)
	if err != nil {
		return CreateRegistrationResult{}, err
	}

	if uc.cfg.Limiter != nil {
		allowed, retryAfter, rErr := uc.cfg.Limiter.Allow(ctx, "registrations_create", actorUserID, uc.cfg.RegisterUserLimit, uc.cfg.RegisterUserWindow)
		if rErr != nil {
			uc.logger.WarnContext(ctx, "rate limiter unavailable; failing open", slog.String("route", "registrations_create"), slog.Any("error", rErr))
		} else if !allowed {
			return CreateRegistrationResult{}, &domain.RateLimitError{RetryAfter: retryAfter}
		}
	}

	scope := "user:" + actorUserID + ":event:" + eventID
	now := uc.now()

	var result CreateRegistrationResult
	err = uc.tx.RunRegistrationTx(ctx, func(txCtx context.Context, r RegistrationRepo) error {
		claim, cErr := r.BeginIdempotency(txCtx, scope, in.IdempotencyKey, "create_registration", reqHash)
		if cErr != nil {
			if errors.Is(cErr, idempotency.ErrRequestMismatch) {
				return &domain.ConflictError{
					Code:    "idempotency_mismatch",
					Message: "Idempotency-Key was already used with a different registration payload",
				}
			}
			if errors.Is(cErr, idempotency.ErrInProgress) {
				return &domain.ConflictError{
					Code:    "idempotency_in_progress",
					Message: "A matching registration request is currently in progress",
				}
			}
			return cErr
		}
		if claim.Outcome == idempotency.OutcomeReplay {
			snapReg, snapTicket, decErr := decodeIdempotentRegistrationResult(claim.ResponseBody)
			if decErr != nil {
				return decErr
			}
			result = CreateRegistrationResult{
				Registration: snapReg,
				Ticket:       snapTicket,
				Replayed:     true,
				ReplayStatus: claim.ResponseStatus,
			}
			return nil
		}

		ev, evErr := r.LockEventRMForUpdate(txCtx, eventID)
		if evErr != nil {
			return evErr
		}
		if ev.Status == domain.EventDraft {
			if _, mErr := r.GetOrganizationMemberRM(txCtx, ev.OrganizationID, actorUserID); mErr != nil {
				if errors.Is(mErr, domain.ErrNotFound) {
					return domain.ErrNotFound
				}
				return mErr
			}
			return &domain.ConflictError{
				Code:    "event_not_published",
				Message: "registrations are only allowed for published events",
			}
		}
		if ev.Status != domain.EventPublished {
			return &domain.ConflictError{
				Code:    "event_not_published",
				Message: fmt.Sprintf("event is %s and not accepting registrations", ev.Status),
			}
		}

		tt, ttErr := r.GetTicketTypeByIDForUpdate(txCtx, in.TicketTypeID)
		if ttErr != nil {
			return ttErr
		}
		if tt.EventID != ev.EventID {
			return domain.ErrNotFound
		}
		if !uc.cfg.AllowPaidTickets && tt.Price.AmountMinor > 0 {
			return &domain.ConflictError{
				Code:    "paid_tickets_disabled",
				Message: "paid ticket registration is not enabled until payment integration (P2)",
			}
		}
		if tt.SalesStart != nil && now.Before(*tt.SalesStart) {
			return &domain.ConflictError{
				Code:    "sales_not_started",
				Message: "ticket sales have not started yet for this tier",
			}
		}
		if tt.SalesEnd != nil && now.After(*tt.SalesEnd) {
			return &domain.ConflictError{
				Code:    "sales_ended",
				Message: "ticket sales have ended for this tier",
			}
		}

		questions, qErr := r.ListRegistrationQuestions(txCtx, ev.EventID)
		if qErr != nil {
			return qErr
		}
		cleanAnswers, aErr := domain.ValidateRegistrationAnswers(questions, in.Answers, now)
		if aErr != nil {
			return aErr
		}

		settings, sErr := r.GetRegistrationSettings(txCtx, ev.EventID)
		if sErr != nil {
			if errors.Is(sErr, domain.ErrNotFound) {
				settings = domain.RegistrationSettings{
					EventID: ev.EventID,
					Mode:    domain.ModeOpen,
				}
			} else {
				return sErr
			}
		}

		profileName, _ := r.GetUserDisplayNameRM(txCtx, actorUserID)
		holderName, hErr := domain.NormalizeHolderName(in.HolderName, profileName, in.TokenName)
		if hErr != nil {
			return hErr
		}

		regID, idErr := newUUIDv7()
		if idErr != nil {
			return idErr
		}

		for i := range cleanAnswers {
			cleanAnswers[i].RegistrationID = regID
		}

		reg := domain.Registration{
			ID:           regID,
			EventID:      ev.EventID,
			TicketTypeID: tt.ID,
			UserID:       actorUserID,
			HolderName:   holderName,
			CreatedAt:    now,
			UpdatedAt:    now,
		}

		var ticketPtr *domain.Ticket
		if settings.Mode == domain.ModeOpen {
			if settings.EventCapacity != nil {
				committed, sumErr := r.SumEventCommittedSeats(txCtx, ev.EventID)
				if sumErr != nil {
					return sumErr
				}
				if committed+1 > int64(*settings.EventCapacity) {
					return &domain.ConflictError{
						Code:    "sold_out",
						Message: "event capacity is sold out",
					}
				}
			}

			if _, resErr := r.ReserveTicketTypeSeat(txCtx, tt.ID, ev.EventID, now); resErr != nil {
				return resErr
			}

			reg.Status = domain.RegConfirmed
			reg.DecidedAt = &now
			savedReg, insErr := r.InsertRegistration(txCtx, reg)
			if insErr != nil {
				return insErr
			}
			savedReg.TicketTypeName = tt.Name
			savedReg.EventTitle = ev.Title
			savedReg.EventSlug = ev.Slug
			savedReg.EventStartsAt = ev.StartsAt

			if ansErr := r.InsertRegistrationAnswers(txCtx, cleanAnswers); ansErr != nil {
				return ansErr
			}

			issuedTicket, tkErr := uc.issueTicketForRegistration(txCtx, r, savedReg, ev, tt, in.CorrelationID, now)
			if tkErr != nil {
				return tkErr
			}
			savedReg.TicketID = &issuedTicket.ID
			ticketPtr = &issuedTicket
			reg = savedReg

			if obErr := emitTicketingOutbox(txCtx, r, "ticketing.registration.confirmed", "registration:"+savedReg.ID, in.CorrelationID, map[string]any{
				"registration_id": savedReg.ID,
				"event_id":        savedReg.EventID,
				"organization_id": ev.OrganizationID,
				"ticket_type_id":  savedReg.TicketTypeID,
				"user_id":         savedReg.UserID,
				"ticket_id":       issuedTicket.ID,
				"confirmed_at":    now.Format(time.RFC3339Nano),
			}); obErr != nil {
				return obErr
			}
		} else {
			reg.Status = domain.RegSubmitted
			savedReg, insErr := r.InsertRegistration(txCtx, reg)
			if insErr != nil {
				return insErr
			}
			savedReg.TicketTypeName = tt.Name
			savedReg.EventTitle = ev.Title
			savedReg.EventSlug = ev.Slug
			savedReg.EventStartsAt = ev.StartsAt

			if ansErr := r.InsertRegistrationAnswers(txCtx, cleanAnswers); ansErr != nil {
				return ansErr
			}
			reg = savedReg

			if obErr := emitTicketingOutbox(txCtx, r, "ticketing.registration.submitted", "registration:"+savedReg.ID, in.CorrelationID, map[string]any{
				"registration_id": savedReg.ID,
				"event_id":        savedReg.EventID,
				"organization_id": ev.OrganizationID,
				"ticket_type_id":  savedReg.TicketTypeID,
				"user_id":         savedReg.UserID,
				"status":          string(domain.RegSubmitted),
				"submitted_at":    now.Format(time.RFC3339Nano),
			}); obErr != nil {
				return obErr
			}
		}

		// Record cached response payload inside the same transaction for R2 retries.
		encoded, encErr := encodeIdempotentRegistrationResult(reg, ticketPtr)
		if encErr != nil {
			return encErr
		}
		if compErr := r.CompleteIdempotency(txCtx, scope, in.IdempotencyKey, 201, encoded); compErr != nil {
			return compErr
		}
		result = CreateRegistrationResult{
			Registration: reg,
			Ticket:       ticketPtr,
		}
		return nil
	})
	if err != nil {
		return CreateRegistrationResult{}, err
	}
	return result, nil
}

// BulkDecide applies approve, reject, or waitlist to submitted/waitlisted registrations atomically (staff+).
func (uc *RegistrationUseCase) BulkDecide(
	ctx context.Context,
	actorUserID, eventID, rawAction string,
	rawRegIDs []string,
	correlationID string,
) ([]domain.Registration, []domain.Ticket, error) {
	if _, err := uuid.Parse(actorUserID); err != nil {
		return nil, nil, domain.ErrUnauthorized
	}
	if _, err := uuid.Parse(eventID); err != nil {
		return nil, nil, domain.ErrNotFound
	}
	action, err := domain.ParseDecisionAction(rawAction)
	if err != nil {
		return nil, nil, err
	}
	if len(rawRegIDs) == 0 || len(rawRegIDs) > 100 {
		return nil, nil, fmt.Errorf("%w: registration_ids must contain 1..100 IDs", domain.ErrValidation)
	}

	seen := make(map[string]struct{}, len(rawRegIDs))
	regIDs := make([]string, 0, len(rawRegIDs))
	for _, id := range rawRegIDs {
		if _, pErr := uuid.Parse(id); pErr != nil {
			return nil, nil, fmt.Errorf("%w: invalid registration_id %q", domain.ErrValidation, id)
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		regIDs = append(regIDs, id)
	}
	// Lock registrations in deterministic UUID order to prevent deadlocks across concurrent organizer batches.
	sort.Strings(regIDs)

	now := uc.now()
	var outRegs []domain.Registration
	var outTickets []domain.Ticket

	err = uc.tx.RunRegistrationTx(ctx, func(txCtx context.Context, r RegistrationRepo) error {
		ev, evErr := r.LockEventRMForUpdate(txCtx, eventID)
		if evErr != nil {
			return evErr
		}
		member, mErr := r.GetOrganizationMemberRM(txCtx, ev.OrganizationID, actorUserID)
		if mErr != nil {
			if errors.Is(mErr, domain.ErrNotFound) {
				return domain.ErrForbidden
			}
			return mErr
		}
		if !domain.HasMinRole(member.Role, domain.RoleStaff) {
			return domain.ErrForbidden
		}
		if action == domain.DecisionApprove && ev.Status != domain.EventPublished && ev.Status != domain.EventClosed {
			return &domain.ConflictError{
				Code:    "event_not_published",
				Message: fmt.Sprintf("cannot approve registrations while event status is %s", ev.Status),
			}
		}

		lockedRegs := make([]domain.Registration, 0, len(regIDs))
		tierSet := make(map[string]struct{})
		for _, rid := range regIDs {
			reg, rErr := r.GetRegistrationByIDForUpdate(txCtx, rid)
			if rErr != nil {
				return rErr
			}
			if reg.EventID != ev.EventID {
				return domain.ErrNotFound
			}
			if _, stErr := domain.CanDecideRegistration(reg.Status, action); stErr != nil {
				return stErr
			}
			lockedRegs = append(lockedRegs, reg)
			tierSet[reg.TicketTypeID] = struct{}{}
		}

		tierIDs := make([]string, 0, len(tierSet))
		for tid := range tierSet {
			tierIDs = append(tierIDs, tid)
		}
		sort.Strings(tierIDs)

		tiers := make(map[string]domain.TicketType, len(tierIDs))
		for _, tid := range tierIDs {
			tt, ttErr := r.GetTicketTypeByIDForUpdate(txCtx, tid)
			if ttErr != nil {
				return ttErr
			}
			if action == domain.DecisionApprove && !uc.cfg.AllowPaidTickets && tt.Price.AmountMinor > 0 {
				return &domain.ConflictError{
					Code:    "paid_tickets_disabled",
					Message: "paid ticket approval is not enabled until payment integration (P2)",
				}
			}
			tiers[tid] = tt
		}

		if action == domain.DecisionApprove {
			settings, sErr := r.GetRegistrationSettings(txCtx, ev.EventID)
			if sErr != nil && !errors.Is(sErr, domain.ErrNotFound) {
				return sErr
			}
			if sErr == nil && settings.EventCapacity != nil {
				committed, sumErr := r.SumEventCommittedSeats(txCtx, ev.EventID)
				if sumErr != nil {
					return sumErr
				}
				if committed+int64(len(lockedRegs)) > int64(*settings.EventCapacity) {
					return &domain.ConflictError{
						Code:    "sold_out",
						Message: "not enough remaining event capacity for requested approvals",
					}
				}
			}
		}

		outRegs = make([]domain.Registration, 0, len(lockedRegs))
		outTickets = make([]domain.Ticket, 0, len(lockedRegs))

		for _, reg := range lockedRegs {
			targetStatus, stErr := domain.CanDecideRegistration(reg.Status, action)
			if stErr != nil {
				return stErr
			}
			tt := tiers[reg.TicketTypeID]

			if action == domain.DecisionApprove {
				if _, resErr := r.ReserveTicketTypeSeat(txCtx, tt.ID, ev.EventID, now); resErr != nil {
					return resErr
				}
			}

			updatedReg, upErr := r.UpdateRegistrationDecision(txCtx, reg.ID, targetStatus, actorUserID, now)
			if upErr != nil {
				return upErr
			}
			updatedReg.TicketTypeName = tt.Name
			updatedReg.EventTitle = ev.Title
			updatedReg.EventSlug = ev.Slug
			updatedReg.EventStartsAt = ev.StartsAt

			if obErr := emitTicketingOutbox(txCtx, r, "ticketing.registration.decided", "registration:"+updatedReg.ID, correlationID, map[string]any{
				"registration_id": updatedReg.ID,
				"event_id":        updatedReg.EventID,
				"organization_id": ev.OrganizationID,
				"ticket_type_id":  updatedReg.TicketTypeID,
				"user_id":         updatedReg.UserID,
				"decision":        string(action),
				"status":          string(targetStatus),
				"decided_by":      actorUserID,
				"decided_at":      now.Format(time.RFC3339Nano),
			}); obErr != nil {
				return obErr
			}

			if action == domain.DecisionApprove {
				issuedTicket, tkErr := uc.issueTicketForRegistration(txCtx, r, updatedReg, ev, tt, correlationID, now)
				if tkErr != nil {
					return tkErr
				}
				updatedReg.TicketID = &issuedTicket.ID
				outTickets = append(outTickets, issuedTicket)

				if obErr := emitTicketingOutbox(txCtx, r, "ticketing.registration.confirmed", "registration:"+updatedReg.ID, correlationID, map[string]any{
					"registration_id": updatedReg.ID,
					"event_id":        updatedReg.EventID,
					"organization_id": ev.OrganizationID,
					"ticket_type_id":  updatedReg.TicketTypeID,
					"user_id":         updatedReg.UserID,
					"ticket_id":       issuedTicket.ID,
					"confirmed_at":    now.Format(time.RFC3339Nano),
				}); obErr != nil {
					return obErr
				}
			}

			outRegs = append(outRegs, updatedReg)
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return outRegs, outTickets, nil
}

// CancelMyRegistration cancels an attendee's own free registration, releasing the seat and voiding any ticket.
func (uc *RegistrationUseCase) CancelMyRegistration(ctx context.Context, actorUserID, regID, correlationID string) error {
	if _, err := uuid.Parse(actorUserID); err != nil {
		return domain.ErrUnauthorized
	}
	if _, err := uuid.Parse(regID); err != nil {
		return domain.ErrNotFound
	}
	now := uc.now()

	return uc.tx.RunRegistrationTx(ctx, func(txCtx context.Context, r RegistrationRepo) error {
		reg, err := r.GetRegistrationByIDForUpdate(txCtx, regID)
		if err != nil {
			return err
		}
		if reg.UserID != actorUserID {
			return domain.ErrForbidden
		}
		if reg.Status != domain.RegSubmitted && reg.Status != domain.RegConfirmed && reg.Status != domain.RegWaitlisted {
			return &domain.ConflictError{
				Code:    "invalid_state",
				Message: fmt.Sprintf("registration cannot be cancelled from status %s", reg.Status),
			}
		}

		ev, evErr := r.GetEventRMByID(txCtx, reg.EventID)
		if evErr != nil {
			return evErr
		}

		if reg.Status == domain.RegConfirmed {
			tt, ttErr := r.GetTicketTypeByIDForUpdate(txCtx, reg.TicketTypeID)
			if ttErr != nil {
				return ttErr
			}
			if !uc.cfg.AllowPaidTickets && tt.Price.AmountMinor > 0 {
				return &domain.ConflictError{
					Code:    "paid_refund_required",
					Message: "paid ticket cancellations require refund processing",
				}
			}

			tk, tkErr := r.GetTicketByRegistrationIDForUpdate(txCtx, reg.ID)
			if tkErr != nil && !errors.Is(tkErr, domain.ErrNotFound) {
				return tkErr
			}
			if tkErr == nil {
				if tk.Status == domain.TicketUsed || tk.CheckedInAt != nil {
					return &domain.ConflictError{
						Code:    "ticket_already_used",
						Message: "cannot cancel a registration whose ticket has already checked in",
					}
				}
				if _, cErr := r.CancelTicketByRegistrationID(txCtx, reg.ID, now); cErr != nil {
					return cErr
				}
			}

			released, relErr := r.ReleaseTicketTypeSeat(txCtx, reg.TicketTypeID, now)
			if relErr != nil {
				return relErr
			}
			if !released {
				return &domain.ConflictError{
					Code:    "seat_release_failed",
					Message: "ticket tier sold count is already zero",
				}
			}
		}

		if _, cErr := r.CancelRegistration(txCtx, reg.ID, now); cErr != nil {
			return cErr
		}

		return emitTicketingOutbox(txCtx, r, "ticketing.registration.cancelled", "registration:"+reg.ID, correlationID, map[string]any{
			"registration_id": reg.ID,
			"event_id":        reg.EventID,
			"organization_id": ev.OrganizationID,
			"ticket_type_id":  reg.TicketTypeID,
			"user_id":         reg.UserID,
			"previous_status": string(reg.Status),
			"cancelled_at":    now.Format(time.RFC3339Nano),
		})
	})
}

// ListMyRegistrations lists the caller's registrations with cursor pagination and answers.
func (uc *RegistrationUseCase) ListMyRegistrations(
	ctx context.Context,
	actorUserID string,
	eventID *string,
	afterTime *time.Time,
	afterID string,
	limit int,
) ([]domain.RegistrationDetails, *time.Time, *string, error) {
	if _, err := uuid.Parse(actorUserID); err != nil {
		return nil, nil, nil, domain.ErrUnauthorized
	}
	if eventID != nil {
		if _, err := uuid.Parse(*eventID); err != nil {
			return nil, nil, nil, fmt.Errorf("%w: invalid event_id", domain.ErrValidation)
		}
	}
	limit = clampPageLimit(limit)

	regs, err := uc.repo.ListMyRegistrations(ctx, actorUserID, eventID, afterTime, afterID, limit+1)
	if err != nil {
		return nil, nil, nil, err
	}
	return uc.buildRegistrationPage(ctx, regs, limit)
}

// GetRegistration returns registration details + answers for either the registrant or org staff+.
func (uc *RegistrationUseCase) GetRegistration(ctx context.Context, actorUserID, regID string) (domain.RegistrationDetails, error) {
	if _, err := uuid.Parse(actorUserID); err != nil {
		return domain.RegistrationDetails{}, domain.ErrUnauthorized
	}
	if _, err := uuid.Parse(regID); err != nil {
		return domain.RegistrationDetails{}, domain.ErrNotFound
	}
	reg, err := uc.repo.GetRegistrationByID(ctx, regID)
	if err != nil {
		return domain.RegistrationDetails{}, err
	}

	if reg.UserID != actorUserID {
		ev, evErr := uc.repo.GetEventRMByID(ctx, reg.EventID)
		if evErr != nil {
			return domain.RegistrationDetails{}, evErr
		}
		member, mErr := uc.repo.GetOrganizationMemberRM(ctx, ev.OrganizationID, actorUserID)
		if mErr != nil {
			if errors.Is(mErr, domain.ErrNotFound) {
				return domain.RegistrationDetails{}, domain.ErrForbidden
			}
			return domain.RegistrationDetails{}, mErr
		}
		if !domain.HasMinRole(member.Role, domain.RoleStaff) {
			return domain.RegistrationDetails{}, domain.ErrForbidden
		}
	}

	answers, err := uc.repo.ListRegistrationAnswersByRegistrationID(ctx, reg.ID)
	if err != nil {
		return domain.RegistrationDetails{}, err
	}
	var ticketPtr *domain.Ticket
	if reg.TicketID != nil {
		tk, tErr := uc.repo.GetTicketByID(ctx, *reg.TicketID)
		if tErr == nil {
			ticketPtr = &tk
		} else if !errors.Is(tErr, domain.ErrNotFound) {
			return domain.RegistrationDetails{}, tErr
		}
	}
	return domain.RegistrationDetails{
		Registration: reg,
		Answers:      answers,
		Ticket:       ticketPtr,
	}, nil
}

// ListEventRegistrations lists registrations and applicant answers for org staff+.
func (uc *RegistrationUseCase) ListEventRegistrations(
	ctx context.Context,
	actorUserID, eventID string,
	status *domain.RegistrationStatus,
	ticketTypeID *string,
	afterTime *time.Time,
	afterID string,
	limit int,
) ([]domain.RegistrationDetails, *time.Time, *string, error) {
	if _, err := uuid.Parse(actorUserID); err != nil {
		return nil, nil, nil, domain.ErrUnauthorized
	}
	if _, err := uc.requireStaffForEvent(ctx, actorUserID, eventID); err != nil {
		return nil, nil, nil, err
	}
	if ticketTypeID != nil {
		if _, err := uuid.Parse(*ticketTypeID); err != nil {
			return nil, nil, nil, fmt.Errorf("%w: invalid ticket_type_id", domain.ErrValidation)
		}
	}
	limit = clampPageLimit(limit)

	regs, err := uc.repo.ListEventRegistrations(ctx, eventID, status, ticketTypeID, afterTime, afterID, limit+1)
	if err != nil {
		return nil, nil, nil, err
	}
	return uc.buildRegistrationPage(ctx, regs, limit)
}

// PrepareEventRegistrationsExport verifies staff+ access, loads matching rows and answers,
// and returns a streaming CSV writer callback so HTTP handlers can write headers safely after DB checks succeed.
func (uc *RegistrationUseCase) PrepareEventRegistrationsExport(
	ctx context.Context,
	actorUserID, eventID string,
	status *domain.RegistrationStatus,
	ticketTypeID *string,
) (func(io.Writer) error, error) {
	if _, err := uuid.Parse(actorUserID); err != nil {
		return nil, domain.ErrUnauthorized
	}
	if _, err := uc.requireStaffForEvent(ctx, actorUserID, eventID); err != nil {
		return nil, err
	}
	if ticketTypeID != nil {
		if _, err := uuid.Parse(*ticketTypeID); err != nil {
			return nil, fmt.Errorf("%w: invalid ticket_type_id", domain.ErrValidation)
		}
	}

	questions, err := uc.repo.ListRegistrationQuestions(ctx, eventID)
	if err != nil {
		return nil, err
	}
	rows, err := uc.repo.ListEventRegistrationsForExport(ctx, eventID, status, ticketTypeID)
	if err != nil {
		return nil, err
	}

	regIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		regIDs = append(regIDs, row.RegistrationID)
	}
	answersByReg, err := uc.repo.ListRegistrationAnswersByRegistrationIDs(ctx, regIDs)
	if err != nil {
		return nil, err
	}

	return func(dst io.Writer) error {
		w := csv.NewWriter(dst)

		headers := []string{
			"registration_id",
			"holder_name",
			"ticket_type",
			"status",
			"ticket_status",
			"checked_in_at",
			"created_at",
			"decided_at",
			"cancelled_at",
		}
		for _, q := range questions {
			headers = append(headers, domain.SanitizeCSVCell("answer: "+q.Label))
		}
		if err := w.Write(headers); err != nil {
			return err
		}

		for i, row := range rows {
			answerMap := make(map[string]string)
			for _, a := range answersByReg[row.RegistrationID] {
				answerMap[a.QuestionID] = a.Value
			}

			ticketStatus := ""
			if row.TicketStatus != nil {
				ticketStatus = string(*row.TicketStatus)
			}
			record := []string{
				domain.SanitizeCSVCell(row.RegistrationID),
				domain.SanitizeCSVCell(row.HolderName),
				domain.SanitizeCSVCell(row.TicketTypeName),
				domain.SanitizeCSVCell(string(row.Status)),
				domain.SanitizeCSVCell(ticketStatus),
				formatOptTimeCSV(row.CheckedInAt),
				row.CreatedAt.UTC().Format(time.RFC3339),
				formatOptTimeCSV(row.DecidedAt),
				formatOptTimeCSV(row.CancelledAt),
			}
			for _, q := range questions {
				record = append(record, domain.SanitizeCSVCell(answerMap[q.ID]))
			}
			if err := w.Write(record); err != nil {
				return err
			}
			if (i+1)%250 == 0 {
				w.Flush()
				if err := w.Error(); err != nil {
					return err
				}
			}
		}
		w.Flush()
		return w.Error()
	}, nil
}

// ListMyTickets lists issued tickets belonging to the authenticated caller.
func (uc *RegistrationUseCase) ListMyTickets(
	ctx context.Context,
	actorUserID string,
	afterTime *time.Time,
	afterID string,
	limit int,
) ([]domain.Ticket, *time.Time, *string, error) {
	if _, err := uuid.Parse(actorUserID); err != nil {
		return nil, nil, nil, domain.ErrUnauthorized
	}
	limit = clampPageLimit(limit)
	items, err := uc.repo.ListMyTickets(ctx, actorUserID, afterTime, afterID, limit+1)
	if err != nil {
		return nil, nil, nil, err
	}
	if len(items) > limit {
		items = items[:limit]
		last := items[len(items)-1]
		t := last.IssuedAt.UTC()
		id := last.ID
		return items, &t, &id, nil
	}
	return items, nil, nil, nil
}

// GetTicket fetches a single ticket only for the owning ticket holder.
func (uc *RegistrationUseCase) GetTicket(ctx context.Context, actorUserID, ticketID string) (domain.Ticket, error) {
	if _, err := uuid.Parse(actorUserID); err != nil {
		return domain.Ticket{}, domain.ErrUnauthorized
	}
	if _, err := uuid.Parse(ticketID); err != nil {
		return domain.Ticket{}, domain.ErrNotFound
	}
	tk, err := uc.repo.GetTicketByID(ctx, ticketID)
	if err != nil {
		return domain.Ticket{}, err
	}
	if tk.UserID != actorUserID {
		return domain.Ticket{}, domain.ErrForbidden
	}
	return tk, nil
}

func (uc *RegistrationUseCase) requireStaffForEvent(ctx context.Context, actorUserID, eventID string) (domain.EventRM, error) {
	ev, err := uc.repo.GetEventRMByID(ctx, eventID)
	if err != nil {
		return domain.EventRM{}, err
	}
	member, err := uc.repo.GetOrganizationMemberRM(ctx, ev.OrganizationID, actorUserID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return domain.EventRM{}, domain.ErrForbidden
		}
		return domain.EventRM{}, err
	}
	if !domain.HasMinRole(member.Role, domain.RoleStaff) {
		return domain.EventRM{}, domain.ErrForbidden
	}
	return ev, nil
}

func (uc *RegistrationUseCase) issueTicketForRegistration(
	ctx context.Context,
	r RegistrationRepo,
	reg domain.Registration,
	ev domain.EventRM,
	tt domain.TicketType,
	correlationID string,
	now time.Time,
) (domain.Ticket, error) {
	ticketID, err := newUUIDv7()
	if err != nil {
		return domain.Ticket{}, err
	}
	tk := domain.Ticket{
		ID:             ticketID,
		RegistrationID: reg.ID,
		EventID:        ev.EventID,
		TicketTypeID:   tt.ID,
		TicketTypeName: tt.Name,
		EventTitle:     ev.Title,
		EventSlug:      ev.Slug,
		EventStartsAt:  ev.StartsAt,
		EventEndsAt:    ev.EndsAt,
		EventTimezone:  ev.Timezone,
		UserID:         reg.UserID,
		HolderName:     reg.HolderName,
		Status:         domain.TicketValid,
		IssuedAt:       now,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	keyID, token, sErr := uc.signer.SignTicket(tk)
	if sErr != nil {
		return domain.Ticket{}, fmt.Errorf("sign ticket token: %w", sErr)
	}
	tk.QRKeyID = keyID
	tk.QRToken = token

	saved, err := r.InsertTicket(ctx, tk)
	if err != nil {
		return domain.Ticket{}, err
	}
	saved.TicketTypeName = tt.Name
	saved.EventTitle = ev.Title
	saved.EventSlug = ev.Slug
	saved.EventStartsAt = ev.StartsAt
	saved.EventEndsAt = ev.EndsAt
	saved.EventTimezone = ev.Timezone

	if obErr := emitTicketingOutbox(ctx, r, "ticketing.ticket.issued", "ticket:"+saved.ID, correlationID, map[string]any{
		"ticket_id":       saved.ID,
		"registration_id": saved.RegistrationID,
		"event_id":        saved.EventID,
		"organization_id": ev.OrganizationID,
		"ticket_type_id":  saved.TicketTypeID,
		"user_id":         saved.UserID,
		"issued_at":       now.Format(time.RFC3339Nano),
	}); obErr != nil {
		return domain.Ticket{}, obErr
	}
	return saved, nil
}

func (uc *RegistrationUseCase) buildRegistrationPage(
	ctx context.Context,
	regs []domain.Registration,
	limit int,
) ([]domain.RegistrationDetails, *time.Time, *string, error) {
	var nextTime *time.Time
	var nextID *string
	if len(regs) > limit {
		regs = regs[:limit]
		last := regs[len(regs)-1]
		t := last.CreatedAt.UTC()
		id := last.ID
		nextTime = &t
		nextID = &id
	}

	regIDs := make([]string, 0, len(regs))
	for _, r := range regs {
		regIDs = append(regIDs, r.ID)
	}
	answersMap, err := uc.repo.ListRegistrationAnswersByRegistrationIDs(ctx, regIDs)
	if err != nil {
		return nil, nil, nil, err
	}
	ticketsMap, err := uc.repo.ListTicketsByRegistrationIDs(ctx, regIDs)
	if err != nil {
		return nil, nil, nil, err
	}

	out := make([]domain.RegistrationDetails, 0, len(regs))
	for _, reg := range regs {
		var tkPtr *domain.Ticket
		if tk, ok := ticketsMap[reg.ID]; ok {
			copyTk := tk
			tkPtr = &copyTk
		}
		out = append(out, domain.RegistrationDetails{
			Registration: reg,
			Answers:      answersMap[reg.ID],
			Ticket:       tkPtr,
		})
	}
	return out, nextTime, nextID, nil
}

func emitTicketingOutbox(
	ctx context.Context,
	r RegistrationRepo,
	eventType, subject, correlationID string,
	payload any,
) error {
	id, err := newUUIDv7()
	if err != nil {
		return err
	}
	if correlationID == "" {
		correlationID = id
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal %s outbox payload: %w", eventType, err)
	}
	return r.InsertOutbox(ctx, OutboxMessage{
		ID:            id,
		EventType:     eventType,
		Subject:       subject,
		CorrelationID: correlationID,
		Payload:       raw,
	})
}

func hashCreateRegistrationRequest(eventID string, in CreateRegistrationInput) (string, error) {
	holder := ""
	if in.HolderName != nil {
		holder = *in.HolderName
	}
	answersSorted := make([]domain.AnswerInput, len(in.Answers))
	copy(answersSorted, in.Answers)
	sort.Slice(answersSorted, func(i, j int) bool {
		return answersSorted[i].QuestionID < answersSorted[j].QuestionID
	})
	rawAnswers, err := json.Marshal(answersSorted)
	if err != nil {
		return "", err
	}
	return idempotency.HashRequest(
		[]byte(eventID),
		[]byte(in.TicketTypeID),
		[]byte(holder),
		rawAnswers,
	), nil
}

type idempotentRegistrationSnapshot struct {
	Registration domain.Registration `json:"registration"`
	Ticket       *domain.Ticket      `json:"ticket,omitempty"`
}

func encodeIdempotentRegistrationResult(reg domain.Registration, ticket *domain.Ticket) (json.RawMessage, error) {
	raw, err := json.Marshal(idempotentRegistrationSnapshot{
		Registration: reg,
		Ticket:       ticket,
	})
	if err != nil {
		return nil, fmt.Errorf("encode idempotency snapshot: %w", err)
	}
	return raw, nil
}

func decodeIdempotentRegistrationResult(raw json.RawMessage) (domain.Registration, *domain.Ticket, error) {
	var snap idempotentRegistrationSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return domain.Registration{}, nil, fmt.Errorf("decode idempotency snapshot: %w", err)
	}
	return snap.Registration, snap.Ticket, nil
}

func clampPageLimit(limit int) int {
	if limit <= 0 {
		return defaultPageLimit
	}
	if limit > 100 {
		return 100
	}
	return limit
}

func formatOptTimeCSV(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
