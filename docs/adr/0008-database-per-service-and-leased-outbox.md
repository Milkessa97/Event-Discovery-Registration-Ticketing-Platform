# ADR-0008: Database per service and transactional outbox with a lease

**Date:** 2026-12-16
**Status:** Accepted

## Context

Services must never share tables or join across service boundaries, and publishing events directly to RabbitMQ after `tx.Commit()` creates a dual-write bug (a crash between commit and publish silently drops events, while holding a DB transaction open during broker I/O exhausts database connections).

## Decision

1. **Database & role per service:** Run one logical PostgreSQL database and least-privilege login role (`<svc>_svc`) per service (`core`, `ticketing`, `payment`, `notification`, `discovery`), with `PUBLIC` `CONNECT` revoked so cross-database connections fail at Postgres level (`01_databases.sh`). Migrations run via `golang-migrate` as each service's own role.
2. **Leased transactional outbox (`outbox_events`):** Business state changes and `outbox.Insert` commit in one local transaction. A background relay claims batches in a short atomic `UPDATE ... RETURNING` using `FOR UPDATE SKIP LOCKED` and a 30-second `locked_until` lease, publishes to RabbitMQ with publisher confirms *outside* any transaction, and then sets `published_at = now()` (or increments `attempts` with exponential backoff + jitter on failure).
3. **Idempotent inbox (`inbox_messages`):** Consumers deduplicate `(consumer, message_id)` inside the handler's local transaction (`ON CONFLICT DO NOTHING`) before committing and sending manual AMQP `Ack`.

## Consequences

**Positive:**
- Enforces strict data ownership at the database layer (verified in `tests/db/`).
- Eliminates dual-write loss without keeping Postgres transactions open across RabbitMQ network calls.
- Safe to scale multiple relay workers concurrently via `FOR UPDATE SKIP LOCKED`.

**Negative / Trade-offs:**
- Event delivery has small polling latency (`500ms` default) and is at-least-once (if a relay crashes after publishing and before marking `published_at`, the lease expires and consumers deduplicate via `inbox_messages`).
