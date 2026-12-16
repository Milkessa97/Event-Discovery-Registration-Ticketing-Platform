# ADR-0004: Use RabbitMQ as the asynchronous message broker

**Date:** 2026-12-08
**Status:** Accepted (from `PRD-engineering.md` section 4.4; supersedes NATS JetStream)

## Context

Services need reliable asynchronous event delivery (`core` → `ticketing`/`discovery`/`notification`, `payment` → `ticketing`, `ticketing` → `notification`/`payment`). The owner is learning message brokers hands-on and needs clear visibility into queues, retries, and dead-lettered messages.

## Decision

Use **RabbitMQ** with a single durable `topic` exchange (`events`), service-owned durable queues, publisher confirms, persistent messages, manual acknowledgements, bounded prefetch, TTL retry queues, and dead-letter exchanges (`.dlq`). Wrap publishing and consuming behind the broker-agnostic interfaces in `libs/events`.

## Consequences

**Positive:**
- Management UI makes exchanges, bindings, unacked counts, retries, and DLQs directly observable during development and debugging.
- Built-in dead-letter exchanges (`x-dead-letter-exchange`) support delayed retries and poison-message isolation cleanly.

**Negative / Trade-offs:**
- Acknowledged messages cannot be replayed from RabbitMQ (unlike Kafka), and RabbitMQ does not deduplicate deliveries—consumers must use `inbox_messages` for idempotency.
- Delayed retries require paired TTL retry queues rather than native scheduled offsets.
