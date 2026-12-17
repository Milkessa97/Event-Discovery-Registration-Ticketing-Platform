package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"event-platform/services/core/internal/adapters/postgres/sqlcdb"
	"event-platform/services/core/internal/app"
	"event-platform/services/core/internal/domain"
)

// EventStore implements app.EventTxManager and app.EventRepo using sqlc over pgx/v5.
type EventStore struct {
	*OrgStore
}

// NewEventStore constructs an EventStore backed by pool.
func NewEventStore(pool *pgxpool.Pool) *EventStore {
	return &EventStore{
		OrgStore: NewOrgStore(pool),
	}
}

// RunInTx executes fn inside a single PostgreSQL transaction spanning org and event writes.
func (s *EventStore) RunInTx(ctx context.Context, fn func(ctx context.Context, repo app.EventRepo) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin event tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	txRepo := &eventTxRepo{
		orgTxRepo: &orgTxRepo{
			tx: tx,
			q:  sqlcdb.New(tx),
		},
	}
	if err := fn(ctx, txRepo); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit event tx: %w", err)
	}
	return nil
}

func (s *EventStore) txAdapter() *eventTxRepo {
	return &eventTxRepo{orgTxRepo: &orgTxRepo{q: s.q}}
}

func (s *EventStore) ListCategories(ctx context.Context) ([]domain.Category, error) {
	return s.txAdapter().ListCategories(ctx)
}

func (s *EventStore) GetCategoryByID(ctx context.Context, id string) (domain.Category, error) {
	return s.txAdapter().GetCategoryByID(ctx, id)
}

func (s *EventStore) ListPopularTags(ctx context.Context, limit int) ([]domain.Tag, error) {
	return s.txAdapter().ListPopularTags(ctx, limit)
}

func (s *EventStore) UpsertTag(ctx context.Context, tag domain.Tag) (domain.Tag, error) {
	return s.txAdapter().UpsertTag(ctx, tag)
}

func (s *EventStore) DeleteEventTags(ctx context.Context, eventID string) error {
	return s.txAdapter().DeleteEventTags(ctx, eventID)
}

func (s *EventStore) InsertEventTag(ctx context.Context, eventID, tagID string) error {
	return s.txAdapter().InsertEventTag(ctx, eventID, tagID)
}

func (s *EventStore) ListEventTags(ctx context.Context, eventID string) ([]domain.Tag, error) {
	return s.txAdapter().ListEventTags(ctx, eventID)
}

func (s *EventStore) ListUserWritableOrganizations(ctx context.Context, userID string) ([]string, error) {
	return s.txAdapter().ListUserWritableOrganizations(ctx, userID)
}

func (s *EventStore) InsertEvent(ctx context.Context, ev domain.Event) (domain.Event, error) {
	return s.txAdapter().InsertEvent(ctx, ev)
}

func (s *EventStore) GetEventByID(ctx context.Context, id string) (domain.EventDetails, error) {
	return s.txAdapter().GetEventByID(ctx, id)
}

func (s *EventStore) GetEventBySlug(ctx context.Context, slug string) (domain.EventDetails, error) {
	return s.txAdapter().GetEventBySlug(ctx, slug)
}

func (s *EventStore) GetEventByIDForUpdate(ctx context.Context, id string) (domain.Event, error) {
	return s.txAdapter().GetEventByIDForUpdate(ctx, id)
}

func (s *EventStore) UpdateEvent(ctx context.Context, ev domain.Event) (domain.Event, error) {
	return s.txAdapter().UpdateEvent(ctx, ev)
}

func (s *EventStore) UpdateEventStatus(ctx context.Context, eventID string, status domain.EventStatus, everPublished bool, publishedAt, unpublishedByAdminAt *time.Time, updatedAt time.Time) (domain.Event, error) {
	return s.txAdapter().UpdateEventStatus(ctx, eventID, status, everPublished, publishedAt, unpublishedByAdminAt, updatedAt)
}

func (s *EventStore) DeleteDraftEvent(ctx context.Context, eventID string) (bool, error) {
	return s.txAdapter().DeleteDraftEvent(ctx, eventID)
}

func (s *EventStore) ListOrganizationUpcomingEvents(ctx context.Context, orgID string, now time.Time, statuses []domain.EventStatus, afterTime *time.Time, afterID string, limit int) ([]domain.EventSummary, error) {
	return s.txAdapter().ListOrganizationUpcomingEvents(ctx, orgID, now, statuses, afterTime, afterID, limit)
}

func (s *EventStore) ListOrganizationPastEvents(ctx context.Context, orgID string, now time.Time, statuses []domain.EventStatus, afterTime *time.Time, afterID string, limit int) ([]domain.EventSummary, error) {
	return s.txAdapter().ListOrganizationPastEvents(ctx, orgID, now, statuses, afterTime, afterID, limit)
}

func (s *EventStore) ListAdminEvents(ctx context.Context, statusFilter *domain.EventStatus, afterTime *time.Time, afterID string, limit int) ([]domain.AdminEventItem, error) {
	return s.txAdapter().ListAdminEvents(ctx, statusFilter, afterTime, afterID, limit)
}

func (s *EventStore) ListAdminUsers(ctx context.Context, query *string, afterID string, limit int) ([]domain.User, error) {
	return s.txAdapter().ListAdminUsers(ctx, query, afterID, limit)
}

type eventTxRepo struct {
	*orgTxRepo
}

func (r *eventTxRepo) ListCategories(ctx context.Context) ([]domain.Category, error) {
	rows, err := r.q.ListCategories(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Category, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.Category{
			ID:        fromPGUUID(row.ID),
			Slug:      row.Slug,
			Name:      row.Name,
			CreatedAt: row.CreatedAt.Time.UTC(),
		})
	}
	return out, nil
}

func (r *eventTxRepo) GetCategoryByID(ctx context.Context, id string) (domain.Category, error) {
	cid, err := toPGUUID(id)
	if err != nil {
		return domain.Category{}, domain.ErrNotFound
	}
	row, err := r.q.GetCategoryByID(ctx, cid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Category{}, domain.ErrNotFound
		}
		return domain.Category{}, err
	}
	return domain.Category{
		ID:        fromPGUUID(row.ID),
		Slug:      row.Slug,
		Name:      row.Name,
		CreatedAt: row.CreatedAt.Time.UTC(),
	}, nil
}

func (r *eventTxRepo) ListPopularTags(ctx context.Context, limit int) ([]domain.Tag, error) {
	rows, err := r.q.ListPopularTags(ctx, int32(limit))
	if err != nil {
		return nil, err
	}
	out := make([]domain.Tag, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.Tag{
			ID:        fromPGUUID(row.ID),
			Slug:      row.Slug,
			Name:      row.Name,
			CreatedAt: row.CreatedAt.Time.UTC(),
		})
	}
	return out, nil
}

func (r *eventTxRepo) UpsertTag(ctx context.Context, tag domain.Tag) (domain.Tag, error) {
	tid, err := toPGUUID(tag.ID)
	if err != nil {
		return domain.Tag{}, err
	}
	row, err := r.q.UpsertTag(ctx, sqlcdb.UpsertTagParams{
		ID:        tid,
		Slug:      tag.Slug,
		Name:      tag.Name,
		CreatedAt: toPGTime(tag.CreatedAt),
	})
	if err != nil {
		return domain.Tag{}, err
	}
	return domain.Tag{
		ID:        fromPGUUID(row.ID),
		Slug:      row.Slug,
		Name:      row.Name,
		CreatedAt: row.CreatedAt.Time.UTC(),
	}, nil
}

func (r *eventTxRepo) DeleteEventTags(ctx context.Context, eventID string) error {
	eid, err := toPGUUID(eventID)
	if err != nil {
		return domain.ErrNotFound
	}
	return r.q.DeleteEventTags(ctx, eid)
}

func (r *eventTxRepo) InsertEventTag(ctx context.Context, eventID, tagID string) error {
	eid, err := toPGUUID(eventID)
	if err != nil {
		return err
	}
	tid, err := toPGUUID(tagID)
	if err != nil {
		return err
	}
	return r.q.InsertEventTag(ctx, sqlcdb.InsertEventTagParams{
		EventID: eid,
		TagID:   tid,
	})
}

func (r *eventTxRepo) ListEventTags(ctx context.Context, eventID string) ([]domain.Tag, error) {
	eid, err := toPGUUID(eventID)
	if err != nil {
		return nil, domain.ErrNotFound
	}
	rows, err := r.q.ListEventTags(ctx, eid)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Tag, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.Tag{
			ID:   fromPGUUID(row.ID),
			Slug: row.Slug,
			Name: row.Name,
		})
	}
	return out, nil
}

func (r *eventTxRepo) ListUserWritableOrganizations(ctx context.Context, userID string) ([]string, error) {
	uid, err := toPGUUID(userID)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ListUserWritableOrganizations(ctx, uid)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows))
	for _, id := range rows {
		out = append(out, fromPGUUID(id))
	}
	return out, nil
}

func (r *eventTxRepo) InsertEvent(ctx context.Context, ev domain.Event) (domain.Event, error) {
	eid, err := toPGUUID(ev.ID)
	if err != nil {
		return domain.Event{}, err
	}
	oid, err := toPGUUID(ev.OrganizationID)
	if err != nil {
		return domain.Event{}, err
	}
	cid, err := toOptionalPGUUIDPtr(ev.CategoryID)
	if err != nil {
		return domain.Event{}, err
	}
	cb, err := toPGUUID(ev.CreatedBy)
	if err != nil {
		return domain.Event{}, err
	}
	coverBytes, err := marshalCoverImage(ev.CoverImage)
	if err != nil {
		return domain.Event{}, err
	}

	row, err := r.q.InsertEvent(ctx, sqlcdb.InsertEventParams{
		ID:                   eid,
		OrganizationID:       oid,
		Slug:                 ev.Slug,
		Title:                ev.Title,
		Description:          ev.Description,
		CategoryID:           cid,
		Status:               string(ev.Status),
		EverPublished:        ev.EverPublished,
		PublishedAt:          toPGTimePtr(ev.PublishedAt),
		UnpublishedByAdminAt: toPGTimePtr(ev.UnpublishedByAdminAt),
		StartsAt:             toPGTime(ev.StartsAt),
		EndsAt:               toPGTime(ev.EndsAt),
		Timezone:             ev.Timezone,
		City:                 ev.City,
		Format:               string(ev.Format),
		VenueName:            toPGText(ev.VenueName),
		VenueAddress:         toPGText(ev.VenueAddress),
		OnlineUrl:            toPGText(ev.OnlineURL),
		CoverImage:           coverBytes,
		CreatedBy:            cb,
		CreatedAt:            toPGTime(ev.CreatedAt),
		UpdatedAt:            toPGTime(ev.UpdatedAt),
	})
	if err != nil {
		return domain.Event{}, mapPGEventError(err)
	}
	return mapEventModel(row), nil
}

func (r *eventTxRepo) GetEventByID(ctx context.Context, id string) (domain.EventDetails, error) {
	eid, err := toPGUUID(id)
	if err != nil {
		return domain.EventDetails{}, domain.ErrNotFound
	}
	row, err := r.q.GetEventByID(ctx, eid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.EventDetails{}, domain.ErrNotFound
		}
		return domain.EventDetails{}, err
	}
	tags, err := r.ListEventTags(ctx, fromPGUUID(row.ID))
	if err != nil {
		return domain.EventDetails{}, err
	}
	return mapEventDetails(
		row.ID, row.OrganizationID, row.Slug, row.Title, row.Description, row.CategoryID,
		row.Status, row.EverPublished, row.PublishedAt, row.UnpublishedByAdminAt,
		row.StartsAt, row.EndsAt, row.Timezone, row.City, row.Format,
		row.VenueName, row.VenueAddress, row.OnlineUrl, row.CoverImage,
		row.CreatedBy, row.CreatedAt, row.UpdatedAt,
		row.OrgSlug, row.OrgName, row.OrgLogoUrl, row.OrgVerified,
		row.CategorySlug, row.CategoryName, tags,
	), nil
}

func (r *eventTxRepo) GetEventBySlug(ctx context.Context, slug string) (domain.EventDetails, error) {
	row, err := r.q.GetEventBySlug(ctx, slug)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.EventDetails{}, domain.ErrNotFound
		}
		return domain.EventDetails{}, err
	}
	tags, err := r.ListEventTags(ctx, fromPGUUID(row.ID))
	if err != nil {
		return domain.EventDetails{}, err
	}
	return mapEventDetails(
		row.ID, row.OrganizationID, row.Slug, row.Title, row.Description, row.CategoryID,
		row.Status, row.EverPublished, row.PublishedAt, row.UnpublishedByAdminAt,
		row.StartsAt, row.EndsAt, row.Timezone, row.City, row.Format,
		row.VenueName, row.VenueAddress, row.OnlineUrl, row.CoverImage,
		row.CreatedBy, row.CreatedAt, row.UpdatedAt,
		row.OrgSlug, row.OrgName, row.OrgLogoUrl, row.OrgVerified,
		row.CategorySlug, row.CategoryName, tags,
	), nil
}

func (r *eventTxRepo) GetEventByIDForUpdate(ctx context.Context, id string) (domain.Event, error) {
	eid, err := toPGUUID(id)
	if err != nil {
		return domain.Event{}, domain.ErrNotFound
	}
	row, err := r.q.GetEventByIDForUpdate(ctx, eid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Event{}, domain.ErrNotFound
		}
		return domain.Event{}, err
	}
	return mapEventModel(row), nil
}

func (r *eventTxRepo) UpdateEvent(ctx context.Context, ev domain.Event) (domain.Event, error) {
	eid, err := toPGUUID(ev.ID)
	if err != nil {
		return domain.Event{}, domain.ErrNotFound
	}
	cid, err := toOptionalPGUUIDPtr(ev.CategoryID)
	if err != nil {
		return domain.Event{}, err
	}
	coverBytes, err := marshalCoverImage(ev.CoverImage)
	if err != nil {
		return domain.Event{}, err
	}
	row, err := r.q.UpdateEvent(ctx, sqlcdb.UpdateEventParams{
		ID:           eid,
		Slug:         ev.Slug,
		Title:        ev.Title,
		Description:  ev.Description,
		CategoryID:   cid,
		StartsAt:     toPGTime(ev.StartsAt),
		EndsAt:       toPGTime(ev.EndsAt),
		Timezone:     ev.Timezone,
		City:         ev.City,
		Format:       string(ev.Format),
		VenueName:    toPGText(ev.VenueName),
		VenueAddress: toPGText(ev.VenueAddress),
		OnlineUrl:    toPGText(ev.OnlineURL),
		CoverImage:   coverBytes,
		UpdatedAt:    toPGTime(ev.UpdatedAt),
	})
	if err != nil {
		return domain.Event{}, mapPGEventError(err)
	}
	return mapEventModel(row), nil
}

func (r *eventTxRepo) UpdateEventStatus(
	ctx context.Context,
	eventID string,
	status domain.EventStatus,
	everPublished bool,
	publishedAt, unpublishedByAdminAt *time.Time,
	updatedAt time.Time,
) (domain.Event, error) {
	eid, err := toPGUUID(eventID)
	if err != nil {
		return domain.Event{}, domain.ErrNotFound
	}
	row, err := r.q.UpdateEventStatus(ctx, sqlcdb.UpdateEventStatusParams{
		ID:                   eid,
		Status:               string(status),
		EverPublished:        everPublished,
		PublishedAt:          toPGTimePtr(publishedAt),
		UnpublishedByAdminAt: toPGTimePtr(unpublishedByAdminAt),
		UpdatedAt:            toPGTime(updatedAt),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Event{}, domain.ErrNotFound
		}
		return domain.Event{}, err
	}
	return mapEventModel(row), nil
}

func (r *eventTxRepo) DeleteDraftEvent(ctx context.Context, eventID string) (bool, error) {
	eid, err := toPGUUID(eventID)
	if err != nil {
		return false, domain.ErrNotFound
	}
	n, err := r.q.DeleteDraftEvent(ctx, eid)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

func (r *eventTxRepo) ListOrganizationUpcomingEvents(
	ctx context.Context,
	orgID string,
	now time.Time,
	statuses []domain.EventStatus,
	afterTime *time.Time,
	afterID string,
	limit int,
) ([]domain.EventSummary, error) {
	oid, err := toPGUUID(orgID)
	if err != nil {
		return nil, domain.ErrNotFound
	}
	aid, err := toOptionalPGUUID(afterID)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ListOrganizationUpcomingEvents(ctx, sqlcdb.ListOrganizationUpcomingEventsParams{
		OrganizationID: oid,
		EndsAt:         toPGTime(now),
		Limit:          int32(limit),
		Statuses:       toStringStatuses(statuses),
		AfterTime:      toPGTimePtr(afterTime),
		AfterID:        aid,
	})
	if err != nil {
		return nil, err
	}
	out := make([]domain.EventSummary, 0, len(rows))
	for _, row := range rows {
		out = append(out, mapSummaryFields(
			row.ID, row.OrganizationID, row.Slug, row.Title, row.Status,
			row.StartsAt, row.EndsAt, row.Timezone, row.City, row.Format,
			row.CoverImage, row.OrgSlug, row.OrgName, row.OrgLogoUrl, row.OrgVerified,
		))
	}
	return out, nil
}

func (r *eventTxRepo) ListOrganizationPastEvents(
	ctx context.Context,
	orgID string,
	now time.Time,
	statuses []domain.EventStatus,
	afterTime *time.Time,
	afterID string,
	limit int,
) ([]domain.EventSummary, error) {
	oid, err := toPGUUID(orgID)
	if err != nil {
		return nil, domain.ErrNotFound
	}
	aid, err := toOptionalPGUUID(afterID)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ListOrganizationPastEvents(ctx, sqlcdb.ListOrganizationPastEventsParams{
		OrganizationID: oid,
		EndsAt:         toPGTime(now),
		Limit:          int32(limit),
		Statuses:       toStringStatuses(statuses),
		AfterTime:      toPGTimePtr(afterTime),
		AfterID:        aid,
	})
	if err != nil {
		return nil, err
	}
	out := make([]domain.EventSummary, 0, len(rows))
	for _, row := range rows {
		out = append(out, mapSummaryFields(
			row.ID, row.OrganizationID, row.Slug, row.Title, row.Status,
			row.StartsAt, row.EndsAt, row.Timezone, row.City, row.Format,
			row.CoverImage, row.OrgSlug, row.OrgName, row.OrgLogoUrl, row.OrgVerified,
		))
	}
	return out, nil
}

func (r *eventTxRepo) ListAdminEvents(
	ctx context.Context,
	statusFilter *domain.EventStatus,
	afterTime *time.Time,
	afterID string,
	limit int,
) ([]domain.AdminEventItem, error) {
	var sf pgtype.Text
	if statusFilter != nil {
		sf = pgtype.Text{String: string(*statusFilter), Valid: true}
	}
	aid, err := toOptionalPGUUID(afterID)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ListAdminEvents(ctx, sqlcdb.ListAdminEventsParams{
		Limit:        int32(limit),
		StatusFilter: sf,
		AfterTime:    toPGTimePtr(afterTime),
		AfterID:      aid,
	})
	if err != nil {
		return nil, err
	}
	out := make([]domain.AdminEventItem, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.AdminEventItem{
			Event: mapSummaryFields(
				row.ID, row.OrganizationID, row.Slug, row.Title, row.Status,
				row.StartsAt, row.EndsAt, row.Timezone, row.City, row.Format,
				row.CoverImage, row.OrgSlug, row.OrgName, row.OrgLogoUrl, row.OrgVerified,
			),
			EverPublished:        row.EverPublished,
			PublishedAt:          fromPGTimePtr(row.PublishedAt),
			UnpublishedByAdminAt: fromPGTimePtr(row.UnpublishedByAdminAt),
			CreatedAt:            row.CreatedAt.Time.UTC(),
		})
	}
	return out, nil
}

func (r *eventTxRepo) ListAdminUsers(ctx context.Context, query *string, afterID string, limit int) ([]domain.User, error) {
	aid, err := toOptionalPGUUID(afterID)
	if err != nil {
		return nil, err
	}
	rows, err := r.q.ListAdminUsers(ctx, sqlcdb.ListAdminUsersParams{
		Limit:   int32(limit),
		Query:   toPGText(query),
		AfterID: aid,
	})
	if err != nil {
		return nil, err
	}
	out := make([]domain.User, 0, len(rows))
	for _, row := range rows {
		out = append(out, domain.User{
			ID:        fromPGUUID(row.ID),
			Email:     row.Email,
			Name:      row.Name,
			City:      fromPGText(row.City),
			Language:  row.Language,
			IsAdmin:   row.IsAdmin,
			CreatedAt: row.CreatedAt.Time.UTC(),
			UpdatedAt: row.UpdatedAt.Time.UTC(),
		})
	}
	return out, nil
}

func mapEventModel(row sqlcdb.Event) domain.Event {
	var catID *string
	if row.CategoryID.Valid {
		s := fromPGUUID(row.CategoryID)
		catID = &s
	}
	return domain.Event{
		ID:                   fromPGUUID(row.ID),
		OrganizationID:       fromPGUUID(row.OrganizationID),
		Slug:                 row.Slug,
		Title:                row.Title,
		Description:          row.Description,
		CategoryID:           catID,
		Status:               domain.EventStatus(row.Status),
		EverPublished:        row.EverPublished,
		PublishedAt:          fromPGTimePtr(row.PublishedAt),
		UnpublishedByAdminAt: fromPGTimePtr(row.UnpublishedByAdminAt),
		StartsAt:             row.StartsAt.Time.UTC(),
		EndsAt:               row.EndsAt.Time.UTC(),
		Timezone:             row.Timezone,
		City:                 row.City,
		Format:               domain.EventFormat(row.Format),
		VenueName:            fromPGText(row.VenueName),
		VenueAddress:         fromPGText(row.VenueAddress),
		OnlineURL:            fromPGText(row.OnlineUrl),
		CoverImage:           unmarshalCoverImage(row.CoverImage),
		CreatedBy:            fromPGUUID(row.CreatedBy),
		CreatedAt:            row.CreatedAt.Time.UTC(),
		UpdatedAt:            row.UpdatedAt.Time.UTC(),
	}
}

func mapEventDetails(
	id, orgID pgtype.UUID,
	slug, title, description string,
	categoryID pgtype.UUID,
	status string,
	everPublished bool,
	publishedAt, unpublishedAt, startsAt, endsAt pgtype.Timestamptz,
	timezone, city, format string,
	venueName, venueAddr, onlineURL pgtype.Text,
	coverJSON []byte,
	createdBy pgtype.UUID,
	createdAt, updatedAt pgtype.Timestamptz,
	orgSlug, orgName string,
	orgLogo pgtype.Text,
	orgVerified bool,
	catSlug, catName pgtype.Text,
	tags []domain.Tag,
) domain.EventDetails {
	var catID *string
	var category *domain.Category
	if categoryID.Valid {
		s := fromPGUUID(categoryID)
		catID = &s
		category = &domain.Category{
			ID:   s,
			Slug: catSlug.String,
			Name: catName.String,
		}
	}
	return domain.EventDetails{
		Event: domain.Event{
			ID:                   fromPGUUID(id),
			OrganizationID:       fromPGUUID(orgID),
			Slug:                 slug,
			Title:                title,
			Description:          description,
			CategoryID:           catID,
			Status:               domain.EventStatus(status),
			EverPublished:        everPublished,
			PublishedAt:          fromPGTimePtr(publishedAt),
			UnpublishedByAdminAt: fromPGTimePtr(unpublishedAt),
			StartsAt:             startsAt.Time.UTC(),
			EndsAt:               endsAt.Time.UTC(),
			Timezone:             timezone,
			City:                 city,
			Format:               domain.EventFormat(format),
			VenueName:            fromPGText(venueName),
			VenueAddress:         fromPGText(venueAddr),
			OnlineURL:            fromPGText(onlineURL),
			CoverImage:           unmarshalCoverImage(coverJSON),
			CreatedBy:            fromPGUUID(createdBy),
			CreatedAt:            createdAt.Time.UTC(),
			UpdatedAt:            updatedAt.Time.UTC(),
		},
		Organization: domain.Organization{
			ID:       fromPGUUID(orgID),
			Slug:     orgSlug,
			Name:     orgName,
			LogoURL:  fromPGText(orgLogo),
			Verified: orgVerified,
		},
		Category:     category,
		Tags:         tags,
		PriceSummary: domain.PriceSummary{IsFree: true},
	}
}

func toOptionalPGUUIDPtr(s *string) (pgtype.UUID, error) {
	if s == nil || *s == "" {
		return pgtype.UUID{}, nil
	}
	return toPGUUID(*s)
}

func toStringStatuses(in []domain.EventStatus) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		out = append(out, string(s))
	}
	return out
}

func mapPGEventError(err error) error {
	if err == nil {
		return nil
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		switch pgErr.ConstraintName {
		case "uq_events_slug":
			return &domain.ConflictError{Code: "slug_taken", Message: "event slug is already taken"}
		default:
			return &domain.ConflictError{Code: "conflict", Message: "duplicate resource"}
		}
	}
	return err
}
