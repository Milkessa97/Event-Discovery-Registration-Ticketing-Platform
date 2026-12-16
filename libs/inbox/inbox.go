// Package inbox implements idempotent event consumption using the inbox_messages table
// so redelivered RabbitMQ messages become safe no-ops (docs/schema-p0.md section 4.2).
package inbox

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"event-platform/libs/events"
)

// Execer matches pgx.Tx and *pgxpool.Pool so Record runs inside the consumer's business transaction.
type Execer interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
}

// Record inserts (consumer, message_id, event_type) with ON CONFLICT DO NOTHING.
// Returns true if this consumer has never processed messageID before, or false if it is a duplicate.
func Record(ctx context.Context, exec Execer, consumer, messageID, eventType string) (bool, error) {
	if consumer == "" {
		return false, errors.New("inbox consumer is required")
	}
	if messageID == "" {
		return false, errors.New("inbox message_id is required")
	}
	if eventType == "" {
		return false, errors.New("inbox event_type is required")
	}

	tag, err := exec.Exec(
		ctx,
		`INSERT INTO inbox_messages (consumer, message_id, event_type)
		 VALUES ($1, $2::uuid, $3)
		 ON CONFLICT (consumer, message_id) DO NOTHING`,
		consumer,
		messageID,
		eventType,
	)
	if err != nil {
		return false, fmt.Errorf("insert inbox message: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// RunInTx opens one DB transaction, checks inbox_messages for duplicates, invokes fn only on first
// delivery, and commits atomically. Returning processed=false tells the caller the message was a duplicate.
func RunInTx(
	ctx context.Context,
	pool *pgxpool.Pool,
	consumer string,
	env events.Envelope,
	fn func(ctx context.Context, tx pgx.Tx) error,
) (processed bool, err error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("begin inbox tx: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback(ctx)
		}
	}()

	inserted, err := Record(ctx, tx, consumer, env.ID, env.Type)
	if err != nil {
		return false, err
	}
	if !inserted {
		// Duplicate delivery: commit (no-op) so the caller can safely Ack and drop the redelivery.
		if err = tx.Commit(ctx); err != nil {
			return false, fmt.Errorf("commit duplicate inbox tx: %w", err)
		}
		return false, nil
	}

	if fn != nil {
		if err = fn(ctx, tx); err != nil {
			return false, err
		}
	}

	if err = tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("commit inbox tx: %w", err)
	}
	return true, nil
}
