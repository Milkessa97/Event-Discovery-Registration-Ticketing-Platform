package logging_test

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"event-platform/libs/logging"
)

func TestLogger_IncludesServiceAndCorrelationID(t *testing.T) {
	var buf bytes.Buffer
	logger := logging.NewWithWriter(&buf, "core", "debug")

	ctx := logging.WithCorrelationID(context.Background(), "corr-123")
	logger.InfoContext(ctx, "ping called", "target", "ticketing")

	var entry map[string]any
	require.NoError(t, json.Unmarshal(buf.Bytes(), &entry))
	require.Equal(t, "core", entry["service"])
	require.Equal(t, "corr-123", entry["correlation_id"])
	require.Equal(t, "ping called", entry["msg"])
	require.Equal(t, "ticketing", entry["target"])
}

func TestFromContext_FallbackAndStored(t *testing.T) {
	var buf bytes.Buffer
	logger := logging.NewWithWriter(&buf, "ticketing", "info")

	ctx := logging.WithLogger(context.Background(), logger)
	require.Same(t, logger, logging.FromContext(ctx))
	require.NotNil(t, logging.FromContext(context.Background()))
}
