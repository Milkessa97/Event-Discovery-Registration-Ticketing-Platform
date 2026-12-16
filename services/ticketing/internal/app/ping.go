// Package app holds ticketing use cases without framework, database, or transport imports.
package app

import (
	"context"
	"time"
)

// PingResult is the domain/app output returned by PingUseCase.
type PingResult struct {
	Service       string
	CorrelationID string
	Timestamp     time.Time
}

// PingUseCase implements the temporary P0 walking-skeleton ping operation.
type PingUseCase struct{}

// NewPingUseCase constructs a PingUseCase.
func NewPingUseCase() *PingUseCase {
	return &PingUseCase{}
}

// Ping builds a PingResult echoing the traced correlation ID and UTC timestamp.
func (uc *PingUseCase) Ping(_ context.Context, correlationID string) PingResult {
	return PingResult{
		Service:       "ticketing",
		CorrelationID: correlationID,
		Timestamp:     time.Now().UTC(),
	}
}
