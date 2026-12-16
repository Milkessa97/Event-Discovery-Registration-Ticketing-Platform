package v1_test

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/metadata"

	skeletonv1 "event-platform/gen/proto/skeleton/v1"
	"event-platform/libs/logging"
	grpcv1 "event-platform/services/ticketing/internal/adapters/grpc/v1"
	"event-platform/services/ticketing/internal/app"
)

func TestPingServer_ExtractsCorrelationIDAndLogs(t *testing.T) {
	var logBuf bytes.Buffer
	logger := logging.NewWithWriter(&logBuf, "ticketing", "info")
	srv := grpcv1.NewPingServer(app.NewPingUseCase(), logger)

	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs(grpcv1.CorrelationMetadataKey, "corr-grpc-42"))
	resp, err := srv.Ping(ctx, &skeletonv1.PingRequest{})
	require.NoError(t, err)
	require.Equal(t, "ticketing", resp.GetService())
	require.Equal(t, "corr-grpc-42", resp.GetCorrelationId())
	require.NotEmpty(t, resp.GetTimestamp())

	var entry map[string]any
	require.NoError(t, json.Unmarshal(logBuf.Bytes(), &entry))
	require.Equal(t, "ticketing", entry["service"])
	require.Equal(t, "corr-grpc-42", entry["correlation_id"])
}
