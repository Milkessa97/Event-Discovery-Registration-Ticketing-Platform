package platform

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"event-platform/libs/config"
	"event-platform/libs/events"
	"event-platform/libs/outbox"
)

// RunWorker starts core's transactional outbox relay until ctx is cancelled.
func RunWorker(ctx context.Context, cfg config.ServiceConfig, logger *slog.Logger) error {
	if err := cfg.RequireDB(); err != nil {
		return err
	}
	if err := cfg.RequireRabbitMQ(); err != nil {
		return err
	}

	pool, err := pgxpool.New(ctx, cfg.DBURL)
	if err != nil {
		return fmt.Errorf("create postgres pool: %w", err)
	}
	defer pool.Close()

	broker, err := events.DialRabbitMQ(cfg.RabbitMQURL, logger, events.RabbitMQConfig{})
	if err != nil {
		return err
	}
	defer func() { _ = broker.Close() }()

	relay := outbox.NewRelay(pool, broker, "core-service", logger, outbox.RelayConfig{
		PollInterval: 500 * time.Millisecond,
		BatchSize:    100,
		Lease:        30 * time.Second,
	})

	logger.Info("core outbox relay worker started")
	return relay.Run(ctx)
}
