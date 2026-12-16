package events

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"event-platform/libs/logging"
)

const (
	// DefaultExchange is the single durable topic exchange used across the platform (PRD-engineering.md section 4.5).
	DefaultExchange = "events"
	defaultPrefetch = 10
	defaultRetries  = 3
	defaultRetryTTL = 2 * time.Second
)

// RabbitMQConfig tunes RabbitMQ retry, prefetch, and topology behavior.
type RabbitMQConfig struct {
	Exchange   string
	Prefetch   int
	MaxRetries int64
	RetryTTL   time.Duration
}

// RabbitMQBroker implements Publisher and Consumer over RabbitMQ with publisher confirms,
// manual acknowledgements, bounded prefetch, TTL retry queues, and dead-letter queues.
type RabbitMQBroker struct {
	conn   *amqp.Connection
	cfg    RabbitMQConfig
	logger *slog.Logger

	pubMu sync.Mutex
	pubCh *amqp.Channel
}

// DialRabbitMQ connects to RabbitMQ and sets up a confirm-enabled publishing channel.
func DialRabbitMQ(url string, logger *slog.Logger, cfg RabbitMQConfig) (*RabbitMQBroker, error) {
	if cfg.Exchange == "" {
		cfg.Exchange = DefaultExchange
	}
	if cfg.Prefetch <= 0 {
		cfg.Prefetch = defaultPrefetch
	}
	if cfg.MaxRetries <= 0 {
		cfg.MaxRetries = defaultRetries
	}
	if cfg.RetryTTL <= 0 {
		cfg.RetryTTL = defaultRetryTTL
	}
	if logger == nil {
		logger = slog.Default()
	}

	conn, err := amqp.Dial(url)
	if err != nil {
		return nil, fmt.Errorf("dial rabbitmq: %w", err)
	}

	pubCh, err := conn.Channel()
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("open publish channel: %w", err)
	}
	if err := pubCh.ExchangeDeclare(cfg.Exchange, "topic", true, false, false, false, nil); err != nil {
		_ = pubCh.Close()
		_ = conn.Close()
		return nil, fmt.Errorf("declare exchange %s: %w", cfg.Exchange, err)
	}
	// Enable publisher confirms so callers (like the outbox relay) know RabbitMQ persisted the event.
	if err := pubCh.Confirm(false); err != nil {
		_ = pubCh.Close()
		_ = conn.Close()
		return nil, fmt.Errorf("enable publisher confirms: %w", err)
	}

	return &RabbitMQBroker{
		conn:   conn,
		cfg:    cfg,
		logger: logger,
		pubCh:  pubCh,
	}, nil
}

// Close closes the publishing channel and underlying RabbitMQ connection.
func (b *RabbitMQBroker) Close() error {
	b.pubMu.Lock()
	var pubErr error
	if b.pubCh != nil {
		pubErr = b.pubCh.Close()
		b.pubCh = nil
	}
	b.pubMu.Unlock()

	connErr := b.conn.Close()
	return errors.Join(pubErr, connErr)
}

// Publish validates env, marshals it as JSON, and publishes persistently waiting for broker confirmation.
func (b *RabbitMQBroker) Publish(ctx context.Context, env Envelope) error {
	if err := env.Validate(); err != nil {
		return fmt.Errorf("invalid envelope: %w", err)
	}

	payload, err := json.Marshal(env)
	if err != nil {
		return fmt.Errorf("marshal envelope: %w", err)
	}

	return b.publishRaw(ctx, b.cfg.Exchange, env.Type, env.ID, env.CorrelationID, payload, amqp.Table{})
}

func (b *RabbitMQBroker) publishRaw(
	ctx context.Context,
	exchange, routingKey, messageID, correlationID string,
	body []byte,
	headers amqp.Table,
) error {
	// Serialize access to the shared AMQP publishing channel because amqp091-go channels are not goroutine-safe.
	b.pubMu.Lock()
	defer b.pubMu.Unlock()

	if b.pubCh == nil {
		return errors.New("publish channel is closed")
	}

	dc, err := b.pubCh.PublishWithDeferredConfirmWithContext(ctx, exchange, routingKey, false, false, amqp.Publishing{
		MessageId:     messageID,
		CorrelationId: correlationID,
		DeliveryMode:  amqp.Persistent,
		ContentType:   "application/json",
		Timestamp:     time.Now().UTC(),
		Headers:       headers,
		Body:          body,
	})
	if err != nil {
		return fmt.Errorf("publish %s to %s: %w", routingKey, exchange, err)
	}

	acked, err := dc.WaitContext(ctx)
	if err != nil {
		return fmt.Errorf("wait publisher confirm: %w", err)
	}
	if !acked {
		return fmt.Errorf("broker nacked event %s (%s)", messageID, routingKey)
	}
	return nil
}

// Consume declares the durable queue, retry queue, and DLQ topology, then delivers events until ctx is cancelled.
func (b *RabbitMQBroker) Consume(ctx context.Context, queue string, bindings []string, handler Handler) error {
	if strings.TrimSpace(queue) == "" {
		return errors.New("queue name is required")
	}
	if len(bindings) == 0 {
		return errors.New("at least one binding pattern is required")
	}

	ch, err := b.conn.Channel()
	if err != nil {
		return fmt.Errorf("open consume channel: %w", err)
	}
	defer func() { _ = ch.Close() }()

	if err := b.declareQueueTopology(ch, queue, bindings); err != nil {
		return err
	}
	if err := ch.Qos(b.cfg.Prefetch, 0, false); err != nil {
		return fmt.Errorf("set qos: %w", err)
	}

	deliveries, err := ch.Consume(queue, "", false, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("consume %s: %w", queue, err)
	}

	b.logger.InfoContext(ctx, "rabbitmq consumer started", slog.String("queue", queue), slog.Any("bindings", bindings))

	for {
		select {
		case <-ctx.Done():
			b.logger.Info("rabbitmq consumer stopping", slog.String("queue", queue))
			return nil
		case d, ok := <-deliveries:
			if !ok {
				return fmt.Errorf("deliveries channel closed for %s", queue)
			}
			b.handleDelivery(ctx, queue, d, handler)
		}
	}
}

func (b *RabbitMQBroker) declareQueueTopology(ch *amqp.Channel, queue string, bindings []string) error {
	retryExchange := queue + ".retry.dlx"
	retryQueue := queue + ".retry"
	dlqExchange := queue + ".dlq.dlx"
	dlqQueue := queue + ".dlq"

	if err := ch.ExchangeDeclare(b.cfg.Exchange, "topic", true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare exchange %s: %w", b.cfg.Exchange, err)
	}
	if err := ch.ExchangeDeclare(retryExchange, "fanout", true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare retry exchange %s: %w", retryExchange, err)
	}
	if err := ch.ExchangeDeclare(dlqExchange, "fanout", true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare dlq exchange %s: %w", dlqExchange, err)
	}

	// Main queue dead-letters rejected deliveries into <queue>.retry.dlx.
	if _, err := ch.QueueDeclare(queue, true, false, false, false, amqp.Table{
		"x-dead-letter-exchange": retryExchange,
	}); err != nil {
		return fmt.Errorf("declare queue %s: %w", queue, err)
	}
	for _, pattern := range bindings {
		if err := ch.QueueBind(queue, pattern, b.cfg.Exchange, false, nil); err != nil {
			return fmt.Errorf("bind queue %s to %s: %w", queue, pattern, err)
		}
	}

	// Retry queue holds failed messages for RetryTTL, then returns them to the main exchange
	// preserving their original routing key.
	if _, err := ch.QueueDeclare(retryQueue, true, false, false, false, amqp.Table{
		"x-message-ttl":          int32(b.cfg.RetryTTL.Milliseconds()),
		"x-dead-letter-exchange": b.cfg.Exchange,
	}); err != nil {
		return fmt.Errorf("declare retry queue %s: %w", retryQueue, err)
	}
	if err := ch.QueueBind(retryQueue, "", retryExchange, false, nil); err != nil {
		return fmt.Errorf("bind retry queue %s: %w", retryQueue, err)
	}

	if _, err := ch.QueueDeclare(dlqQueue, true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare dlq %s: %w", dlqQueue, err)
	}
	if err := ch.QueueBind(dlqQueue, "", dlqExchange, false, nil); err != nil {
		return fmt.Errorf("bind dlq %s: %w", dlqQueue, err)
	}
	return nil
}

func (b *RabbitMQBroker) handleDelivery(ctx context.Context, queue string, d amqp.Delivery, handler Handler) {
	var env Envelope
	if err := json.Unmarshal(d.Body, &env); err != nil {
		b.logger.Error("unmarshal event failed; moving directly to dlq", slog.String("queue", queue), slog.Any("error", err))
		b.sendToDLQAndAck(ctx, queue, d, "invalid JSON envelope: "+err.Error())
		return
	}

	msgCtx := ctx
	if env.CorrelationID != "" {
		msgCtx = logging.WithCorrelationID(msgCtx, env.CorrelationID)
	}

	if err := handler(msgCtx, env); err == nil {
		if ackErr := d.Ack(false); ackErr != nil {
			b.logger.ErrorContext(msgCtx, "ack message failed", slog.String("queue", queue), slog.Any("error", ackErr))
		}
		return
	} else {
		deaths := RejectCount(queue, d.Headers)
		if deaths < b.cfg.MaxRetries {
			b.logger.WarnContext(msgCtx, "handler failed; nacking to retry queue",
				slog.String("queue", queue),
				slog.String("event_type", env.Type),
				slog.Int64("attempt", deaths+1),
				slog.Any("error", err),
			)
			// requeue=false routes via x-dead-letter-exchange into the TTL retry queue.
			if nackErr := d.Nack(false, false); nackErr != nil {
				b.logger.ErrorContext(msgCtx, "nack message failed", slog.String("queue", queue), slog.Any("error", nackErr))
			}
			return
		}

		b.logger.ErrorContext(msgCtx, "handler exceeded max retries; moving to dlq",
			slog.String("queue", queue),
			slog.String("event_type", env.Type),
			slog.Int64("retries", deaths),
			slog.Any("error", err),
		)
		b.sendToDLQAndAck(msgCtx, queue, d, err.Error())
	}
}

func (b *RabbitMQBroker) sendToDLQAndAck(ctx context.Context, queue string, d amqp.Delivery, reason string) {
	headers := make(amqp.Table, len(d.Headers)+2)
	for k, v := range d.Headers {
		headers[k] = v
	}
	headers["x-failure-reason"] = reason
	headers["x-original-routing-key"] = d.RoutingKey

	pubCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	// Confirm the DLQ publish before acking the main queue so a crash cannot lose the poison message.
	if err := b.publishRaw(pubCtx, queue+".dlq.dlx", d.RoutingKey, d.MessageId, d.CorrelationId, d.Body, headers); err != nil {
		b.logger.ErrorContext(ctx, "publish to dlq failed; nacking with requeue", slog.String("queue", queue), slog.Any("error", err))
		_ = d.Nack(false, true)
		return
	}
	if err := d.Ack(false); err != nil {
		b.logger.ErrorContext(ctx, "ack after dlq publish failed", slog.String("queue", queue), slog.Any("error", err))
	}
}

// RejectCount returns how many times RabbitMQ dead-lettered this message out of queue due to rejection.
func RejectCount(queue string, headers amqp.Table) int64 {
	raw, ok := headers["x-death"]
	if !ok {
		return 0
	}
	entries, ok := raw.([]any)
	if !ok {
		return 0
	}

	var total int64
	for _, entry := range entries {
		tbl, ok := entry.(amqp.Table)
		if !ok {
			if m, mOK := entry.(map[string]any); mOK {
				tbl = amqp.Table(m)
			} else {
				continue
			}
		}
		if tbl["queue"] == queue && tbl["reason"] == "rejected" {
			switch c := tbl["count"].(type) {
			case int64:
				total += c
			case int32:
				total += int64(c)
			}
		}
	}
	return total
}
