package platform

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"event-platform/libs/config"
	"event-platform/libs/events"
	"event-platform/libs/inbox"
)

const (
	ticketingEventsQueue   = "ticketing.events"
	ticketingInboxConsumer = "ticketing.core_events"
)

// RunWorker starts ticketing's RabbitMQ consumer using transactional inbox deduplication.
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

	logger.Info("ticketing event consumer worker started", slog.String("queue", ticketingEventsQueue))
	return broker.Consume(ctx, ticketingEventsQueue, []string{"core.organization.#", "core.event.#"}, func(msgCtx context.Context, env events.Envelope) error {
		processed, err := inbox.RunInTx(msgCtx, pool, ticketingInboxConsumer, env, func(context.Context, pgx.Tx) error {
			// P1.4 updates ticketing's local event/organization read models inside this transaction.
			return nil
		})
		if err != nil {
			return err
		}

		if !processed {
			logger.InfoContext(msgCtx, "duplicate message skipped",
				slog.String("consumer", ticketingInboxConsumer),
				slog.String("event_id", env.ID),
				slog.String("event_type", env.Type),
			)
			return nil
		}

		logger.InfoContext(msgCtx, "recorded core event in inbox",
			slog.String("consumer", ticketingInboxConsumer),
			slog.String("event_id", env.ID),
			slog.String("event_type", env.Type),
			slog.String("subject", env.Subject),
		)
		return nil
	})
}
