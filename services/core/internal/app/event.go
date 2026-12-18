package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"event-platform/services/core/internal/domain"
)

// EventRepo defines persistence operations for events, categories, tags, and admin queries.
// Embedding OrgRepo lets EventUseCase atomically auto-create a user's first organization inside
// the same DB transaction as their first event.
type EventRepo interface {
	OrgRepo

	ListCategories(ctx context.Context) ([]domain.Category, error)
	GetCategoryByID(ctx context.Context, id string) (domain.Category, error)
	ListPopularTags(ctx context.Context, limit int) ([]domain.Tag, error)
	UpsertTag(ctx context.Context, tag domain.Tag) (domain.Tag, error)
	DeleteEventTags(ctx context.Context, eventID string) error
	InsertEventTag(ctx context.Context, eventID, tagID string) error
	ListEventTags(ctx context.Context, eventID string) ([]domain.Tag, error)

	ListUserWritableOrganizations(ctx context.Context, userID string) ([]string, error)
	InsertEvent(ctx context.Context, ev domain.Event) (domain.Event, error)
	GetEventByID(ctx context.Context, id string) (domain.EventDetails, error)
	GetEventBySlug(ctx context.Context, slug string) (domain.EventDetails, error)
	GetEventByIDForUpdate(ctx context.Context, id string) (domain.Event, error)
	UpdateEvent(ctx context.Context, ev domain.Event) (domain.Event, error)
	UpdateEventStatus(ctx context.Context, eventID string, status domain.EventStatus, everPublished bool, publishedAt, unpublishedByAdminAt *time.Time, updatedAt time.Time) (domain.Event, error)
	DeleteDraftEvent(ctx context.Context, eventID string) (bool, error)

	ListOrganizationUpcomingEvents(ctx context.Context, orgID string, now time.Time, statuses []domain.EventStatus, afterTime *time.Time, afterID string, limit int) ([]domain.EventSummary, error)
	ListOrganizationPastEvents(ctx context.Context, orgID string, now time.Time, statuses []domain.EventStatus, afterTime *time.Time, afterID string, limit int) ([]domain.EventSummary, error)

	ListAdminEvents(ctx context.Context, statusFilter *domain.EventStatus, afterTime *time.Time, afterID string, limit int) ([]domain.AdminEventItem, error)
	ListAdminUsers(ctx context.Context, query *string, afterID string, limit int) ([]domain.User, error)
}

// EventTxManager runs an event workflow inside a single PostgreSQL transaction.
type EventTxManager interface {
	RunInTx(ctx context.Context, fn func(ctx context.Context, repo EventRepo) error) error
}

// EventConfig holds URL formatting, rate limiting, and logger settings for EventUseCase.
type EventConfig struct {
	AppBaseURL       string
	Limiter          RateLimiter
	CreateUserLimit  int
	CreateUserWindow time.Duration
	Logger           *slog.Logger
}

// CreateEventInput holds validated request fields for POST /v1/events.
type CreateEventInput struct {
	OrganizationID   *string
	OrganizationName *string
	Title            string
	Slug             *string
	Description      *string
	CategoryID       *string
	Tags             []string
	StartsAt         time.Time
	EndsAt           time.Time
	Timezone         *string
	City             *string
	Format           string
	VenueName        *string
	VenueAddress     *string
	OnlineURL        *string
	CoverImage       *domain.CoverImage
}

// UpdateEventInput holds partial updates for PATCH /v1/events/{id}.
type UpdateEventInput struct {
	Title        *string
	Slug         *string
	Description  *string
	CategoryID   *string
	Tags         *[]string
	StartsAt     *time.Time
	EndsAt       *time.Time
	Timezone     *string
	City         *string
	Format       *string
	VenueName    *string
	VenueAddress *string
	OnlineURL    *string
	CoverImage   *domain.CoverImage
}

// EventUseCase manages event creation, lifecycle transitions, categories, .ics export, and admin moderation.
type EventUseCase struct {
	tx     EventTxManager
	repo   EventRepo
	orgs   *OrgUseCase
	cfg    EventConfig
	logger *slog.Logger
	now    func() time.Time
}

// NewEventUseCase constructs an EventUseCase.
func NewEventUseCase(tx EventTxManager, repo EventRepo, orgs *OrgUseCase, cfg EventConfig) *EventUseCase {
	if cfg.AppBaseURL == "" {
		cfg.AppBaseURL = "http://localhost:3000"
	}
	cfg.AppBaseURL = strings.TrimRight(cfg.AppBaseURL, "/")
	if cfg.CreateUserLimit <= 0 {
		cfg.CreateUserLimit = 20
	}
	if cfg.CreateUserWindow <= 0 {
		cfg.CreateUserWindow = time.Hour
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &EventUseCase{
		tx:     tx,
		repo:   repo,
		orgs:   orgs,
		cfg:    cfg,
		logger: logger,
		now:    func() time.Time { return time.Now().UTC() },
	}
}

// CreateEvent creates a draft event and atomically creates the user's first organization when needed.
func (uc *EventUseCase) CreateEvent(ctx context.Context, correlationID, actorUserID string, in CreateEventInput) (domain.EventDetails, error) {
	title, err := domain.NormalizeEventTitle(in.Title)
	if err != nil {
		return domain.EventDetails{}, err
	}
	description := ""
	if in.Description != nil {
		description, err = domain.NormalizeEventDescription(*in.Description)
		if err != nil {
			return domain.EventDetails{}, err
		}
	}
	city := ""
	if in.City != nil {
		city, err = domain.NormalizeEventCity(*in.City)
		if err != nil {
			return domain.EventDetails{}, err
		}
	}
	format, err := domain.ParseEventFormat(in.Format)
	if err != nil {
		return domain.EventDetails{}, err
	}
	if err := domain.ValidateEventTimes(in.StartsAt, in.EndsAt); err != nil {
		return domain.EventDetails{}, err
	}
	tzInput := ""
	if in.Timezone != nil {
		tzInput = *in.Timezone
	}
	tz, err := domain.NormalizeEventTimezone(tzInput)
	if err != nil {
		return domain.EventDetails{}, err
	}
	venueName, venueAddr, onlineURL, err := domain.NormalizeEventLocation(in.VenueName, in.VenueAddress, in.OnlineURL)
	if err != nil {
		return domain.EventDetails{}, err
	}
	coverImage, err := domain.NormalizeCoverImage(in.CoverImage)
	if err != nil {
		return domain.EventDetails{}, err
	}
	tags, err := domain.NormalizeTagInputs(in.Tags)
	if err != nil {
		return domain.EventDetails{}, err
	}

	if uc.cfg.Limiter != nil && actorUserID != "" {
		allowed, retryAfter, rErr := uc.cfg.Limiter.Allow(ctx, "events_create", actorUserID, uc.cfg.CreateUserLimit, uc.cfg.CreateUserWindow)
		if rErr != nil {
			uc.logger.WarnContext(ctx, "rate limiter unavailable; failing open", slog.String("route", "events_create"), slog.Any("error", rErr))
		} else if !allowed {
			return domain.EventDetails{}, &domain.RateLimitError{RetryAfter: retryAfter}
		}
	}

	var slug string
	if in.Slug != nil && strings.TrimSpace(*in.Slug) != "" {
		slug, err = domain.NormalizeSlug(*in.Slug)
		if err != nil {
			return domain.EventDetails{}, err
		}
	} else {
		suffix, sErr := newUUIDv7()
		if sErr != nil {
			return domain.EventDetails{}, sErr
		}
		base := domain.Slugify(title)
		if len(base) > 40 {
			base = strings.TrimRight(base[:40], "-")
		}
		slug = base + "-" + suffix[len(suffix)-6:]
	}

	eventID, err := newUUIDv7()
	if err != nil {
		return domain.EventDetails{}, err
	}
	now := uc.now()

	err = uc.tx.RunInTx(ctx, func(txCtx context.Context, r EventRepo) error {
		orgID, resolveErr := uc.resolveOrCreateOrgForEvent(txCtx, r, correlationID, actorUserID, in.OrganizationID, in.OrganizationName)
		if resolveErr != nil {
			return resolveErr
		}

		if in.CategoryID != nil {
			if _, cErr := r.GetCategoryByID(txCtx, *in.CategoryID); cErr != nil {
				if errors.Is(cErr, domain.ErrNotFound) {
					return fmt.Errorf("%w: unknown category_id", domain.ErrValidation)
				}
				return cErr
			}
		}

		if _, insErr := r.InsertEvent(txCtx, domain.Event{
			ID:             eventID,
			OrganizationID: orgID,
			Slug:           slug,
			Title:          title,
			Description:    description,
			CategoryID:     in.CategoryID,
			Status:         domain.EventDraft,
			EverPublished:  false,
			StartsAt:       in.StartsAt.UTC(),
			EndsAt:         in.EndsAt.UTC(),
			Timezone:       tz,
			City:           city,
			Format:         format,
			VenueName:      venueName,
			VenueAddress:   venueAddr,
			OnlineURL:      onlineURL,
			CoverImage:     coverImage,
			CreatedBy:      actorUserID,
			CreatedAt:      now,
			UpdatedAt:      now,
		}); insErr != nil {
			return insErr
		}

		if err := replaceEventTags(txCtx, r, eventID, tags, now); err != nil {
			return err
		}

		return emitOutboxJSON(txCtx, r, "core.event.created", "event:"+eventID, correlationID, struct {
			EventID        string `json:"event_id"`
			OrganizationID string `json:"organization_id"`
			Slug           string `json:"slug"`
			Title          string `json:"title"`
			Status         string `json:"status"`
			StartsAt       string `json:"starts_at"`
			EndsAt         string `json:"ends_at"`
			Timezone       string `json:"timezone"`
			City           string `json:"city"`
			Format         string `json:"format"`
			CreatedAt      string `json:"created_at"`
		}{
			EventID:        eventID,
			OrganizationID: orgID,
			Slug:           slug,
			Title:          title,
			Status:         string(domain.EventDraft),
			StartsAt:       in.StartsAt.UTC().Format(time.RFC3339Nano),
			EndsAt:         in.EndsAt.UTC().Format(time.RFC3339Nano),
			Timezone:       tz,
			City:           city,
			Format:         string(format),
			CreatedAt:      now.UTC().Format(time.RFC3339Nano),
		})
	})
	if err != nil {
		return domain.EventDetails{}, err
	}

	return uc.repo.GetEventByID(ctx, eventID)
}

func (uc *EventUseCase) resolveOrCreateOrgForEvent(
	txCtx context.Context,
	r EventRepo,
	correlationID, actorUserID string,
	explicitOrgID, orgNameHint *string,
) (string, error) {
	if explicitOrgID != nil && strings.TrimSpace(*explicitOrgID) != "" {
		orgID := strings.TrimSpace(*explicitOrgID)
		if _, err := uc.orgs.RequireOrgRole(txCtx, r, orgID, actorUserID, domain.RoleStaff); err != nil {
			return "", err
		}
		return orgID, nil
	}

	writable, err := r.ListUserWritableOrganizations(txCtx, actorUserID)
	if err != nil {
		return "", err
	}
	if len(writable) == 1 {
		return writable[0], nil
	}
	if len(writable) > 1 {
		return "", fmt.Errorf("%w: organization_id is required when you manage multiple organizations", domain.ErrValidation)
	}

	// First-event path: atomically create a personal/club organization and assign owner role.
	user, err := r.GetUserByID(txCtx, actorUserID)
	if err != nil {
		return "", err
	}
	name := ""
	if orgNameHint != nil {
		name = strings.TrimSpace(*orgNameHint)
	}
	if name == "" {
		if strings.TrimSpace(user.Name) != "" {
			name = strings.TrimSpace(user.Name) + " Events"
		} else {
			name = "Organizer Studio"
		}
	}
	org, err := uc.orgs.CreateOrganizationInTx(txCtx, r, correlationID, actorUserID, name, "")
	if err != nil {
		return "", err
	}
	return org.ID, nil
}

// GetEvent resolves idOrSlug cleanly, hiding drafts from non-members and hiding online_url from non-members.
func (uc *EventUseCase) GetEvent(ctx context.Context, viewerUserID, idOrSlug string) (domain.EventDetails, error) {
	trimmed := strings.TrimSpace(idOrSlug)
	if trimmed == "" {
		return domain.EventDetails{}, domain.ErrNotFound
	}

	var (
		details domain.EventDetails
		err     error
	)
	if _, parseErr := uuid.Parse(trimmed); parseErr == nil {
		details, err = uc.repo.GetEventByID(ctx, trimmed)
	} else {
		slug, sErr := domain.NormalizeSlug(trimmed)
		if sErr != nil {
			return domain.EventDetails{}, domain.ErrNotFound
		}
		details, err = uc.repo.GetEventBySlug(ctx, slug)
	}
	if err != nil {
		return domain.EventDetails{}, err
	}

	isOrgMember := false
	if viewerUserID != "" {
		if _, mErr := uc.repo.GetOrganizationMember(ctx, details.Event.OrganizationID, viewerUserID); mErr == nil {
			isOrgMember = true
		} else if !errors.Is(mErr, domain.ErrNotFound) {
			return domain.EventDetails{}, mErr
		}
	}

	if !domain.EventPubliclyVisible(details.Event.Status) && !isOrgMember {
		return domain.EventDetails{}, domain.ErrNotFound
	}
	if !isOrgMember {
		// Online join links are secret until ticket confirmation in ticketing (EVT-2).
		details.Event.OnlineURL = nil
	}
	return details, nil
}

// UpdateEvent edits mutable event fields (staff+) and emits core.event.updated when already published.
func (uc *EventUseCase) UpdateEvent(ctx context.Context, correlationID, actorUserID, eventID string, in UpdateEventInput) (domain.EventDetails, error) {
	now := uc.now()
	var needTagsUpdate bool
	var parsedTags []domain.Tag
	if in.Tags != nil {
		var tErr error
		parsedTags, tErr = domain.NormalizeTagInputs(*in.Tags)
		if tErr != nil {
			return domain.EventDetails{}, tErr
		}
		needTagsUpdate = true
	}

	err := uc.tx.RunInTx(ctx, func(txCtx context.Context, r EventRepo) error {
		cur, err := r.GetEventByIDForUpdate(txCtx, eventID)
		if err != nil {
			return err
		}
		if _, err := uc.orgs.RequireOrgRole(txCtx, r, cur.OrganizationID, actorUserID, domain.RoleStaff); err != nil {
			return err
		}
		if cur.Status == domain.EventCompleted || cur.Status == domain.EventCancelled {
			return &domain.ConflictError{
				Code:    "invalid_state",
				Message: fmt.Sprintf("cannot edit event in %s status", cur.Status),
			}
		}

		title := cur.Title
		if in.Title != nil {
			title, err = domain.NormalizeEventTitle(*in.Title)
			if err != nil {
				return err
			}
		}
		slug := cur.Slug
		if in.Slug != nil {
			slug, err = domain.NormalizeSlug(*in.Slug)
			if err != nil {
				return err
			}
		}
		description := cur.Description
		if in.Description != nil {
			description, err = domain.NormalizeEventDescription(*in.Description)
			if err != nil {
				return err
			}
		}
		categoryID := cur.CategoryID
		if in.CategoryID != nil {
			if _, cErr := r.GetCategoryByID(txCtx, *in.CategoryID); cErr != nil {
				if errors.Is(cErr, domain.ErrNotFound) {
					return fmt.Errorf("%w: unknown category_id", domain.ErrValidation)
				}
				return cErr
			}
			categoryID = in.CategoryID
		}
		startsAt := cur.StartsAt
		if in.StartsAt != nil {
			startsAt = in.StartsAt.UTC()
		}
		endsAt := cur.EndsAt
		if in.EndsAt != nil {
			endsAt = in.EndsAt.UTC()
		}
		if err := domain.ValidateEventTimes(startsAt, endsAt); err != nil {
			return err
		}
		tz := cur.Timezone
		if in.Timezone != nil {
			tz, err = domain.NormalizeEventTimezone(*in.Timezone)
			if err != nil {
				return err
			}
		}
		city := cur.City
		if in.City != nil {
			city, err = domain.NormalizeEventCity(*in.City)
			if err != nil {
				return err
			}
		}
		format := cur.Format
		if in.Format != nil {
			format, err = domain.ParseEventFormat(*in.Format)
			if err != nil {
				return err
			}
		}

		vNameIn := cur.VenueName
		if in.VenueName != nil {
			vNameIn = in.VenueName
		}
		vAddrIn := cur.VenueAddress
		if in.VenueAddress != nil {
			vAddrIn = in.VenueAddress
		}
		onlineIn := cur.OnlineURL
		if in.OnlineURL != nil {
			onlineIn = in.OnlineURL
		}
		venueName, venueAddr, onlineURL, err := domain.NormalizeEventLocation(vNameIn, vAddrIn, onlineIn)
		if err != nil {
			return err
		}

		cover := cur.CoverImage
		if in.CoverImage != nil {
			cover, err = domain.NormalizeCoverImage(in.CoverImage)
			if err != nil {
				return err
			}
		}

		updated, err := r.UpdateEvent(txCtx, domain.Event{
			ID:           cur.ID,
			Slug:         slug,
			Title:        title,
			Description:  description,
			CategoryID:   categoryID,
			StartsAt:     startsAt,
			EndsAt:       endsAt,
			Timezone:     tz,
			City:         city,
			Format:       format,
			VenueName:    venueName,
			VenueAddress: venueAddr,
			OnlineURL:    onlineURL,
			CoverImage:   cover,
			UpdatedAt:    now,
		})
		if err != nil {
			return err
		}

		if needTagsUpdate {
			if err := replaceEventTags(txCtx, r, cur.ID, parsedTags, now); err != nil {
				return err
			}
		}

		if updated.EverPublished {
			catSlug, cats, err := resolveEventCategoryMeta(txCtx, r, updated.CategoryID)
			if err != nil {
				return err
			}
			return emitEventUpdatedOutbox(txCtx, r, updated, catSlug, cats, false, correlationID, now)
		}
		return nil
	})
	if err != nil {
		return domain.EventDetails{}, err
	}

	return uc.repo.GetEventByID(ctx, eventID)
}

// DeleteDraftEvent deletes an event strictly when status=draft AND ever_published=false (owner only).
func (uc *EventUseCase) DeleteDraftEvent(ctx context.Context, actorUserID, eventID string) error {
	return uc.tx.RunInTx(ctx, func(txCtx context.Context, r EventRepo) error {
		cur, err := r.GetEventByIDForUpdate(txCtx, eventID)
		if err != nil {
			return err
		}
		if _, err := uc.orgs.RequireOrgRole(txCtx, r, cur.OrganizationID, actorUserID, domain.RoleOwner); err != nil {
			return err
		}
		if !domain.CanDeleteEvent(cur.Status, cur.EverPublished) {
			return &domain.ConflictError{
				Code:    "event_not_deletable",
				Message: "events that have ever been published cannot be deleted; cancel them instead",
			}
		}
		deleted, err := r.DeleteDraftEvent(txCtx, eventID)
		if err != nil {
			return err
		}
		if !deleted {
			return &domain.ConflictError{
				Code:    "event_not_deletable",
				Message: "event cannot be deleted",
			}
		}
		return nil
	})
}

// PublishEvent transitions draft -> published immediately (staff+) and emits core.event.published.
func (uc *EventUseCase) PublishEvent(ctx context.Context, correlationID, actorUserID, eventID string) (domain.EventDetails, error) {
	return uc.transitionEvent(ctx, correlationID, actorUserID, eventID, domain.RoleStaff, domain.EventPublished)
}

// CloseEvent transitions published -> closed (staff+) and emits core.event.closed.
func (uc *EventUseCase) CloseEvent(ctx context.Context, correlationID, actorUserID, eventID string) (domain.EventDetails, error) {
	return uc.transitionEvent(ctx, correlationID, actorUserID, eventID, domain.RoleStaff, domain.EventClosed)
}

// CancelEvent transitions published/closed -> cancelled (owner only) and emits core.event.cancelled.
func (uc *EventUseCase) CancelEvent(ctx context.Context, correlationID, actorUserID, eventID string) (domain.EventDetails, error) {
	return uc.transitionEvent(ctx, correlationID, actorUserID, eventID, domain.RoleOwner, domain.EventCancelled)
}

func (uc *EventUseCase) transitionEvent(
	ctx context.Context,
	correlationID, actorUserID, eventID string,
	minRole domain.OrgRole,
	target domain.EventStatus,
) (domain.EventDetails, error) {
	now := uc.now()
	err := uc.tx.RunInTx(ctx, func(txCtx context.Context, r EventRepo) error {
		cur, err := r.GetEventByIDForUpdate(txCtx, eventID)
		if err != nil {
			return err
		}
		if _, err := uc.orgs.RequireOrgRole(txCtx, r, cur.OrganizationID, actorUserID, minRole); err != nil {
			return err
		}
		if !domain.CanTransitionEvent(cur.Status, target) {
			return &domain.ConflictError{
				Code:    "invalid_state",
				Message: fmt.Sprintf("cannot transition event from %s to %s", cur.Status, target),
			}
		}

		everPublished := cur.EverPublished || target == domain.EventPublished
		publishedAt := cur.PublishedAt
		unpublishedAt := cur.UnpublishedByAdminAt
		if target == domain.EventPublished {
			publishedAt = &now
			unpublishedAt = nil
		}

		updated, err := r.UpdateEventStatus(txCtx, eventID, target, everPublished, publishedAt, unpublishedAt, now)
		if err != nil {
			return err
		}

		catSlug, cats, err := resolveEventCategoryMeta(txCtx, r, updated.CategoryID)
		if err != nil {
			return err
		}

		switch target {
		case domain.EventPublished:
			return emitOutboxJSON(txCtx, r, "core.event.published", "event:"+updated.ID, correlationID, struct {
				EventID        string   `json:"event_id"`
				OrganizationID string   `json:"organization_id"`
				Slug           string   `json:"slug"`
				Title          string   `json:"title"`
				Status         string   `json:"status"`
				StartsAt       string   `json:"starts_at"`
				EndsAt         string   `json:"ends_at"`
				Timezone       string   `json:"timezone"`
				City           string   `json:"city"`
				Format         string   `json:"format"`
				CategorySlug   *string  `json:"category_slug"`
				Categories     []string `json:"categories"`
				IsFree         bool     `json:"is_free"`
				PublishedAt    string   `json:"published_at"`
			}{
				EventID:        updated.ID,
				OrganizationID: updated.OrganizationID,
				Slug:           updated.Slug,
				Title:          updated.Title,
				Status:         string(updated.Status),
				StartsAt:       updated.StartsAt.UTC().Format(time.RFC3339Nano),
				EndsAt:         updated.EndsAt.UTC().Format(time.RFC3339Nano),
				Timezone:       updated.Timezone,
				City:           updated.City,
				Format:         string(updated.Format),
				CategorySlug:   catSlug,
				Categories:     cats,
				IsFree:         true,
				PublishedAt:    now.UTC().Format(time.RFC3339Nano),
			})
		case domain.EventClosed:
			return emitOutboxJSON(txCtx, r, "core.event.closed", "event:"+updated.ID, correlationID, struct {
				EventID        string `json:"event_id"`
				OrganizationID string `json:"organization_id"`
				Slug           string `json:"slug"`
				Title          string `json:"title"`
				Status         string `json:"status"`
				StartsAt       string `json:"starts_at"`
				City           string `json:"city"`
				IsFree         bool   `json:"is_free"`
				ClosedAt       string `json:"closed_at"`
			}{
				EventID:        updated.ID,
				OrganizationID: updated.OrganizationID,
				Slug:           updated.Slug,
				Title:          updated.Title,
				Status:         string(updated.Status),
				StartsAt:       updated.StartsAt.UTC().Format(time.RFC3339Nano),
				City:           updated.City,
				IsFree:         true,
				ClosedAt:       now.UTC().Format(time.RFC3339Nano),
			})
		case domain.EventCancelled:
			return emitOutboxJSON(txCtx, r, "core.event.cancelled", "event:"+updated.ID, correlationID, struct {
				EventID        string `json:"event_id"`
				OrganizationID string `json:"organization_id"`
				Slug           string `json:"slug"`
				Title          string `json:"title"`
				Status         string `json:"status"`
				StartsAt       string `json:"starts_at"`
				City           string `json:"city"`
				IsFree         bool   `json:"is_free"`
				CancelledAt    string `json:"cancelled_at"`
			}{
				EventID:        updated.ID,
				OrganizationID: updated.OrganizationID,
				Slug:           updated.Slug,
				Title:          updated.Title,
				Status:         string(updated.Status),
				StartsAt:       updated.StartsAt.UTC().Format(time.RFC3339Nano),
				City:           updated.City,
				IsFree:         true,
				CancelledAt:    now.UTC().Format(time.RFC3339Nano),
			})
		default:
			return nil
		}
	})
	if err != nil {
		return domain.EventDetails{}, err
	}
	return uc.repo.GetEventByID(ctx, eventID)
}

// BuildEventICS formats an RFC 5545 iCalendar document for GET /v1/events/{id}/calendar.ics.
func (uc *EventUseCase) BuildEventICS(ctx context.Context, viewerUserID, eventID string) (string, string, error) {
	ev, err := uc.GetEvent(ctx, viewerUserID, eventID)
	if err != nil {
		return "", "", err
	}
	eventURL := uc.cfg.AppBaseURL + "/events/" + ev.Event.Slug
	return domain.FormatEventICS(ev, eventURL, uc.now()), ev.Event.Slug, nil
}

// ListOrganizationEvents lists upcoming or past events for an organization using keyset cursor pagination.
// Custom status filtering requires staff+ membership in the target organization.
func (uc *EventUseCase) ListOrganizationEvents(
	ctx context.Context,
	viewerUserID, idOrSlug, when string,
	statusFilter *domain.EventStatus,
	limit int,
	cursor string,
) ([]domain.EventSummary, *string, error) {
	org, err := resolveOrgByIDOrSlug(ctx, uc.repo, idOrSlug)
	if err != nil {
		return nil, nil, err
	}

	whenMode := strings.ToLower(strings.TrimSpace(when))
	if whenMode == "" {
		whenMode = "upcoming"
	}
	if whenMode != "upcoming" && whenMode != "past" {
		return nil, nil, fmt.Errorf("%w: when must be upcoming or past", domain.ErrValidation)
	}

	var statuses []domain.EventStatus
	if statusFilter != nil {
		if viewerUserID == "" {
			return nil, nil, domain.ErrUnauthorized
		}
		if _, err := uc.orgs.RequireOrgRole(ctx, uc.repo, org.ID, viewerUserID, domain.RoleStaff); err != nil {
			return nil, nil, err
		}
		statuses = []domain.EventStatus{*statusFilter}
	} else {
		if whenMode == "upcoming" {
			statuses = []domain.EventStatus{domain.EventPublished, domain.EventClosed}
		} else {
			statuses = []domain.EventStatus{domain.EventPublished, domain.EventClosed, domain.EventCompleted}
		}
	}

	limit = clampLimit(limit)
	afterTime, afterID, err := decodeTimeUUIDCursor(cursor)
	if err != nil {
		return nil, nil, err
	}

	now := uc.now()
	var rows []domain.EventSummary
	if whenMode == "upcoming" {
		rows, err = uc.repo.ListOrganizationUpcomingEvents(ctx, org.ID, now, statuses, afterTime, afterID, limit+1)
	} else {
		rows, err = uc.repo.ListOrganizationPastEvents(ctx, org.ID, now, statuses, afterTime, afterID, limit+1)
	}
	if err != nil {
		return nil, nil, err
	}

	var nextCursor *string
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		c := encodeTimeUUIDCursor(last.StartsAt, last.ID)
		nextCursor = &c
	}
	return rows, nextCursor, nil
}

// ListCategories returns all categories and popular tags for event creation/discovery.
func (uc *EventUseCase) ListCategories(ctx context.Context) ([]domain.Category, []domain.Tag, error) {
	cats, err := uc.repo.ListCategories(ctx)
	if err != nil {
		return nil, nil, err
	}
	tags, err := uc.repo.ListPopularTags(ctx, 30)
	if err != nil {
		return nil, nil, err
	}
	return cats, tags, nil
}

// AdminListEvents lists events newest-published first for post-publish admin review.
func (uc *EventUseCase) AdminListEvents(
	ctx context.Context,
	actorUserID string,
	statusFilter *domain.EventStatus,
	limit int,
	cursor string,
) ([]domain.AdminEventItem, *string, error) {
	if err := uc.requireAdmin(ctx, uc.repo, actorUserID); err != nil {
		return nil, nil, err
	}

	limit = clampLimit(limit)
	afterTime, afterID, err := decodeTimeUUIDCursor(cursor)
	if err != nil {
		return nil, nil, err
	}

	items, err := uc.repo.ListAdminEvents(ctx, statusFilter, afterTime, afterID, limit+1)
	if err != nil {
		return nil, nil, err
	}

	var nextCursor *string
	if len(items) > limit {
		items = items[:limit]
		last := items[len(items)-1]
		sortTS := last.CreatedAt
		if last.PublishedAt != nil {
			sortTS = *last.PublishedAt
		}
		c := encodeTimeUUIDCursor(sortTS, last.Event.ID)
		nextCursor = &c
	}
	return items, nextCursor, nil
}

// AdminUnpublishEvent takes down a published/closed event back to draft while keeping ever_published=true.
func (uc *EventUseCase) AdminUnpublishEvent(ctx context.Context, correlationID, actorUserID, eventID string) (domain.EventDetails, error) {
	now := uc.now()
	err := uc.tx.RunInTx(ctx, func(txCtx context.Context, r EventRepo) error {
		if err := uc.requireAdmin(txCtx, r, actorUserID); err != nil {
			return err
		}
		cur, err := r.GetEventByIDForUpdate(txCtx, eventID)
		if err != nil {
			return err
		}
		if cur.Status != domain.EventPublished && cur.Status != domain.EventClosed {
			return &domain.ConflictError{
				Code:    "invalid_state",
				Message: fmt.Sprintf("cannot unpublish event in %s status", cur.Status),
			}
		}

		updated, err := r.UpdateEventStatus(txCtx, eventID, domain.EventDraft, true, cur.PublishedAt, &now, now)
		if err != nil {
			return err
		}

		catSlug, cats, err := resolveEventCategoryMeta(txCtx, r, updated.CategoryID)
		if err != nil {
			return err
		}
		return emitEventUpdatedOutbox(txCtx, r, updated, catSlug, cats, true, correlationID, now)
	})
	if err != nil {
		return domain.EventDetails{}, err
	}
	return uc.repo.GetEventByID(ctx, eventID)
}

// AdminListUsers searches users by email/name with UUIDv7 keyset cursor pagination (admin only).
func (uc *EventUseCase) AdminListUsers(ctx context.Context, actorUserID, rawQuery string, limit int, cursor string) ([]domain.User, *string, error) {
	if err := uc.requireAdmin(ctx, uc.repo, actorUserID); err != nil {
		return nil, nil, err
	}

	limit = clampLimit(limit)
	if cursor != "" {
		if _, err := uuid.Parse(cursor); err != nil {
			return nil, nil, fmt.Errorf("%w: invalid cursor", domain.ErrValidation)
		}
	}

	var qPtr *string
	if trimmed := strings.TrimSpace(rawQuery); trimmed != "" {
		escaped := escapeLikePattern(trimmed)
		qPtr = &escaped
	}

	rows, err := uc.repo.ListAdminUsers(ctx, qPtr, cursor, limit+1)
	if err != nil {
		return nil, nil, err
	}

	var nextCursor *string
	if len(rows) > limit {
		rows = rows[:limit]
		lastID := rows[len(rows)-1].ID
		nextCursor = &lastID
	}
	return rows, nextCursor, nil
}

func (uc *EventUseCase) requireAdmin(ctx context.Context, r OrgRepo, userID string) error {
	user, err := r.GetUserByID(ctx, userID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return domain.ErrUnauthorized
		}
		return err
	}
	if !user.IsAdmin {
		return domain.ErrForbidden
	}
	return nil
}

func resolveOrgByIDOrSlug(ctx context.Context, r OrgRepo, idOrSlug string) (domain.Organization, error) {
	trimmed := strings.TrimSpace(idOrSlug)
	if trimmed == "" {
		return domain.Organization{}, domain.ErrNotFound
	}
	if _, err := uuid.Parse(trimmed); err == nil {
		return r.GetOrganizationByID(ctx, trimmed)
	}
	slug, err := domain.NormalizeSlug(trimmed)
	if err != nil {
		return domain.Organization{}, domain.ErrNotFound
	}
	return r.GetOrganizationBySlug(ctx, slug)
}

func replaceEventTags(ctx context.Context, r EventRepo, eventID string, tags []domain.Tag, now time.Time) error {
	if err := r.DeleteEventTags(ctx, eventID); err != nil {
		return err
	}
	for _, t := range tags {
		tid, err := newUUIDv7()
		if err != nil {
			return err
		}
		saved, err := r.UpsertTag(ctx, domain.Tag{
			ID:        tid,
			Slug:      t.Slug,
			Name:      t.Name,
			CreatedAt: now,
		})
		if err != nil {
			return err
		}
		if err := r.InsertEventTag(ctx, eventID, saved.ID); err != nil {
			return err
		}
	}
	return nil
}

func resolveEventCategoryMeta(ctx context.Context, r EventRepo, categoryID *string) (*string, []string, error) {
	if categoryID == nil {
		return nil, []string{}, nil
	}
	cat, err := r.GetCategoryByID(ctx, *categoryID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, []string{}, nil
		}
		return nil, nil, err
	}
	slug := cat.Slug
	return &slug, []string{slug}, nil
}

func emitEventUpdatedOutbox(
	ctx context.Context,
	r OrgRepo,
	ev domain.Event,
	catSlug *string,
	cats []string,
	unpublishedByAdmin bool,
	correlationID string,
	now time.Time,
) error {
	return emitOutboxJSON(ctx, r, "core.event.updated", "event:"+ev.ID, correlationID, struct {
		EventID            string   `json:"event_id"`
		OrganizationID     string   `json:"organization_id"`
		Slug               string   `json:"slug"`
		Title              string   `json:"title"`
		Status             string   `json:"status"`
		EverPublished      bool     `json:"ever_published"`
		StartsAt           string   `json:"starts_at"`
		EndsAt             string   `json:"ends_at"`
		Timezone           string   `json:"timezone"`
		City               string   `json:"city"`
		Format             string   `json:"format"`
		CategorySlug       *string  `json:"category_slug"`
		Categories         []string `json:"categories"`
		IsFree             bool     `json:"is_free"`
		UnpublishedByAdmin bool     `json:"unpublished_by_admin"`
		UpdatedAt          string   `json:"updated_at"`
	}{
		EventID:            ev.ID,
		OrganizationID:     ev.OrganizationID,
		Slug:               ev.Slug,
		Title:              ev.Title,
		Status:             string(ev.Status),
		EverPublished:      ev.EverPublished,
		StartsAt:           ev.StartsAt.UTC().Format(time.RFC3339Nano),
		EndsAt:             ev.EndsAt.UTC().Format(time.RFC3339Nano),
		Timezone:           ev.Timezone,
		City:               ev.City,
		Format:             string(ev.Format),
		CategorySlug:       catSlug,
		Categories:         cats,
		IsFree:             true,
		UnpublishedByAdmin: unpublishedByAdmin,
		UpdatedAt:          now.UTC().Format(time.RFC3339Nano),
	})
}

func emitOutboxJSON(ctx context.Context, r OrgRepo, eventType, subject, correlationID string, data any) error {
	evtID, err := newUUIDv7()
	if err != nil {
		return err
	}
	if correlationID == "" {
		correlationID = evtID
	}
	payload, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("marshal %s payload: %w", eventType, err)
	}
	return r.SaveOutboxEvent(ctx, OutboxEvent{
		ID:            evtID,
		EventType:     eventType,
		SchemaVersion: 1,
		Subject:       subject,
		CorrelationID: correlationID,
		Payload:       payload,
	})
}

func encodeTimeUUIDCursor(ts time.Time, id string) string {
	raw := ts.UTC().Format(time.RFC3339Nano) + "|" + id
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeTimeUUIDCursor(cursor string) (*time.Time, string, error) {
	trimmed := strings.TrimSpace(cursor)
	if trimmed == "" {
		return nil, "", nil
	}
	decoded, err := base64.RawURLEncoding.DecodeString(trimmed)
	if err != nil {
		return nil, "", fmt.Errorf("%w: invalid cursor", domain.ErrValidation)
	}
	parts := strings.SplitN(string(decoded), "|", 2)
	if len(parts) != 2 {
		return nil, "", fmt.Errorf("%w: invalid cursor", domain.ErrValidation)
	}
	ts, err := time.Parse(time.RFC3339Nano, parts[0])
	if err != nil {
		return nil, "", fmt.Errorf("%w: invalid cursor timestamp", domain.ErrValidation)
	}
	if _, err := uuid.Parse(parts[1]); err != nil {
		return nil, "", fmt.Errorf("%w: invalid cursor id", domain.ErrValidation)
	}
	utc := ts.UTC()
	return &utc, parts[1], nil
}

func escapeLikePattern(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}
