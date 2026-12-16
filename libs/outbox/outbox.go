// Package outbox implements transactional outbox insertion and leased background relay
// following the pattern in docs/schema-p0.md section 4.1.
package outbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"event-platform/libs/events"
	"event-platform/libs/logging"
)

// Execer matches pgx.Tx and *pgxpool.Pool so outbox.Insert runs inside any local transaction.
type Execer interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
}

// Record holds the data written into outbox_events inside a service's business transaction.
type Record struct {
	ID            string
	EventType     string
	SchemaVersion int
	Subject       string
	CorrelationID string
	Payload       json.RawMessage
}

// Insert writes an unpublished event row using the caller's transaction so state changes and
// outgoing events commit atomically (eliminating dual-write inconsistencies).
func Insert(ctx context.Context, exec Execer, rec Record) error {
	if rec.ID == "" {
		return errors.New("outbox event id is required")
	}
	if rec.EventType == "" {
		return errors.New("outbox event_type is required")
	}
	if rec.Subject == "" {
		return errors.New("outbox subject is required")
	}
	if rec.CorrelationID == "" {
		return errors.New("outbox correlation_id is required")
	}
	if rec.SchemaVersion <= 0 {
		rec.SchemaVersion = 1
	}
	if len(rec.Payload) == 0 || !json.Valid(rec.Payload) {
		return errors.New("outbox payload must be valid JSON")
	}

	_, err := exec.Exec(
		ctx,
		`INSERT INTO outbox_events (id, event_type, schema_version, subject, correlation_id, payload)
		 VALUES ($1::uuid, $2, $3, $4, $5, $6::jsonb)`,
		rec.ID,
		rec.EventType,
		rec.SchemaVersion,
		rec.Subject,
		rec.CorrelationID,
		string(rec.Payload),
	)
	if err != nil {
		return fmt.Errorf("insert outbox event: %w", err)
	}
	return nil
}

// RelayConfig controls polling, batching, and lease duration for Relay.
type RelayConfig struct {
	PollInterval time.Duration
	BatchSize    int
	Lease        time.Duration
}

// Relay claims pending outbox_events in batches via a time-limited lease (FOR UPDATE SKIP LOCKED),
// publishes them to events.Publisher outside any DB transaction, and updates status accordingly.
type Relay struct {
	pool   *pgxpool.Pool
	pub    events.Publisher
	source string
	logger *slog.Logger
	cfg    RelayConfig
}

// NewRelay constructs an outbox Relay.
func NewRelay(pool *pgxpool.Pool, pub events.Publisher, source string, logger *slog.Logger, cfg RelayConfig) *Relay {
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 500 * time.Millisecond
	}
	if cfg.BatchSize <= 0 {
		cfg.BatchSize = 100
	}
	if cfg.Lease <= 0 {
		cfg.Lease = 30 * time.Second
	}
	if logger == nil {
		logger = slog.Default()
	}

	return &Relay{
		pool:   pool,
		pub:    pub,
		source: source,
		logger: logger,
		cfg:    cfg,
	}
}

// Run continuously polls and relays outbox rows until ctx is cancelled.
func (r *Relay) Run(ctx context.Context) error {
	ticker := time.NewTicker(r.cfg.PollInterval)
	defer ticker.Stop()

	for {
		if _, err := r.ProcessOnce(ctx); err != nil && ctx.Err() == nil {
			r.logger.ErrorContext(ctx, "outbox relay cycle failed", slog.Any("error", err))
		}

		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

type claimedRow struct {
	id            string
	eventType     string
	schemaVersion int
	subject       string
	correlationID string
	payload       json.RawMessage
	occurredAt    time.Time
	attempts      int
}

// ProcessOnce claims up to BatchSize pending rows, publishes them, and marks them published or retried.
// Returns the number of events successfully published in this batch.
func (r *Relay) ProcessOnce(ctx context.Context) (int, error) {
	rows, err := r.claimBatch(ctx)
	if err != nil {
		return 0, err
	}
	if len(rows) == 0 {
		return 0, nil
	}

	publishedIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		msgCtx := logging.WithCorrelationID(ctx, row.correlationID)
		env := events.Envelope{
			ID:            row.id,
			Type:          row.eventType,
			Source:        r.source,
			Time:          row.occurredAt.UTC(),
			Subject:       row.subject,
			SchemaVersion: row.schemaVersion,
			CorrelationID: row.correlationID,
			Data:          row.payload,
		}

		pubCtx, cancel := context.WithTimeout(msgCtx, 5*time.Second)
		pubErr := r.pub.Publish(pubCtx, env)
		cancel()

		if pubErr != nil {
			r.logger.WarnContext(msgCtx, "outbox publish failed; scheduling retry",
				slog.String("outbox_id", row.id),
				slog.String("event_type", row.eventType),
				slog.Int("attempts", row.attempts+1),
				slog.Any("error", pubErr),
			)
			if failErr := r.markFailed(ctx, row.id, row.attempts+1, pubErr); failErr != nil {
				r.logger.ErrorContext(msgCtx, "mark outbox failed error", slog.String("outbox_id", row.id), slog.Any("error", failErr))
			}
			continue
		}

		publishedIDs = append(publishedIDs, row.id)
		r.logger.InfoContext(msgCtx, "outbox event published",
			slog.String("outbox_id", row.id),
			slog.String("event_type", row.eventType),
		)
	}

	if len(publishedIDs) > 0 {
		if err := r.markPublished(ctx, publishedIDs); err != nil {
			return 0, err
		}
	}

	return len(publishedIDs), nil
}

// claimBatch takes a short-lived lease on pending rows so no DB transaction stays open during RabbitMQ calls.
func (r *Relay) claimBatch(ctx context.Context) ([]claimedRow, error) {
	leaseSeconds := fmt.Sprintf("%d seconds", int(r.cfg.Lease.Seconds()))
	rows, err := r.pool.Query(
		ctx,
		`UPDATE outbox_events
		 SET locked_until = now() + $1::interval
		 WHERE id IN (
			SELECT id
			FROM outbox_events
			WHERE published_at IS NULL
			  AND next_attempt_at <= now()
			  AND (locked_until IS NULL OR locked_until < now())
			ORDER BY occurred_at
			LIMIT $2
			FOR UPDATE SKIP LOCKED
		 )
		 RETURNING id::text, event_type, schema_version, subject, correlation_id, payload, occurred_at, attempts`,
		leaseSeconds,
		r.cfg.BatchSize,
	)
	if err != nil {
		return nil, fmt.Errorf("claim outbox batch: %w", err)
	}
	defer rows.Close()

	var claimed []claimedRow
	for rows.Next() {
		var row claimedRow
		var payloadBytes []byte
		if err := rows.Scan(
			&row.id,
			&row.eventType,
			&row.schemaVersion,
			&row.subject,
			&row.correlationID,
			&payloadBytes,
			&row.occurredAt,
			&row.attempts,
		); err != nil {
			return nil, fmt.Errorf("scan claimed outbox row: %w", err)
		}
		row.payload = json.RawMessage(payloadBytes)
		claimed = append(claimed, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate claimed outbox rows: %w", err)
	}
	return claimed, nil
}

func (r *Relay) markPublished(ctx context.Context, ids []string) error {
	_, err := r.pool.Exec(
		ctx,
		`UPDATE outbox_events
		 SET published_at = now(), locked_until = NULL, last_error = NULL
		 WHERE id = ANY($1::uuid[])`,
		ids,
	)
	if err != nil {
		return fmt.Errorf("mark outbox published: %w", err)
	}
	return nil
}

func (r *Relay) markFailed(ctx context.Context, id string, nextAttempts int, pubErr error) error {
	delay := Backoff(nextAttempts)
	errMsg := pubErr.Error()
	if len(errMsg) > 500 {
		errMsg = errMsg[:500]
	}

	_, err := r.pool.Exec(
		ctx,
		`UPDATE outbox_events
		 SET attempts = attempts + 1,
		     last_error = $2,
		     next_attempt_at = now() + $3::interval,
		     locked_until = NULL
		 WHERE id = $1::uuid`,
		id,
		errMsg,
		fmt.Sprintf("%d milliseconds", delay.Milliseconds()),
	)
	if err != nil {
		return fmt.Errorf("mark outbox failed: %w", err)
	}
	return nil
}

// Backoff computes bounded exponential backoff with up to 25% jitter to prevent retry storms.
func Backoff(attempts int) time.Duration {
	if attempts < 1 {
		attempts = 1
	}
	shift := min(attempts-1, 6)
	base := time.Second << shift // 1s, 2s, 4s, ..., 64s cap
	if base > 60*time.Second {
		base = 60 * time.Second
	}
	jitterMax := base / 4
	if jitterMax <= 0 {
		return base
	}
	return base + time.Duration(rand.Int64N(int64(jitterMax))) //nolint:gosec // Non-cryptographic jitter for retry spacing.
}
