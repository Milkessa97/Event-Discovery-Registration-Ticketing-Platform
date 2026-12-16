// Package app holds core use cases and small outbound ports without framework or transport imports.
package app

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"time"
)

// SkeletonPingEvent represents the temporary P0.9 event saved to core's transactional outbox.
type SkeletonPingEvent struct {
	ID            string
	Subject       string
	CorrelationID string
	Payload       json.RawMessage
}

// OutboxPort abstracts transactional persistence of outgoing events behind a clean app port.
type OutboxPort interface {
	SavePingEvent(ctx context.Context, evt SkeletonPingEvent) error
}

// EmitPingEventUseCase creates a skeleton.ping event and persists it via OutboxPort.
type EmitPingEventUseCase struct {
	outbox OutboxPort
}

// NewEmitPingEventUseCase constructs an EmitPingEventUseCase.
func NewEmitPingEventUseCase(outbox OutboxPort) *EmitPingEventUseCase {
	return &EmitPingEventUseCase{outbox: outbox}
}

// Emit generates a unique event ID and records skeleton.ping in the transactional outbox.
func (uc *EmitPingEventUseCase) Emit(ctx context.Context, correlationID string) (string, error) {
	id, err := newUUIDv4()
	if err != nil {
		return "", fmt.Errorf("generate event id: %w", err)
	}
	if correlationID == "" {
		correlationID = id
	}

	payload, err := json.Marshal(struct {
		Message string `json:"message"`
	}{
		Message: "skeleton ping via transactional outbox",
	})
	if err != nil {
		return "", fmt.Errorf("marshal skeleton.ping payload: %w", err)
	}

	evt := SkeletonPingEvent{
		ID:            id,
		Subject:       "skeleton:" + id,
		CorrelationID: correlationID,
		Payload:       payload,
	}
	if err := uc.outbox.SavePingEvent(ctx, evt); err != nil {
		return "", err
	}
	return id, nil
}

func newUUIDv4() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("00000000-0000-4000-8000-%012x", time.Now().UnixNano()&0xffffffffffff), nil
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}
