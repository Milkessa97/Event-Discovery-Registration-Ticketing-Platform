// Package app holds core use cases and small outbound ports without framework or transport imports.
package app

import (
	"context"
	"time"
)

// DownstreamPing is the response received from ticketing's ping endpoint.
type DownstreamPing struct {
	Service       string
	CorrelationID string
	Timestamp     time.Time
}

// PingPort defines the outbound dependency core needs to reach ticketing.
// Keeping this interface in app enforces inward dependency direction (adapters -> app).
type PingPort interface {
	Ping(ctx context.Context) (DownstreamPing, error)
}

// PingResult combines core's identity with ticketing's reply.
type PingResult struct {
	Service          string
	TicketingService string
	CorrelationID    string
	Timestamp        time.Time
}

// PingUseCase coordinates the temporary P0 cross-service ping.
type PingUseCase struct {
	ticketing PingPort
}

// NewPingUseCase constructs a PingUseCase backed by ticketing.
func NewPingUseCase(ticketing PingPort) *PingUseCase {
	return &PingUseCase{ticketing: ticketing}
}

// Ping calls ticketing and returns a combined trace summary.
func (uc *PingUseCase) Ping(ctx context.Context) (PingResult, error) {
	downstream, err := uc.ticketing.Ping(ctx)
	if err != nil {
		return PingResult{}, err
	}
	return PingResult{
		Service:          "core",
		TicketingService: downstream.Service,
		CorrelationID:    downstream.CorrelationID,
		Timestamp:        downstream.Timestamp,
	}, nil
}
