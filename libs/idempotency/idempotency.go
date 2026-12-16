// Package idempotency implements database-backed request deduplication on top of the
// idempotency_keys table (docs/schema-p0.md section 4.3) to satisfy R2.
package idempotency

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// DefaultTTL is the retention window applied when a caller leaves Request.TTL unset.
const DefaultTTL = 24 * time.Hour

// ErrInProgress indicates another caller currently holds the same in-progress key.
var ErrInProgress = errors.New("idempotency key is currently in progress")

// ErrRequestMismatch indicates the same key was reused with a different operation or request payload.
var ErrRequestMismatch = errors.New("idempotency key reused with a different request")

// Outcome describes the result of claiming an idempotency key.
type Outcome string

const (
	// OutcomeAcquired means this caller claimed the key and should execute the mutation.
	OutcomeAcquired Outcome = "acquired"
	// OutcomeReplay means a matching completed response already exists and should be returned directly.
	OutcomeReplay Outcome = "replay"
	// OutcomeInProgress means another transaction committed an in_progress row and has not finished yet.
	OutcomeInProgress Outcome = "in_progress"
	// OutcomeMismatch means the key exists for a different operation or request payload hash.
	OutcomeMismatch Outcome = "mismatch"
)

// QueryExecer matches pgx.Tx and *pgxpool.Pool so idempotency checks participate in local transactions.
type QueryExecer interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, arguments ...any) pgx.Row
}

// Request describes the idempotent operation being attempted.
type Request struct {
	Scope       string
	Key         string
	Operation   string
	RequestHash string
	TTL         time.Duration
}

// BeginResult reports whether the caller acquired the key or must replay/reject the request.
type BeginResult struct {
	Outcome        Outcome
	ResponseStatus int
	ResponseBody   json.RawMessage
}

// HashRequest computes a deterministic SHA-256 digest over length-prefixed request segments.
// Length-prefixing avoids ambiguous concatenation collisions across multiple fields.
func HashRequest(parts ...[]byte) string {
	h := sha256.New()
	var lenBuf [8]byte
	for _, part := range parts {
		binary.BigEndian.PutUint64(lenBuf[:], uint64(len(part)))
		h.Write(lenBuf[:])
		h.Write(part)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Begin claims (scope, idempotency_key) inside the caller's transaction.
//
// Under PostgreSQL READ COMMITTED, when two requests submit the same key inside transactions:
//   - Request A inserts the row and holds the row lock until it calls Complete and commits.
//   - Request B blocks in INSERT ... ON CONFLICT DO NOTHING until A commits or rolls back.
//   - Once A commits as 'completed', B sees RowsAffected() == 0, reads A's stored response, and
//     returns OutcomeReplay without executing the mutation twice.
func Begin(ctx context.Context, qe QueryExecer, req Request) (BeginResult, error) {
	if err := validateRequest(req); err != nil {
		return BeginResult{}, err
	}

	ttl := req.TTL
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	expiresAt := time.Now().UTC().Add(ttl)

	// Allow an expired key to be reused safely before attempting the insert.
	if _, err := qe.Exec(
		ctx,
		`DELETE FROM idempotency_keys
		 WHERE scope = $1 AND idempotency_key = $2 AND expires_at <= now()`,
		req.Scope,
		req.Key,
	); err != nil {
		return BeginResult{}, fmt.Errorf("prune expired idempotency key: %w", err)
	}

	tag, err := qe.Exec(
		ctx,
		`INSERT INTO idempotency_keys (scope, idempotency_key, operation, request_hash, expires_at)
		 VALUES ($1, $2, $3, $4, $5)
		 ON CONFLICT (scope, idempotency_key) DO NOTHING`,
		req.Scope,
		req.Key,
		req.Operation,
		req.RequestHash,
		expiresAt,
	)
	if err != nil {
		return BeginResult{}, fmt.Errorf("claim idempotency key: %w", err)
	}
	if tag.RowsAffected() == 1 {
		return BeginResult{Outcome: OutcomeAcquired}, nil
	}

	var (
		operation      string
		requestHash    string
		status         string
		responseStatus *int
		responseBody   []byte
	)
	err = qe.QueryRow(
		ctx,
		`SELECT operation, request_hash, status, response_status, response_body
		 FROM idempotency_keys
		 WHERE scope = $1 AND idempotency_key = $2`,
		req.Scope,
		req.Key,
	).Scan(&operation, &requestHash, &status, &responseStatus, &responseBody)
	if err != nil {
		return BeginResult{}, fmt.Errorf("load existing idempotency key: %w", err)
	}

	if operation != req.Operation || requestHash != req.RequestHash {
		return BeginResult{Outcome: OutcomeMismatch}, ErrRequestMismatch
	}
	if status != "completed" || responseStatus == nil {
		return BeginResult{Outcome: OutcomeInProgress}, ErrInProgress
	}

	return BeginResult{
		Outcome:        OutcomeReplay,
		ResponseStatus: *responseStatus,
		ResponseBody:   json.RawMessage(responseBody),
	}, nil
}

// Complete stores the final HTTP status code and JSON body so subsequent retries replay identically.
func Complete(
	ctx context.Context,
	qe QueryExecer,
	scope, key string,
	responseStatus int,
	responseBody json.RawMessage,
) error {
	if scope == "" || key == "" {
		return errors.New("scope and key are required")
	}
	if responseStatus < 100 || responseStatus > 599 {
		return fmt.Errorf("invalid HTTP status code %d", responseStatus)
	}

	var bodyArg any
	if len(responseBody) > 0 {
		if !json.Valid(responseBody) {
			return errors.New("response body must be valid JSON")
		}
		bodyArg = string(responseBody)
	}

	tag, err := qe.Exec(
		ctx,
		`UPDATE idempotency_keys
		 SET status = 'completed',
		     response_status = $3,
		     response_body = $4::jsonb,
		     completed_at = now()
		 WHERE scope = $1 AND idempotency_key = $2 AND status = 'in_progress'`,
		scope,
		key,
		responseStatus,
		bodyArg,
	)
	if err != nil {
		return fmt.Errorf("complete idempotency key: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return errors.New("idempotency key was not in_progress")
	}
	return nil
}

func validateRequest(req Request) error {
	if req.Scope == "" {
		return errors.New("idempotency scope is required")
	}
	if len(req.Key) == 0 || len(req.Key) > 255 {
		return errors.New("idempotency key must be 1..255 characters")
	}
	if req.Operation == "" {
		return errors.New("idempotency operation is required")
	}
	if req.RequestHash == "" {
		return errors.New("idempotency request_hash is required")
	}
	return nil
}
