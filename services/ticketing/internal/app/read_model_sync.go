package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"event-platform/services/ticketing/internal/domain"
)

// IncomingEvent decouples ReadModelSyncUseCase from transport/broker types.
type IncomingEvent struct {
	ID            string
	Type          string
	Time          time.Time
	CorrelationID string
	Data          json.RawMessage
}

// ReadModelRepo defines monotonic idempotent read-model projections inside ticketing's own DB.
type ReadModelRepo interface {
	UpsertOrganizationRM(ctx context.Context, org domain.OrganizationRM) error
	UpsertOrganizationMemberRM(ctx context.Context, member domain.OrganizationMemberRM) error
	DeleteOrganizationMemberRM(ctx context.Context, orgID, userID string, updatedAt time.Time) error
	UpsertEventRM(ctx context.Context, ev domain.EventRM) error
	UpsertEventRMStatus(ctx context.Context, eventID, orgID, slug, title string, status domain.EventStatus, startsAt, updatedAt time.Time) error
	UpsertUserRM(ctx context.Context, u domain.UserRM) error
}

// ReadModelSyncUseCase projects core outbox events monotonically into ticketing's local tables.
// Idempotency against message redelivery (R10) is enforced by running inside libs/inbox.RunInTx.
type ReadModelSyncUseCase struct {
	logger *slog.Logger
}

// NewReadModelSyncUseCase constructs a ReadModelSyncUseCase.
func NewReadModelSyncUseCase(logger *slog.Logger) *ReadModelSyncUseCase {
	if logger == nil {
		logger = slog.Default()
	}
	return &ReadModelSyncUseCase{logger: logger}
}

// HandleInTx projects one verified core event inside the caller's inbox transaction.
func (uc *ReadModelSyncUseCase) HandleInTx(ctx context.Context, r ReadModelRepo, evt IncomingEvent) error {
	switch evt.Type {
	case "core.user.created":
		var p struct {
			UserID      string    `json:"user_id"`
			DisplayName string    `json:"display_name"`
			CreatedAt   time.Time `json:"created_at"`
		}
		if err := decodeStrictUUIDPayload(evt.Data, &p, p.UserID); err != nil {
			return fmt.Errorf("decode core.user.created: %w", err)
		}
		if _, err := uuid.Parse(p.UserID); err != nil {
			return fmt.Errorf("invalid user_id in core.user.created: %w", err)
		}
		ts := pickTimestamp(p.CreatedAt, evt.Time)
		return r.UpsertUserRM(ctx, domain.UserRM{
			UserID:      p.UserID,
			DisplayName: p.DisplayName,
			UpdatedAt:   ts,
		})

	case "core.user.updated":
		var p struct {
			UserID      string    `json:"user_id"`
			DisplayName string    `json:"display_name"`
			UpdatedAt   time.Time `json:"updated_at"`
		}
		if err := json.Unmarshal(evt.Data, &p); err != nil {
			return fmt.Errorf("decode core.user.updated: %w", err)
		}
		if _, err := uuid.Parse(p.UserID); err != nil {
			return fmt.Errorf("invalid user_id in core.user.updated: %w", err)
		}
		return r.UpsertUserRM(ctx, domain.UserRM{
			UserID:      p.UserID,
			DisplayName: p.DisplayName,
			UpdatedAt:   pickTimestamp(p.UpdatedAt, evt.Time),
		})

	case "core.organization.created":
		var p struct {
			OrganizationID string    `json:"organization_id"`
			Slug           string    `json:"slug"`
			Name           string    `json:"name"`
			Verified       bool      `json:"verified"`
			CreatedAt      time.Time `json:"created_at"`
		}
		if err := json.Unmarshal(evt.Data, &p); err != nil {
			return fmt.Errorf("decode core.organization.created: %w", err)
		}
		if _, err := uuid.Parse(p.OrganizationID); err != nil {
			return fmt.Errorf("invalid organization_id in core.organization.created: %w", err)
		}
		return r.UpsertOrganizationRM(ctx, domain.OrganizationRM{
			OrganizationID: p.OrganizationID,
			Slug:           p.Slug,
			Name:           p.Name,
			Verified:       p.Verified,
			UpdatedAt:      pickTimestamp(p.CreatedAt, evt.Time),
		})

	case "core.organization.updated":
		var p struct {
			OrganizationID string    `json:"organization_id"`
			Slug           string    `json:"slug"`
			Name           string    `json:"name"`
			Verified       bool      `json:"verified"`
			UpdatedAt      time.Time `json:"updated_at"`
		}
		if err := json.Unmarshal(evt.Data, &p); err != nil {
			return fmt.Errorf("decode core.organization.updated: %w", err)
		}
		if _, err := uuid.Parse(p.OrganizationID); err != nil {
			return fmt.Errorf("invalid organization_id in core.organization.updated: %w", err)
		}
		return r.UpsertOrganizationRM(ctx, domain.OrganizationRM{
			OrganizationID: p.OrganizationID,
			Slug:           p.Slug,
			Name:           p.Name,
			Verified:       p.Verified,
			UpdatedAt:      pickTimestamp(p.UpdatedAt, evt.Time),
		})

	case "core.organization.member_changed":
		var p struct {
			OrganizationID string    `json:"organization_id"`
			UserID         string    `json:"user_id"`
			Action         string    `json:"action"`
			Role           *string   `json:"role"`
			ChangedAt      time.Time `json:"changed_at"`
		}
		if err := json.Unmarshal(evt.Data, &p); err != nil {
			return fmt.Errorf("decode core.organization.member_changed: %w", err)
		}
		if _, err := uuid.Parse(p.OrganizationID); err != nil {
			return fmt.Errorf("invalid organization_id in member_changed: %w", err)
		}
		if _, err := uuid.Parse(p.UserID); err != nil {
			return fmt.Errorf("invalid user_id in member_changed: %w", err)
		}
		ts := pickTimestamp(p.ChangedAt, evt.Time)
		switch p.Action {
		case "added", "updated":
			if p.Role == nil {
				return fmt.Errorf("missing role on member %s", p.Action)
			}
			role := domain.OrgRole(*p.Role)
			if role != domain.RoleOwner && role != domain.RoleStaff && role != domain.RoleCheckin {
				return fmt.Errorf("invalid role %q in member_changed", *p.Role)
			}
			return r.UpsertOrganizationMemberRM(ctx, domain.OrganizationMemberRM{
				OrganizationID: p.OrganizationID,
				UserID:         p.UserID,
				Role:           role,
				UpdatedAt:      ts,
			})
		case "removed":
			return r.DeleteOrganizationMemberRM(ctx, p.OrganizationID, p.UserID, ts)
		default:
			uc.logger.DebugContext(ctx, "ignoring unknown member_changed action", slog.String("action", p.Action))
			return nil
		}

	case "core.event.created":
		var p struct {
			EventID        string    `json:"event_id"`
			OrganizationID string    `json:"organization_id"`
			Slug           string    `json:"slug"`
			Title          string    `json:"title"`
			Status         string    `json:"status"`
			StartsAt       time.Time `json:"starts_at"`
			EndsAt         time.Time `json:"ends_at"`
			Timezone       string    `json:"timezone"`
			CreatedAt      time.Time `json:"created_at"`
		}
		if err := json.Unmarshal(evt.Data, &p); err != nil {
			return fmt.Errorf("decode core.event.created: %w", err)
		}
		return upsertFullEventRM(ctx, r, p.EventID, p.OrganizationID, p.Slug, p.Title, domain.EventStatus(p.Status), p.StartsAt, p.EndsAt, p.Timezone, pickTimestamp(p.CreatedAt, evt.Time))

	case "core.event.published":
		var p struct {
			EventID        string    `json:"event_id"`
			OrganizationID string    `json:"organization_id"`
			Slug           string    `json:"slug"`
			Title          string    `json:"title"`
			Status         string    `json:"status"`
			StartsAt       time.Time `json:"starts_at"`
			EndsAt         time.Time `json:"ends_at"`
			Timezone       string    `json:"timezone"`
			PublishedAt    time.Time `json:"published_at"`
		}
		if err := json.Unmarshal(evt.Data, &p); err != nil {
			return fmt.Errorf("decode core.event.published: %w", err)
		}
		return upsertFullEventRM(ctx, r, p.EventID, p.OrganizationID, p.Slug, p.Title, domain.EventStatus(p.Status), p.StartsAt, p.EndsAt, p.Timezone, pickTimestamp(p.PublishedAt, evt.Time))

	case "core.event.updated":
		var p struct {
			EventID        string    `json:"event_id"`
			OrganizationID string    `json:"organization_id"`
			Slug           string    `json:"slug"`
			Title          string    `json:"title"`
			Status         string    `json:"status"`
			StartsAt       time.Time `json:"starts_at"`
			EndsAt         time.Time `json:"ends_at"`
			Timezone       string    `json:"timezone"`
			UpdatedAt      time.Time `json:"updated_at"`
		}
		if err := json.Unmarshal(evt.Data, &p); err != nil {
			return fmt.Errorf("decode core.event.updated: %w", err)
		}
		return upsertFullEventRM(ctx, r, p.EventID, p.OrganizationID, p.Slug, p.Title, domain.EventStatus(p.Status), p.StartsAt, p.EndsAt, p.Timezone, pickTimestamp(p.UpdatedAt, evt.Time))

	case "core.event.closed":
		var p struct {
			EventID        string    `json:"event_id"`
			OrganizationID string    `json:"organization_id"`
			Slug           string    `json:"slug"`
			Title          string    `json:"title"`
			Status         string    `json:"status"`
			StartsAt       time.Time `json:"starts_at"`
			ClosedAt       time.Time `json:"closed_at"`
		}
		if err := json.Unmarshal(evt.Data, &p); err != nil {
			return fmt.Errorf("decode core.event.closed: %w", err)
		}
		if err := validateTwoUUIDs(p.EventID, p.OrganizationID); err != nil {
			return err
		}
		return r.UpsertEventRMStatus(ctx, p.EventID, p.OrganizationID, p.Slug, p.Title, domain.EventClosed, p.StartsAt.UTC(), pickTimestamp(p.ClosedAt, evt.Time))

	case "core.event.cancelled":
		var p struct {
			EventID        string    `json:"event_id"`
			OrganizationID string    `json:"organization_id"`
			Slug           string    `json:"slug"`
			Title          string    `json:"title"`
			Status         string    `json:"status"`
			StartsAt       time.Time `json:"starts_at"`
			CancelledAt    time.Time `json:"cancelled_at"`
		}
		if err := json.Unmarshal(evt.Data, &p); err != nil {
			return fmt.Errorf("decode core.event.cancelled: %w", err)
		}
		if err := validateTwoUUIDs(p.EventID, p.OrganizationID); err != nil {
			return err
		}
		return r.UpsertEventRMStatus(ctx, p.EventID, p.OrganizationID, p.Slug, p.Title, domain.EventCancelled, p.StartsAt.UTC(), pickTimestamp(p.CancelledAt, evt.Time))

	default:
		uc.logger.DebugContext(ctx, "ignoring unhandled event type in ticketing worker", slog.String("event_type", evt.Type))
		return nil
	}
}

func upsertFullEventRM(
	ctx context.Context,
	r ReadModelRepo,
	eventID, orgID, slug, title string,
	status domain.EventStatus,
	startsAt, endsAt time.Time,
	timezone string,
	updatedAt time.Time,
) error {
	if err := validateTwoUUIDs(eventID, orgID); err != nil {
		return err
	}
	if timezone == "" {
		timezone = "Africa/Addis_Ababa"
	}
	return r.UpsertEventRM(ctx, domain.EventRM{
		EventID:        eventID,
		OrganizationID: orgID,
		Slug:           slug,
		Title:          title,
		Status:         status,
		StartsAt:       startsAt.UTC(),
		EndsAt:         endsAt.UTC(),
		Timezone:       timezone,
		UpdatedAt:      updatedAt,
	})
}

func validateTwoUUIDs(a, b string) error {
	if _, err := uuid.Parse(a); err != nil {
		return fmt.Errorf("invalid event_id: %w", err)
	}
	if _, err := uuid.Parse(b); err != nil {
		return fmt.Errorf("invalid organization_id: %w", err)
	}
	return nil
}

func decodeStrictUUIDPayload(raw json.RawMessage, dst any, _ string) error {
	return json.Unmarshal(raw, dst)
}

func pickTimestamp(preferred, fallback time.Time) time.Time {
	if !preferred.IsZero() {
		return preferred.UTC()
	}
	if !fallback.IsZero() {
		return fallback.UTC()
	}
	return time.Now().UTC()
}
