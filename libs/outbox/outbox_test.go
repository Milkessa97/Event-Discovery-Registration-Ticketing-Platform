package outbox_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	"event-platform/libs/outbox"
)

type stubExecer struct {
	called bool
	sql    string
	args   []any
}

func (s *stubExecer) Exec(_ context.Context, sql string, arguments ...any) (pgconn.CommandTag, error) {
	s.called = true
	s.sql = sql
	s.args = arguments
	return pgconn.NewCommandTag("INSERT 0 1"), nil
}

func TestInsert_ValidatesAndWritesSQL(t *testing.T) {
	exec := &stubExecer{}
	err := outbox.Insert(context.Background(), exec, outbox.Record{
		ID:            "11111111-1111-4111-8111-111111111111",
		EventType:     "core.event.published",
		Subject:       "event:1",
		CorrelationID: "corr-1",
		Payload:       json.RawMessage(`{"message":"hi"}`),
	})
	require.NoError(t, err)
	require.True(t, exec.called)
	require.Contains(t, exec.sql, "INSERT INTO outbox_events")
	require.Equal(t, 1, exec.args[2]) // default schema_version=1
}

func TestInsert_RejectsInvalidRecord(t *testing.T) {
	exec := &stubExecer{}
	err := outbox.Insert(context.Background(), exec, outbox.Record{
		EventType: "core.event.published",
	})
	require.Error(t, err)
	require.False(t, exec.called)
}

func TestBackoff_BoundedExponential(t *testing.T) {
	d1 := outbox.Backoff(1)
	require.GreaterOrEqual(t, d1, 1*time.Second)
	require.Less(t, d1, 2*time.Second)

	d10 := outbox.Backoff(10)
	require.GreaterOrEqual(t, d10, 60*time.Second)
	require.LessOrEqual(t, d10, 75*time.Second)
}
