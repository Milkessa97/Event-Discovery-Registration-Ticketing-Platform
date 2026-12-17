package postgres_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	pgadapter "event-platform/services/core/internal/adapters/postgres"
	"event-platform/services/core/internal/app"
	"event-platform/services/core/internal/domain"
)

type pgInviteMailer struct {
	mu      sync.Mutex
	lastURL string
}

func (m *pgInviteMailer) SendOrganizationInvitation(_ context.Context, _, _ string, _ domain.OrgRole, inviteURL string, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lastURL = inviteURL
	return nil
}

func (m *pgInviteMailer) token(base string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return strings.TrimPrefix(m.lastURL, base+"/invitations/")
}

func seedTestUser(t *testing.T, ctx context.Context, pool *pgxpool.Pool, email, name string) string {
	t.Helper()
	uid, err := uuid.NewV7()
	require.NoError(t, err)
	now := time.Now().UTC()
	_, err = pool.Exec(
		ctx,
		`INSERT INTO users (id, email, name, language, created_at, updated_at) VALUES ($1, $2, $3, 'en', $4, $4)`,
		uid, email, name, now,
	)
	require.NoError(t, err)
	return uid.String()
}

func TestOrgStore_PostgresConcurrencyRBACAndOutbox(t *testing.T) {
	ctx := context.Background()
	pool := startCorePostgres(t)
	store := pgadapter.NewOrgStore(pool)
	mailer := &pgInviteMailer{}
	baseURL := "http://localhost:3000"

	uc := app.NewOrgUseCase(store, store, mailer, nil, app.OrgConfig{
		SecretPepper: "pg-org-pepper",
		AppBaseURL:   baseURL,
	})

	owner1 := seedTestUser(t, ctx, pool, "owner1@example.com", "Owner One")
	owner2 := seedTestUser(t, ctx, pool, "owner2@example.com", "Owner Two")
	staffUser := seedTestUser(t, ctx, pool, "staff-accept@example.com", "Staff User")
	wrongUser := seedTestUser(t, ctx, pool, "wrong-user@example.com", "Wrong User")

	t.Run("concurrent_last_owner_removal_never_leaves_zero_owners", func(t *testing.T) {
		org, err := uc.CreateOrganization(ctx, "corr-org-1", owner1, "ASTU Tech Club", "astu-tech-club")
		require.NoError(t, err)

		// Add second owner directly in DB to simulate two co-owners attempting to leave simultaneously.
		now := time.Now().UTC()
		require.NoError(t, store.InsertOrganizationMember(ctx, domain.OrganizationMember{
			OrganizationID: org.ID,
			UserID:         owner2,
			Role:           domain.RoleOwner,
			CreatedAt:      now,
			UpdatedAt:      now,
		}))

		var successes atomic.Int32
		var conflicts atomic.Int32
		errCh := make(chan error, 2)
		var wg sync.WaitGroup
		start := make(chan struct{})

		for _, actor := range []string{owner1, owner2} {
			wg.Add(1)
			go func(uid string) {
				defer wg.Done()
				<-start
				rErr := uc.RemoveOrLeaveMember(ctx, "corr-leave", uid, org.ID, "me")
				if rErr == nil {
					successes.Add(1)
					return
				}
				if errors.Is(rErr, domain.ErrConflict) {
					conflicts.Add(1)
					return
				}
				errCh <- rErr
			}(actor)
		}

		close(start)
		wg.Wait()
		close(errCh)
		for gErr := range errCh {
			require.NoError(t, gErr)
		}

		require.Equal(t, int32(1), successes.Load(), "only one of two co-owners may leave")
		require.Equal(t, int32(1), conflicts.Load(), "second co-owner must be blocked with ErrConflict")

		var ownersLeft int
		require.NoError(t, pool.QueryRow(
			ctx,
			`SELECT count(*) FROM organization_members WHERE organization_id = $1 AND role = 'owner'`,
			org.ID,
		).Scan(&ownersLeft))
		require.Equal(t, 1, ownersLeft)

		// Verify core.organization.member_changed removed event written atomically.
		var action string
		require.NoError(t, pool.QueryRow(
			ctx,
			`SELECT payload->>'action' FROM outbox_events
			 WHERE event_type = 'core.organization.member_changed' AND subject = $1
			 ORDER BY occurred_at DESC LIMIT 1`,
			"organization:"+org.ID,
		).Scan(&action))
		require.Equal(t, "removed", action)
	})

	t.Run("concurrent_invitation_accept_succeeds_once_and_blocks_wrong_email", func(t *testing.T) {
		org, err := uc.CreateOrganization(ctx, "corr-org-2", owner1, "Robotics Lab", "robotics-lab")
		require.NoError(t, err)

		inv, err := uc.CreateInvitation(ctx, owner1, org.ID, "staff-accept@example.com", domain.RoleStaff, "127.0.0.1")
		require.NoError(t, err)
		rawToken := mailer.token(baseURL)
		require.NotEmpty(t, rawToken)
		require.NotEqual(t, rawToken, inv.TokenHash)

		// Wrong email gets 403 Forbidden without consuming the invite.
		_, err = uc.AcceptInvitation(ctx, "corr-wrong", wrongUser, rawToken, "127.0.0.1")
		require.ErrorIs(t, err, domain.ErrForbidden)

		// 10 concurrent accepts by the invited user succeed exactly once.
		const workers = 10
		var successes atomic.Int32
		var conflicts atomic.Int32
		errCh := make(chan error, workers)
		var wg sync.WaitGroup
		start := make(chan struct{})

		for range workers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_, aErr := uc.AcceptInvitation(ctx, "corr-acc", staffUser, rawToken, "127.0.0.1")
				if aErr == nil {
					successes.Add(1)
					return
				}
				if errors.Is(aErr, domain.ErrConflict) {
					conflicts.Add(1)
					return
				}
				errCh <- aErr
			}()
		}

		close(start)
		wg.Wait()
		close(errCh)
		for gErr := range errCh {
			require.NoError(t, gErr)
		}

		require.Equal(t, int32(1), successes.Load())
		require.Equal(t, int32(workers-1), conflicts.Load())

		var addedEvents int
		require.NoError(t, pool.QueryRow(
			ctx,
			`SELECT count(*) FROM outbox_events
			 WHERE event_type = 'core.organization.member_changed'
			   AND subject = $1
			   AND payload->>'user_id' = $2
			   AND payload->>'action' = 'added'`,
			"organization:"+org.ID, staffUser,
		).Scan(&addedEvents))
		require.Equal(t, 1, addedEvents)
	})

	t.Run("slug_conflict_follows_and_update_outbox", func(t *testing.T) {
		org, err := uc.CreateOrganization(ctx, "corr-org-3", owner1, "AI Society", "ai-society")
		require.NoError(t, err)

		// Duplicate slug must map cleanly to ErrConflict / slug_taken.
		_, err = uc.CreateOrganization(ctx, "corr-org-dup", owner2, "AI Society Duplicate", "ai-society")
		require.ErrorIs(t, err, domain.ErrConflict)

		// Follow / unfollow updates follower count and writes non-PII outbox events.
		st1, err := uc.FollowOrganization(ctx, "corr-f1", wrongUser, org.ID)
		require.NoError(t, err)
		require.True(t, st1.Following)
		require.Equal(t, int64(1), st1.FollowerCount)

		st2, err := uc.UnfollowOrganization(ctx, "corr-f2", wrongUser, org.ID)
		require.NoError(t, err)
		require.False(t, st2.Following)
		require.Equal(t, int64(0), st2.FollowerCount)

		newName := "AI Society ASTU"
		_, err = uc.UpdateOrganization(ctx, "corr-upd-org", owner1, org.ID, app.UpdateOrganizationInput{Name: &newName})
		require.NoError(t, err)

		var payloadBytes []byte
		require.NoError(t, pool.QueryRow(
			ctx,
			`SELECT payload FROM outbox_events WHERE event_type = 'core.organization.updated' AND subject = $1`,
			"organization:"+org.ID,
		).Scan(&payloadBytes))
		var payload map[string]any
		require.NoError(t, json.Unmarshal(payloadBytes, &payload))
		require.Equal(t, "AI Society ASTU", payload["name"])
	})

	t.Run("expired_invitation_does_not_block_reinvite", func(t *testing.T) {
		org, err := uc.CreateOrganization(ctx, "corr-org-4", owner1, "Expired Invite Org", "expired-invite-org")
		require.NoError(t, err)

		expiredID, err := uuid.NewV7()
		require.NoError(t, err)
		past := time.Now().UTC().Add(-2 * time.Hour)
		_, err = pool.Exec(
			ctx,
			`INSERT INTO organization_invitations (id, organization_id, email, role, token_hash, invited_by, expires_at, created_at)
			 VALUES ($1, $2, $3, 'staff', 'expired-token-hash-pg', $4, $5, $6)`,
			expiredID, org.ID, "reinvite@example.com", owner1, past, past.Add(-time.Hour),
		)
		require.NoError(t, err)

		inv, err := uc.CreateInvitation(ctx, owner1, org.ID, "reinvite@example.com", domain.RoleCheckin, "127.0.0.1")
		require.NoError(t, err)
		require.Equal(t, domain.RoleCheckin, inv.Role)

		var revokedAt *time.Time
		require.NoError(t, pool.QueryRow(
			ctx,
			`SELECT revoked_at FROM organization_invitations WHERE id = $1`,
			expiredID,
		).Scan(&revokedAt))
		require.NotNil(t, revokedAt, "expired invitation should be marked revoked on re-invite")
	})
}
