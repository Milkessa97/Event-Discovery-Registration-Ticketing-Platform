// Package main implements a standalone RabbitMQ spike (P0.6) to exercise:
//   - durable topic exchange ("events") -> main queue ("spike.main")
//   - delayed retries via dead-lettering ("spike.retry.dlx" -> "spike.retry" with TTL -> back to "events")
//   - terminal dead-lettering ("spike.dlq.dlx" -> "spike.dlq") after maxRetries
//   - publisher confirms, manual acks, bounded prefetch, and crash redelivery.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

const (
	eventsExchange = "events"
	retryExchange  = "spike.retry.dlx"
	dlqExchange    = "spike.dlq.dlx"

	mainQueue  = "spike.main"
	retryQueue = "spike.retry"
	dlqQueue   = "spike.dlq"

	bindingPattern = "spike.#"
	retryTTLMs     = int32(2000)
	maxRetries     = int64(3)
)

func main() {
	mode := flag.String("mode", "consume", "mode: setup | publish | consume | crash-once")
	routingKey := flag.String("key", "spike.ok", "routing key when publishing (e.g. spike.ok or spike.fail)")
	body := flag.String("body", "hello from rabbit-spike", "message body when publishing")
	limit := flag.Int("limit", 0, "stop after handling N terminal messages (0 = run until Ctrl+C)")
	flag.Parse()

	loadDotEnv(".env")
	amqpURL := buildAMQPURL()

	conn, err := amqp.Dial(amqpURL)
	if err != nil {
		log.Fatalf("dial rabbitmq: %v", err)
	}
	defer func() { _ = conn.Close() }()

	ch, err := conn.Channel()
	if err != nil {
		log.Fatalf("open channel: %v", err)
	}
	defer func() { _ = ch.Close() }()

	if err := declareTopology(ch); err != nil {
		log.Fatalf("declare topology: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch *mode {
	case "setup":
		log.Printf("topology ready: exchange=%s queues=[%s, %s, %s]", eventsExchange, mainQueue, retryQueue, dlqQueue)
	case "publish":
		if err := runPublish(ctx, ch, *routingKey, *body); err != nil {
			log.Fatalf("publish: %v", err)
		}
	case "consume":
		// Use a dedicated channel for DLQ publishing so publisher confirms stay isolated
		// from consumer deliveries and manual acks on ch.
		pubCh, err := conn.Channel()
		if err != nil {
			log.Fatalf("open dlq publish channel: %v", err)
		}
		defer func() { _ = pubCh.Close() }()
		if err := pubCh.Confirm(false); err != nil {
			log.Fatalf("enable dlq publisher confirms: %v", err)
		}
		if err := runConsume(ctx, ch, pubCh, *limit); err != nil {
			log.Fatalf("consume: %v", err)
		}
	case "crash-once":
		if err := runCrashOnce(ctx, ch); err != nil {
			log.Fatalf("crash-once: %v", err)
		}
	default:
		log.Fatalf("unknown -mode=%q (expected setup|publish|consume|crash-once)", *mode)
	}
}

// declareTopology sets up the durable topic exchange, main queue, TTL retry loop, and DLQ.
func declareTopology(ch *amqp.Channel) error {
	if err := ch.ExchangeDeclare(eventsExchange, "topic", true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare events exchange: %w", err)
	}
	if err := ch.ExchangeDeclare(retryExchange, "fanout", true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare retry exchange: %w", err)
	}
	if err := ch.ExchangeDeclare(dlqExchange, "fanout", true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare dlq exchange: %w", err)
	}

	// Main queue dead-letters rejected messages into spike.retry.dlx.
	if _, err := ch.QueueDeclare(mainQueue, true, false, false, false, amqp.Table{
		"x-dead-letter-exchange": retryExchange,
	}); err != nil {
		return fmt.Errorf("declare main queue: %w", err)
	}
	if err := ch.QueueBind(mainQueue, bindingPattern, eventsExchange, false, nil); err != nil {
		return fmt.Errorf("bind main queue: %w", err)
	}

	// Retry queue holds messages for retryTTLMs, then dead-letters back to "events".
	// We intentionally omit x-dead-letter-routing-key so RabbitMQ keeps the original
	// routing key (e.g. "spike.fail") when re-entering the topic exchange.
	if _, err := ch.QueueDeclare(retryQueue, true, false, false, false, amqp.Table{
		"x-message-ttl":          retryTTLMs,
		"x-dead-letter-exchange": eventsExchange,
	}); err != nil {
		return fmt.Errorf("declare retry queue: %w", err)
	}
	if err := ch.QueueBind(retryQueue, "", retryExchange, false, nil); err != nil {
		return fmt.Errorf("bind retry queue: %w", err)
	}

	// DLQ holds poison messages after maxRetries for manual inspection or replay.
	if _, err := ch.QueueDeclare(dlqQueue, true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare dlq queue: %w", err)
	}
	if err := ch.QueueBind(dlqQueue, "", dlqExchange, false, nil); err != nil {
		return fmt.Errorf("bind dlq queue: %w", err)
	}

	return nil
}

// runPublish turns on publisher confirms and sends one persistent message to events.
func runPublish(ctx context.Context, ch *amqp.Channel, key, body string) error {
	if err := ch.Confirm(false); err != nil {
		return fmt.Errorf("enable publisher confirms: %w", err)
	}

	pubCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	if err := publishWithConfirm(pubCtx, ch, eventsExchange, key, []byte(body), amqp.Table{}); err != nil {
		return err
	}
	log.Printf("published and confirmed: exchange=%s key=%s body=%q", eventsExchange, key, body)
	return nil
}

// publishWithConfirm marks the message persistent and blocks until RabbitMQ confirms
// it has accepted the message, preventing silent message loss on network/broker blips.
func publishWithConfirm(ctx context.Context, ch *amqp.Channel, exchange, key string, body []byte, headers amqp.Table) error {
	dc, err := ch.PublishWithDeferredConfirmWithContext(ctx, exchange, key, false, false, amqp.Publishing{
		DeliveryMode: amqp.Persistent,
		ContentType:  "text/plain",
		Timestamp:    time.Now().UTC(),
		Headers:      headers,
		Body:         body,
	})
	if err != nil {
		return fmt.Errorf("publish to %s/%s: %w", exchange, key, err)
	}

	acked, err := dc.WaitContext(ctx)
	if err != nil {
		return fmt.Errorf("wait confirm: %w", err)
	}
	if !acked {
		return errors.New("broker nacked publishing")
	}
	return nil
}

// runConsume processes messages from spike.main using manual acks and prefetch=1.
func runConsume(ctx context.Context, ch, dlqPubCh *amqp.Channel, limit int) error {
	// Bounded prefetch prevents one worker from hoarding unacked messages.
	if err := ch.Qos(1, 0, false); err != nil {
		return fmt.Errorf("set qos: %w", err)
	}

	deliveries, err := ch.Consume(mainQueue, "rabbit-spike-consumer", false, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("start consume: %w", err)
	}

	log.Printf("waiting for messages on %s (prefetch=1, maxRetries=%d, retryTTL=%dms)...", mainQueue, maxRetries, retryTTLMs)
	handled := 0

	for {
		select {
		case <-ctx.Done():
			log.Printf("shutting down consumer")
			return nil
		case d, ok := <-deliveries:
			if !ok {
				return errors.New("deliveries channel closed")
			}

			terminal, err := handleDelivery(ctx, dlqPubCh, d)
			if err != nil {
				return err
			}
			if terminal {
				handled++
				if limit > 0 && handled >= limit {
					log.Printf("reached limit=%d terminal messages, exiting", limit)
					return nil
				}
			}
		}
	}
}

// handleDelivery returns true once a message reaches a terminal outcome (acked or moved to DLQ).
func handleDelivery(ctx context.Context, dlqPubCh *amqp.Channel, d amqp.Delivery) (bool, error) {
	deaths := mainQueueRejectCount(d.Headers)
	log.Printf("received key=%s redelivered=%v deaths=%d body=%q", d.RoutingKey, d.Redelivered, deaths, string(d.Body))

	if !strings.HasPrefix(d.RoutingKey, "spike.fail") {
		if err := d.Ack(false); err != nil {
			return false, fmt.Errorf("ack message: %w", err)
		}
		log.Printf("acked key=%s", d.RoutingKey)
		return true, nil
	}

	if deaths < maxRetries {
		log.Printf("simulated failure (attempt %d/%d); nacking to retry queue", deaths+1, maxRetries)
		// requeue=false is critical: requeue=true would spin in an immediate tight loop.
		// With false, RabbitMQ routes the rejected message via spike.retry.dlx into spike.retry.
		if err := d.Nack(false, false); err != nil {
			return false, fmt.Errorf("nack message for retry: %w", err)
		}
		return false, nil
	}

	reason := fmt.Sprintf("exceeded max retries (%d) on key=%s", maxRetries, d.RoutingKey)
	headers := cloneHeaders(d.Headers)
	headers["x-failure-reason"] = reason
	headers["x-original-routing-key"] = d.RoutingKey

	pubCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	// Confirm the DLQ write BEFORE acking spike.main so a crash cannot lose the poison message.
	if err := publishWithConfirm(pubCtx, dlqPubCh, dlqExchange, d.RoutingKey, d.Body, headers); err != nil {
		return false, fmt.Errorf("publish to dlq: %w", err)
	}
	if err := d.Ack(false); err != nil {
		return false, fmt.Errorf("ack after dlq publish: %w", err)
	}
	log.Printf("moved to %s: key=%s reason=%q", dlqQueue, d.RoutingKey, reason)
	return true, nil
}

// runCrashOnce reads a single delivery and exits without calling Ack.
// This simulates a worker crash mid-handler so RabbitMQ redelivers the message.
func runCrashOnce(ctx context.Context, ch *amqp.Channel) error {
	if err := ch.Qos(1, 0, false); err != nil {
		return fmt.Errorf("set qos: %w", err)
	}

	deliveries, err := ch.Consume(mainQueue, "rabbit-spike-crasher", false, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("start consume: %w", err)
	}

	log.Printf("crash-once waiting for 1 message on %s...", mainQueue)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case d, ok := <-deliveries:
		if !ok {
			return errors.New("deliveries channel closed")
		}
		log.Printf("received key=%s body=%q — exiting WITHOUT Ack to trigger redelivery", d.RoutingKey, string(d.Body))
		return nil
	}
}

// mainQueueRejectCount returns how many times this message was rejected from spike.main.
// RabbitMQ appends an x-death entry per hop (both spike.main/rejected and spike.retry/expired),
// so we filter specifically on queue=spike.main and reason=rejected.
func mainQueueRejectCount(headers amqp.Table) int64 {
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
		// amqp091-go decodes nested AMQP field tables as the named amqp.Table type,
		// not plain map[string]any, so check amqp.Table first.
		tbl, ok := entry.(amqp.Table)
		if !ok {
			if m, mOK := entry.(map[string]any); mOK {
				tbl = amqp.Table(m)
			} else {
				continue
			}
		}
		if tbl["queue"] == mainQueue && tbl["reason"] == "rejected" {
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

// cloneHeaders copies AMQP headers so DLQ metadata can be added without mutating the delivery map.
func cloneHeaders(src amqp.Table) amqp.Table {
	dst := make(amqp.Table, len(src)+2)
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

// buildAMQPURL constructs the AMQP connection URI from environment variables or Compose defaults.
func buildAMQPURL() string {
	host := envOrDefault("RABBITMQ_HOST", "localhost")
	port := envOrDefault("RABBITMQ_PORT", "5672")
	user := envOrDefault("RABBITMQ_USER", "platform")
	pass := envOrDefault("RABBITMQ_PASSWORD", "platform_dev_password")
	return fmt.Sprintf("amqp://%s:%s@%s:%s/", user, pass, host, port)
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// loadDotEnv reads key=value pairs from path without overriding variables already set in the environment.
func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if os.Getenv(k) == "" {
			_ = os.Setenv(k, v)
		}
	}
}
