// Package postgres implements core's PostgreSQL persistence adapters.
package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"event-platform/libs/outbox"
	"event-platform/services/core/internal/app"
)

// OutboxStore persists outgoing events inside a PostgreSQL transaction.
type OutboxStore struct {
	pool *pgxpool.Pool
}

// NewOutboxStore creates an OutboxStore backed by pool.
func NewOutboxStore(pool *pgxpool.Pool) *OutboxStore {
	return &OutboxStore{pool: pool}
}

// SavePingEvent executes a DB transaction containing both local DB work and outbox.Insert,
// ensuring the outbox event commits atomically with the transaction.
func (s *OutboxStore) SavePingEvent(ctx context.Context, evt app.SkeletonPingEvent) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin outbox tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Placeholder in-transaction query (core has only outbox_events in P0; P1 puts domain writes here).
	var trivial int
	if err := tx.QueryRow(ctx, `SELECT 1`).Scan(&trivial); err != nil {
		return fmt.Errorf("trivial tx step: %w", err)
	}

	if err := outbox.Insert(ctx, tx, outbox.Record{
		ID:            evt.ID,
		EventType:     "skeleton.ping",
		SchemaVersion: 1,
		Subject:       evt.Subject,
		CorrelationID: evt.CorrelationID,
		Payload:       evt.Payload,
	}); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit outbox tx: %w", err)
	}
	return nil
}
