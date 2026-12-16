// Package ticketing adapts the generated gRPC PingServiceClient to core's app.PingPort.
package ticketing

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"

	skeletonv1 "event-platform/gen/proto/skeleton/v1"
	"event-platform/libs/logging"
	"event-platform/services/core/internal/app"
)

const (
	correlationMetadataKey = "x-correlation-id"
	defaultRPCTimeout      = 3 * time.Second
)

// Client calls ticketing over gRPC and implements app.PingPort.
type Client struct {
	rpc skeletonv1.PingServiceClient
}

// NewClient wraps a gRPC ClientConn into a ticketing PingPort adapter.
func NewClient(conn grpc.ClientConnInterface) *Client {
	return &Client{rpc: skeletonv1.NewPingServiceClient(conn)}
}

// Ping calls ticketing.Ping with an explicit deadline and forwards correlation_id in gRPC metadata.
func (c *Client) Ping(ctx context.Context) (app.DownstreamPing, error) {
	// Every outbound call must carry a timeout so a hung dependency cannot stall core workers.
	rpcCtx, cancel := context.WithTimeout(ctx, defaultRPCTimeout)
	defer cancel()

	if corrID := logging.CorrelationIDFromContext(ctx); corrID != "" {
		rpcCtx = metadata.AppendToOutgoingContext(rpcCtx, correlationMetadataKey, corrID)
	}

	resp, err := c.rpc.Ping(rpcCtx, &skeletonv1.PingRequest{})
	if err != nil {
		return app.DownstreamPing{}, fmt.Errorf("ticketing gRPC ping: %w", err)
	}

	ts, err := time.Parse(time.RFC3339Nano, resp.GetTimestamp())
	if err != nil {
		ts = time.Now().UTC()
	}

	return app.DownstreamPing{
		Service:       resp.GetService(),
		CorrelationID: resp.GetCorrelationId(),
		Timestamp:     ts,
	}, nil
}
