package events_test

import (
	"encoding/json"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/stretchr/testify/require"

	"event-platform/libs/events"
)

func TestEnvelope_ValidateAndJSON(t *testing.T) {
	env := events.Envelope{
		ID:            "11111111-1111-4111-8111-111111111111",
		Type:          "core.event.published",
		Source:        "core-service",
		Time:          time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC),
		Subject:       "event:1",
		SchemaVersion: 1,
		CorrelationID: "corr-1",
		Data:          json.RawMessage(`{"message":"hello"}`),
	}

	require.NoError(t, env.Validate())

	raw, err := json.Marshal(env)
	require.NoError(t, err)

	var decoded events.Envelope
	require.NoError(t, json.Unmarshal(raw, &decoded))
	require.Equal(t, env.ID, decoded.ID)
	require.Equal(t, env.Type, decoded.Type)
	require.Equal(t, env.CorrelationID, decoded.CorrelationID)
	require.JSONEq(t, `{"message":"hello"}`, string(decoded.Data))
}

func TestEnvelope_ValidateRejectsMissingFields(t *testing.T) {
	base := events.Envelope{
		ID:            "11111111-1111-4111-8111-111111111111",
		Type:          "core.event.published",
		Source:        "core-service",
		Time:          time.Now().UTC(),
		Subject:       "event:1",
		SchemaVersion: 1,
		CorrelationID: "corr-1",
		Data:          json.RawMessage(`{}`),
	}

	bad := base
	bad.Type = ""
	require.Error(t, bad.Validate())

	bad = base
	bad.SchemaVersion = 0
	require.Error(t, bad.Validate())

	bad = base
	bad.Data = json.RawMessage(`{invalid`)
	require.Error(t, bad.Validate())
}

func TestRejectCount_ExtractsMainQueueRejects(t *testing.T) {
	headers := amqp.Table{
		"x-death": []any{
			amqp.Table{"queue": "ticketing.events.retry", "reason": "expired", "count": int64(2)},
			amqp.Table{"queue": "ticketing.events", "reason": "rejected", "count": int64(2)},
			map[string]any{"queue": "other.queue", "reason": "rejected", "count": int64(5)},
		},
	}

	require.Equal(t, int64(2), events.RejectCount("ticketing.events", headers))
	require.Equal(t, int64(0), events.RejectCount("ticketing.events", nil))
}
