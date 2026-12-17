package postgres_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	pgadapter "event-platform/services/core/internal/adapters/postgres"
	"event-platform/services/core/internal/app"
	"event-platform/services/core/internal/domain"
)

func TestEventStore_PostgresLifecyclePaginationAndConstraints(t *testing.T) {
	ctx := context.Background()
	pool := startCorePostgres(t)

	orgStore := pgadapter.NewOrgStore(pool)
	eventStore := pgadapter.NewEventStore(pool)
	orgUC := app.NewOrgUseCase(orgStore, orgStore, nil, nil, app.OrgConfig{SecretPepper: "pg-event-pepper"})
	eventUC := app.NewEventUseCase(eventStore, eventStore, orgUC, app.EventConfig{AppBaseURL: "http://localhost:3000"})

	ownerID := seedTestUser(t, ctx, pool, "evt-owner@example.com", "Selam")
	adminID := seedTestUser(t, ctx, pool, "evt-admin@example.com", "Platform Admin")
	_, err := pool.Exec(ctx, `UPDATE users SET is_admin = TRUE WHERE id = $1`, adminID)
	require.NoError(t, err)

	catID, err := uuid.NewV7()
	require.NoError(t, err)
	now := time.Now().UTC()
	_, err = pool.Exec(
		ctx,
		`INSERT INTO categories (id, slug, name, created_at) VALUES ($1, 'bootcamp', 'Bootcamp', $2)`,
		catID, now,
	)
	require.NoError(t, err)

	t.Run("atomic_first_event_org_creation_publish_admin_unpublish_and_delete_guard", func(t *testing.T) {
		catStr := catID.String()
		startsAt := now.Add(24 * time.Hour)
		details, cErr := eventUC.CreateEvent(ctx, "corr-first-evt", ownerID, app.CreateEventInput{
			Title:      "Distributed Systems Lab",
			Slug:       strPtr("distributed-systems-lab"),
			CategoryID: &catStr,
			Tags:       []string{"Go", "Postgres"},
			StartsAt:   startsAt,
			EndsAt:     startsAt.Add(3 * time.Hour),
			City:       strPtr("Adama"),
			Format:     "in_person",
		})
		require.NoError(t, cErr)
		require.Equal(t, domain.EventDraft, details.Event.Status)
		require.NotEmpty(t, details.Organization.ID)

		// Publish sets ever_published=true and emits core.event.published in the same tx.
		pub, pErr := eventUC.PublishEvent(ctx, "corr-pub-evt", ownerID, details.Event.ID)
		require.NoError(t, pErr)
		require.Equal(t, domain.EventPublished, pub.Event.Status)
		require.True(t, pub.Event.EverPublished)

		var pubCount int
		require.NoError(t, pool.QueryRow(
			ctx,
			`SELECT count(*) FROM outbox_events WHERE event_type = 'core.event.published' AND subject = $1`,
			"event:"+pub.Event.ID,
		).Scan(&pubCount))
		require.Equal(t, 1, pubCount)

		// Admin unpublish returns event to draft while keeping ever_published=true.
		takenDown, uErr := eventUC.AdminUnpublishEvent(ctx, "corr-admin-unpub", adminID, pub.Event.ID)
		require.NoError(t, uErr)
		require.Equal(t, domain.EventDraft, takenDown.Event.Status)
		require.True(t, takenDown.Event.EverPublished)

		// Even though status is back to draft, DELETE is blocked permanently.
		delErr := eventUC.DeleteDraftEvent(ctx, ownerID, pub.Event.ID)
		var cfl *domain.ConflictError
		require.ErrorAs(t, delErr, &cfl)
		require.Equal(t, "event_not_deletable", cfl.Code)

		// Organization home page counts future published events cleanly.
		page, gErr := orgUC.GetOrganizationPage(ctx, "", details.Organization.ID)
		require.NoError(t, gErr)
		require.Equal(t, int64(0), page.UpcomingCount)
	})

	t.Run("cursor_pagination_stable_when_events_share_identical_starts_at", func(t *testing.T) {
		org, oErr := orgUC.CreateOrganization(ctx, "corr-cur-org", ownerID, "Cursor Club", "cursor-club")
		require.NoError(t, oErr)

		sharedStart := now.Add(72 * time.Hour).Truncate(time.Millisecond)
		for i := range 5 {
			oid := org.ID
			ev, eErr := eventUC.CreateEvent(ctx, fmt.Sprintf("corr-ev-%d", i), ownerID, app.CreateEventInput{
				OrganizationID: &oid,
				Title:          fmt.Sprintf("Same Start Event %d", i),
				StartsAt:       sharedStart,
				EndsAt:         sharedStart.Add(2 * time.Hour),
				Format:         "online",
			})
			require.NoError(t, eErr)
			_, pErr := eventUC.PublishEvent(ctx, fmt.Sprintf("corr-pub-%d", i), ownerID, ev.Event.ID)
			require.NoError(t, pErr)
		}

		seen := make(map[string]struct{})
		cursor := ""
		var pageSizes []int
		for {
			items, next, lErr := eventUC.ListOrganizationEvents(ctx, "", org.ID, "upcoming", nil, 2, cursor)
			require.NoError(t, lErr)
			pageSizes = append(pageSizes, len(items))
			for _, it := range items {
				seen[it.ID] = struct{}{}
			}
			if next == nil {
				break
			}
			cursor = *next
		}

		require.Equal(t, []int{2, 2, 1}, pageSizes)
		require.Len(t, seen, 5, "cursor pagination must return all 5 distinct events with no skips or duplicates")

		orgPage, pErr := orgUC.GetOrganizationPage(ctx, "", "cursor-club")
		require.NoError(t, pErr)
		require.Equal(t, int64(5), orgPage.UpcomingCount)
		require.NotNil(t, orgPage.FeaturedEvent)
	})

	t.Run("db_constraints_reject_invalid_status_time_order_and_published_flag", func(t *testing.T) {
		org, oErr := orgUC.CreateOrganization(ctx, "corr-ck-org", ownerID, "Constraint Club", "constraint-club")
		require.NoError(t, oErr)

		badID, _ := uuid.NewV7()
		_, dbErr := pool.Exec(
			ctx,
			`INSERT INTO events (id, organization_id, slug, title, status, ever_published, starts_at, ends_at, format, created_by, created_at, updated_at)
			 VALUES ($1, $2, 'bad-order', 'Bad Order', 'draft', FALSE, $3, $4, 'online', $5, $3, $3)`,
			badID, org.ID, now, now.Add(-time.Minute), ownerID,
		)
		require.Error(t, dbErr, "ck_events_time_order must reject ends_at < starts_at")

		_, dbErr = pool.Exec(
			ctx,
			`INSERT INTO events (id, organization_id, slug, title, status, ever_published, starts_at, ends_at, format, created_by, created_at, updated_at)
			 VALUES ($1, $2, 'bad-pub-flag', 'Bad Flag', 'published', FALSE, $3, $4, 'online', $5, $3, $3)`,
			badID, org.ID, now, now.Add(time.Hour), ownerID,
		)
		require.Error(t, dbErr, "ck_events_published_flag must forbid published without ever_published=true")
	})
}

func strPtr(s string) *string {
	return &s
}
