// Package events defines the standard CloudEvents-style event envelope and broker-agnostic
// Publisher/Consumer interfaces so services never couple business logic to RabbitMQ directly.
package events

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Envelope is the standard event contract carried on the broker across all services.
type Envelope struct {
	ID            string          `json:"id"`
	Type          string          `json:"type"`
	Source        string          `json:"source"`
	Time          time.Time       `json:"time"`
	Subject       string          `json:"subject"`
	SchemaVersion int             `json:"schema_version"`
	CorrelationID string          `json:"correlation_id"`
	Data          json.RawMessage `json:"data"`
}

// Validate checks that required envelope fields are present before publishing or handling.
func (e Envelope) Validate() error {
	if e.ID == "" {
		return errors.New("event id is required")
	}
	if e.Type == "" {
		return errors.New("event type is required")
	}
	if e.Source == "" {
		return errors.New("event source is required")
	}
	if e.Time.IsZero() {
		return errors.New("event time is required")
	}
	if e.Subject == "" {
		return errors.New("event subject is required")
	}
	if e.SchemaVersion <= 0 {
		return fmt.Errorf("event schema_version must be positive, got %d", e.SchemaVersion)
	}
	if e.CorrelationID == "" {
		return errors.New("event correlation_id is required")
	}
	if len(e.Data) == 0 || !json.Valid(e.Data) {
		return errors.New("event data must be valid JSON")
	}
	return nil
}

// Publisher publishes validated event envelopes and blocks until broker confirmation.
type Publisher interface {
	Publish(ctx context.Context, env Envelope) error
}

// Handler processes a single delivered event envelope.
// Returning nil acknowledges the message; returning an error triggers retry or DLQ routing.
type Handler func(ctx context.Context, env Envelope) error

// Consumer subscribes a durable service queue to routing-key patterns on the events exchange.
type Consumer interface {
	Consume(ctx context.Context, queue string, bindings []string, handler Handler) error
}
