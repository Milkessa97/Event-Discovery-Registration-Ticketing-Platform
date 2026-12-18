package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"event-platform/services/ticketing/internal/domain"
)

// CatalogRepo defines local read-model authorization lookups and catalog persistence for ticketing.
type CatalogRepo interface {
	GetOrganizationRMByID(ctx context.Context, orgID string) (domain.OrganizationRM, error)
	GetOrganizationMemberRM(ctx context.Context, orgID, userID string) (domain.OrganizationMemberRM, error)
	GetEventRMByID(ctx context.Context, eventID string) (domain.EventRM, error)

	ListTicketTypesByEvent(ctx context.Context, eventID string) ([]domain.TicketType, error)
	GetTicketTypeByIDForUpdate(ctx context.Context, ticketTypeID string) (domain.TicketType, error)
	InsertTicketType(ctx context.Context, tt domain.TicketType) (domain.TicketType, error)
	UpdateTicketType(ctx context.Context, tt domain.TicketType) (domain.TicketType, error)
	DeleteTicketTypeIfUnused(ctx context.Context, ticketTypeID string) (bool, error)

	GetRegistrationSettings(ctx context.Context, eventID string) (domain.RegistrationSettings, error)
	UpsertRegistrationSettings(ctx context.Context, settings domain.RegistrationSettings) (domain.RegistrationSettings, error)

	ListRegistrationQuestions(ctx context.Context, eventID string) ([]domain.RegistrationQuestion, error)
	ReplaceRegistrationQuestions(ctx context.Context, eventID string, questions []domain.RegistrationQuestion) ([]domain.RegistrationQuestion, error)
}

// CatalogTxManager runs catalog mutations inside a single PostgreSQL transaction.
type CatalogTxManager interface {
	RunInTx(ctx context.Context, fn func(ctx context.Context, repo CatalogRepo) error) error
}

// RateLimiter checks per-route request throttles (implemented by Redis in production/Compose).
type RateLimiter interface {
	Allow(ctx context.Context, route, subject string, limit int, window time.Duration) (allowed bool, retryAfter time.Duration, err error)
}

// CatalogConfig configures P1 free-flow vs P2 paid-ticket behavior and optional request throttling.
type CatalogConfig struct {
	AllowPaidTickets   bool
	Limiter            RateLimiter
	RegisterUserLimit  int
	RegisterUserWindow time.Duration
	Logger             *slog.Logger
}

// CreateTicketTypeInput holds validated request inputs for creating a ticket type.
type CreateTicketTypeInput struct {
	Name             string
	Description      *string
	PriceAmountMinor *int64
	Currency         *string
	Capacity         *int32
	SalesStartAt     *time.Time
	SalesEndAt       *time.Time
	Position         *int32
}

// UpdateTicketTypeInput holds partial update fields for PATCH /v1/ticket-types/{id}.
type UpdateTicketTypeInput struct {
	Name             *string
	Description      *string
	PriceAmountMinor *int64
	Currency         *string
	Capacity         *int32
	SalesStartAt     *time.Time
	SalesEndAt       *time.Time
	Position         *int32
}

// CatalogUseCase manages ticket types, registration settings, and questions with org-scoped RBAC.
type CatalogUseCase struct {
	tx   CatalogTxManager
	repo CatalogRepo
	cfg  CatalogConfig
	now  func() time.Time
}

// NewCatalogUseCase constructs a CatalogUseCase.
func NewCatalogUseCase(tx CatalogTxManager, repo CatalogRepo, cfg CatalogConfig) *CatalogUseCase {
	return &CatalogUseCase{
		tx:   tx,
		repo: repo,
		cfg:  cfg,
		now:  func() time.Time { return time.Now().UTC() },
	}
}

// ListPublicTicketTypes returns ticket tiers for an event without exposing raw remaining counts.
// Draft events are hidden from non-members (404).
func (uc *CatalogUseCase) ListPublicTicketTypes(ctx context.Context, viewerUserID, eventID string) ([]domain.TicketType, domain.EventRM, error) {
	ev, err := uc.ensureReadableEvent(ctx, viewerUserID, eventID)
	if err != nil {
		return nil, domain.EventRM{}, err
	}
	items, err := uc.repo.ListTicketTypesByEvent(ctx, ev.EventID)
	if err != nil {
		return nil, domain.EventRM{}, err
	}
	return items, ev, nil
}

// CreateTicketType creates a ticket type for eventID (staff or owner only).
func (uc *CatalogUseCase) CreateTicketType(ctx context.Context, actorUserID, eventID string, in CreateTicketTypeInput) (domain.TicketType, error) {
	name, err := domain.NormalizeTicketTypeName(in.Name)
	if err != nil {
		return domain.TicketType{}, err
	}
	desc := ""
	if in.Description != nil {
		desc, err = domain.NormalizeTicketTypeDescription(*in.Description)
		if err != nil {
			return domain.TicketType{}, err
		}
	}
	var amount int64
	if in.PriceAmountMinor != nil {
		amount = *in.PriceAmountMinor
	}
	cur := "ETB"
	if in.Currency != nil {
		cur = *in.Currency
	}
	money, err := domain.ValidateMoney(amount, cur)
	if err != nil {
		return domain.TicketType{}, err
	}
	if err := domain.ValidateTicketCapacity(in.Capacity); err != nil {
		return domain.TicketType{}, err
	}
	if err := domain.ValidateSalesWindow(in.SalesStartAt, in.SalesEndAt); err != nil {
		return domain.TicketType{}, err
	}
	var pos int32
	if in.Position != nil {
		if *in.Position < 0 {
			return domain.TicketType{}, fmt.Errorf("%w: position cannot be negative", domain.ErrValidation)
		}
		pos = *in.Position
	}

	id, err := newUUIDv7()
	if err != nil {
		return domain.TicketType{}, err
	}
	now := uc.now()
	var created domain.TicketType

	err = uc.tx.RunInTx(ctx, func(txCtx context.Context, r CatalogRepo) error {
		ev, authErr := uc.requireEventRole(txCtx, r, actorUserID, eventID, domain.RoleStaff)
		if authErr != nil {
			return authErr
		}
		if paidErr := uc.checkPaidEligibility(txCtx, r, ev.OrganizationID, money.AmountMinor); paidErr != nil {
			return paidErr
		}

		var insErr error
		created, insErr = r.InsertTicketType(txCtx, domain.TicketType{
			ID:          id,
			EventID:     ev.EventID,
			Name:        name,
			Description: desc,
			Price:       money,
			Capacity:    in.Capacity,
			SalesStart:  toUTCPtr(in.SalesStartAt),
			SalesEnd:    toUTCPtr(in.SalesEndAt),
			Position:    pos,
			CreatedAt:   now,
			UpdatedAt:   now,
		})
		return insErr
	})
	if err != nil {
		return domain.TicketType{}, err
	}
	return created, nil
}

// UpdateTicketType edits a ticket type while preserving the sold_count + held_count <= capacity invariant.
func (uc *CatalogUseCase) UpdateTicketType(ctx context.Context, actorUserID, ticketTypeID string, in UpdateTicketTypeInput) (domain.TicketType, error) {
	now := uc.now()
	var updated domain.TicketType

	err := uc.tx.RunInTx(ctx, func(txCtx context.Context, r CatalogRepo) error {
		cur, err := r.GetTicketTypeByIDForUpdate(txCtx, ticketTypeID)
		if err != nil {
			return err
		}
		ev, authErr := uc.requireEventRole(txCtx, r, actorUserID, cur.EventID, domain.RoleStaff)
		if authErr != nil {
			return authErr
		}

		name := cur.Name
		if in.Name != nil {
			name, err = domain.NormalizeTicketTypeName(*in.Name)
			if err != nil {
				return err
			}
		}
		desc := cur.Description
		if in.Description != nil {
			desc, err = domain.NormalizeTicketTypeDescription(*in.Description)
			if err != nil {
				return err
			}
		}

		amount := cur.Price.AmountMinor
		if in.PriceAmountMinor != nil {
			amount = *in.PriceAmountMinor
		}
		currency := cur.Price.Currency
		if in.Currency != nil {
			currency = *in.Currency
		}
		money, err := domain.ValidateMoney(amount, currency)
		if err != nil {
			return err
		}
		if paidErr := uc.checkPaidEligibility(txCtx, r, ev.OrganizationID, money.AmountMinor); paidErr != nil {
			return paidErr
		}

		capVal := cur.Capacity
		if in.Capacity != nil {
			if err := domain.ValidateTicketCapacity(in.Capacity); err != nil {
				return err
			}
			committed := cur.SoldCount + cur.HeldCount
			if *in.Capacity < committed {
				return &domain.ConflictError{
					Code:    "capacity_below_committed",
					Message: fmt.Sprintf("capacity (%d) cannot be lower than already sold and held tickets (%d)", *in.Capacity, committed),
				}
			}
			capVal = in.Capacity
		}

		salesStart := cur.SalesStart
		if in.SalesStartAt != nil {
			salesStart = toUTCPtr(in.SalesStartAt)
		}
		salesEnd := cur.SalesEnd
		if in.SalesEndAt != nil {
			salesEnd = toUTCPtr(in.SalesEndAt)
		}
		if err := domain.ValidateSalesWindow(salesStart, salesEnd); err != nil {
			return err
		}

		pos := cur.Position
		if in.Position != nil {
			if *in.Position < 0 {
				return fmt.Errorf("%w: position cannot be negative", domain.ErrValidation)
			}
			pos = *in.Position
		}

		updated, err = r.UpdateTicketType(txCtx, domain.TicketType{
			ID:          cur.ID,
			EventID:     cur.EventID,
			Name:        name,
			Description: desc,
			Price:       money,
			Capacity:    capVal,
			SoldCount:   cur.SoldCount,
			HeldCount:   cur.HeldCount,
			SalesStart:  salesStart,
			SalesEnd:    salesEnd,
			Position:    pos,
			UpdatedAt:   now,
		})
		return err
	})
	if err != nil {
		return domain.TicketType{}, err
	}
	return updated, nil
}

// DeleteTicketType removes an unused ticket type; rejects when sold_count + held_count > 0.
func (uc *CatalogUseCase) DeleteTicketType(ctx context.Context, actorUserID, ticketTypeID string) error {
	return uc.tx.RunInTx(ctx, func(txCtx context.Context, r CatalogRepo) error {
		cur, err := r.GetTicketTypeByIDForUpdate(txCtx, ticketTypeID)
		if err != nil {
			return err
		}
		if _, authErr := uc.requireEventRole(txCtx, r, actorUserID, cur.EventID, domain.RoleStaff); authErr != nil {
			return authErr
		}
		if cur.SoldCount > 0 || cur.HeldCount > 0 {
			return &domain.ConflictError{
				Code:    "ticket_type_in_use",
				Message: "ticket type cannot be deleted after tickets have been held or issued",
			}
		}
		deleted, err := r.DeleteTicketTypeIfUnused(txCtx, ticketTypeID)
		if err != nil {
			return err
		}
		if !deleted {
			return &domain.ConflictError{
				Code:    "ticket_type_in_use",
				Message: "ticket type has active tickets or holds",
			}
		}
		return nil
	})
}

// GetRegistrationSettings returns event registration settings (staff or owner only).
func (uc *CatalogUseCase) GetRegistrationSettings(ctx context.Context, actorUserID, eventID string) (domain.RegistrationSettings, error) {
	ev, err := uc.requireEventRole(ctx, uc.repo, actorUserID, eventID, domain.RoleStaff)
	if err != nil {
		return domain.RegistrationSettings{}, err
	}
	settings, err := uc.repo.GetRegistrationSettings(ctx, ev.EventID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return domain.RegistrationSettings{
				EventID:         ev.EventID,
				Mode:            domain.ModeOpen,
				WaitlistEnabled: false,
				UpdatedAt:       ev.UpdatedAt,
			}, nil
		}
		return domain.RegistrationSettings{}, err
	}
	return settings, nil
}

// PutRegistrationSettings creates or updates registration mode, capacity, and waitlist policy (staff+).
func (uc *CatalogUseCase) PutRegistrationSettings(
	ctx context.Context,
	actorUserID, eventID, rawMode string,
	eventCapacity *int32,
	waitlistEnabled bool,
) (domain.RegistrationSettings, error) {
	mode, err := domain.ParseRegistrationMode(rawMode)
	if err != nil {
		return domain.RegistrationSettings{}, err
	}
	if eventCapacity != nil && *eventCapacity < 0 {
		return domain.RegistrationSettings{}, fmt.Errorf("%w: event_capacity cannot be negative", domain.ErrValidation)
	}

	now := uc.now()
	var saved domain.RegistrationSettings
	err = uc.tx.RunInTx(ctx, func(txCtx context.Context, r CatalogRepo) error {
		ev, authErr := uc.requireEventRole(txCtx, r, actorUserID, eventID, domain.RoleStaff)
		if authErr != nil {
			return authErr
		}
		var upErr error
		saved, upErr = r.UpsertRegistrationSettings(txCtx, domain.RegistrationSettings{
			EventID:         ev.EventID,
			Mode:            mode,
			EventCapacity:   eventCapacity,
			WaitlistEnabled: waitlistEnabled,
			UpdatedAt:       now,
		})
		return upErr
	})
	if err != nil {
		return domain.RegistrationSettings{}, err
	}
	return saved, nil
}

// ListPublicRegistrationQuestions returns custom questions for registration forms.
// Draft events are hidden from non-members (404).
func (uc *CatalogUseCase) ListPublicRegistrationQuestions(ctx context.Context, viewerUserID, eventID string) ([]domain.RegistrationQuestion, domain.EventRM, error) {
	ev, err := uc.ensureReadableEvent(ctx, viewerUserID, eventID)
	if err != nil {
		return nil, domain.EventRM{}, err
	}
	questions, err := uc.repo.ListRegistrationQuestions(ctx, ev.EventID)
	if err != nil {
		return nil, domain.EventRM{}, err
	}
	return questions, ev, nil
}

// PutRegistrationQuestions replaces an event's custom registration questions atomically (staff+).
func (uc *CatalogUseCase) PutRegistrationQuestions(
	ctx context.Context,
	actorUserID, eventID string,
	inputs []domain.QuestionInput,
) ([]domain.RegistrationQuestion, error) {
	clean, err := domain.ValidateQuestions(inputs)
	if err != nil {
		return nil, err
	}

	now := uc.now()
	for i := range clean {
		qid, uErr := newUUIDv7()
		if uErr != nil {
			return nil, uErr
		}
		clean[i].ID = qid
		clean[i].EventID = eventID
		clean[i].CreatedAt = now
		clean[i].UpdatedAt = now
	}

	var saved []domain.RegistrationQuestion
	err = uc.tx.RunInTx(ctx, func(txCtx context.Context, r CatalogRepo) error {
		ev, authErr := uc.requireEventRole(txCtx, r, actorUserID, eventID, domain.RoleStaff)
		if authErr != nil {
			return authErr
		}
		var repErr error
		saved, repErr = r.ReplaceRegistrationQuestions(txCtx, ev.EventID, clean)
		return repErr
	})
	if err != nil {
		return nil, err
	}
	return saved, nil
}

func (uc *CatalogUseCase) ensureReadableEvent(ctx context.Context, viewerUserID, eventID string) (domain.EventRM, error) {
	ev, err := uc.repo.GetEventRMByID(ctx, eventID)
	if err != nil {
		return domain.EventRM{}, err
	}
	if ev.Status != domain.EventDraft {
		return ev, nil
	}
	if viewerUserID == "" {
		return domain.EventRM{}, domain.ErrNotFound
	}
	if _, mErr := uc.repo.GetOrganizationMemberRM(ctx, ev.OrganizationID, viewerUserID); mErr != nil {
		if errors.Is(mErr, domain.ErrNotFound) {
			return domain.EventRM{}, domain.ErrNotFound
		}
		return domain.EventRM{}, mErr
	}
	return ev, nil
}

func (uc *CatalogUseCase) requireEventRole(
	ctx context.Context,
	r CatalogRepo,
	actorUserID, eventID string,
	minRole domain.OrgRole,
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
	if !domain.HasMinRole(member.Role, minRole) {
		return domain.EventRM{}, domain.ErrForbidden
	}
	return ev, nil
}

func (uc *CatalogUseCase) checkPaidEligibility(ctx context.Context, r CatalogRepo, orgID string, amountMinor int64) error {
	if amountMinor == 0 {
		return nil
	}
	if !uc.cfg.AllowPaidTickets {
		return &domain.ConflictError{
			Code:    "paid_tickets_disabled",
			Message: "paid ticket creation is not enabled until payment integration (P2)",
		}
	}
	org, err := r.GetOrganizationRMByID(ctx, orgID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return &domain.ConflictError{
				Code:    "organization_not_verified",
				Message: "organization must be verified before creating paid ticket types",
			}
		}
		return err
	}
	if !org.Verified {
		return &domain.ConflictError{
			Code:    "organization_not_verified",
			Message: "organization must be verified before creating paid ticket types",
		}
	}
	return nil
}

func toUTCPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

func newUUIDv7() (string, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return "", fmt.Errorf("generate UUIDv7: %w", err)
	}
	return id.String(), nil
}
