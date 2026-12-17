package inbox_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	"event-platform/libs/inbox"
)

type stubExecer struct {
	rowsAffected int64
}

func (s stubExecer) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	if s.rowsAffected == 0 {
		return pgconn.NewCommandTag("INSERT 0 0"), nil
	}
	return pgconn.NewCommandTag("INSERT 0 1"), nil
}

func TestRecord_FirstVsDuplicate(t *testing.T) {
	first, err := inbox.Record(context.Background(), stubExecer{rowsAffected: 1}, "ticketing.core_events", "11111111-1111-4111-8111-111111111111", "core.event.published")
	require.NoError(t, err)
	require.True(t, first)

	dup, err := inbox.Record(context.Background(), stubExecer{rowsAffected: 0}, "ticketing.core_events", "11111111-1111-4111-8111-111111111111", "core.event.published")
	require.NoError(t, err)
	require.False(t, dup)
}

func TestRecord_RejectsEmptyInputs(t *testing.T) {
	_, err := inbox.Record(context.Background(), stubExecer{rowsAffected: 1}, "", "11111111-1111-4111-8111-111111111111", "core.event.published")
	require.Error(t, err)

	_, err = inbox.Record(context.Background(), stubExecer{rowsAffected: 1}, "ticketing.core_events", "", "core.event.published")
	require.Error(t, err)

	_, err = inbox.Record(context.Background(), stubExecer{rowsAffected: 1}, "ticketing.core_events", "11111111-1111-4111-8111-111111111111", "")
	require.Error(t, err)
}
