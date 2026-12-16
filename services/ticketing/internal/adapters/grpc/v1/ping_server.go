// Package v1 implements the ticketing gRPC v1 server adapter.
package v1

import (
	"context"
	"log/slog"
	"time"

	"google.golang.org/grpc/metadata"

	skeletonv1 "event-platform/gen/proto/skeleton/v1"
	"event-platform/libs/logging"
	"event-platform/services/ticketing/internal/app"
)

// CorrelationMetadataKey is the gRPC metadata key used to propagate X-Correlation-Id internally.
// gRPC lowercases all metadata keys on the wire, so we read and write it in lowercase.
const CorrelationMetadataKey = "x-correlation-id"

// PingServer adapts gRPC PingService requests into PingUseCase calls.
type PingServer struct {
	skeletonv1.UnimplementedPingServiceServer
	uc     *app.PingUseCase
	logger *slog.Logger
}

// NewPingServer creates a gRPC PingServiceServer backed by uc.
func NewPingServer(uc *app.PingUseCase, logger *slog.Logger) *PingServer {
	return &PingServer{uc: uc, logger: logger}
}

// Ping handles skeleton.v1.PingService/Ping, extracts x-correlation-id from gRPC metadata,
// logs the request with correlation_id, and returns ticketing's identity and timestamp.
func (s *PingServer) Ping(ctx context.Context, _ *skeletonv1.PingRequest) (*skeletonv1.PingResponse, error) {
	corrID := correlationIDFromMetadata(ctx)
	if corrID != "" {
		ctx = logging.WithCorrelationID(ctx, corrID)
	}

	s.logger.InfoContext(ctx, "received gRPC ping")

	res := s.uc.Ping(ctx, corrID)
	return &skeletonv1.PingResponse{
		Service:       res.Service,
		CorrelationId: res.CorrelationID,
		Timestamp:     res.Timestamp.Format(time.RFC3339Nano),
	}, nil
}

func correlationIDFromMetadata(ctx context.Context) string {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return ""
	}
	vals := md.Get(CorrelationMetadataKey)
	if len(vals) == 0 {
		return ""
	}
	return vals[0]
}
