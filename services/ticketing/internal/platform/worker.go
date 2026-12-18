package platform

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"event-platform/libs/config"
	"event-platform/libs/events"
	"event-platform/libs/inbox"
	"event-platform/libs/outbox"
	"event-platform/services/ticketing/internal/adapters/postgres"
	"event-platform/services/ticketing/internal/app"
)

const (
	ticketingEventsQueue   = "ticketing.events"
	ticketingInboxConsumer = "ticketing.core_events"
)

// RunWorker starts ticketing's RabbitMQ consumer using transactional inbox deduplication (R10).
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

	syncUC := app.NewReadModelSyncUseCase(logger)
	bindings := []string{"core.user.#", "core.organization.#", "core.event.#"}

	relay := outbox.NewRelay(pool, broker, "ticketing-service", logger, outbox.RelayConfig{
		PollInterval: 500 * time.Millisecond,
		BatchSize:    100,
		Lease:        30 * time.Second,
	})

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	errCh := make(chan error, 2)
	go func() {
		logger.Info("ticketing event consumer worker started", slog.String("queue", ticketingEventsQueue))
		errCh <- broker.Consume(runCtx, ticketingEventsQueue, bindings, func(msgCtx context.Context, env events.Envelope) error {
			processed, err := inbox.RunInTx(msgCtx, pool, ticketingInboxConsumer, env, func(txCtx context.Context, tx pgx.Tx) error {
				return syncUC.HandleInTx(txCtx, postgres.NewReadModelTxRepo(tx), app.IncomingEvent{
					ID:            env.ID,
					Type:          env.Type,
					Time:          env.Time,
					CorrelationID: env.CorrelationID,
					Data:          env.Data,
				})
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

			logger.InfoContext(msgCtx, "projected core event into ticketing read models",
				slog.String("consumer", ticketingInboxConsumer),
				slog.String("event_id", env.ID),
				slog.String("event_type", env.Type),
				slog.String("subject", env.Subject),
			)
			return nil
		})
	}()

	go func() {
		logger.Info("ticketing outbox relay worker started")
		errCh <- relay.Run(runCtx)
	}()

	err = <-errCh
	cancel()
	secondErr := <-errCh
	if err != nil {
		return err
	}
	return secondErr
}
