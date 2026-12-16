# ADR-0011: Standard library `log/slog` for structured JSON logging

**Date:** 2026-12-16
**Status:** Accepted

## Context

`AGENTS.md` requires structured JSON logs across every service with `correlation_id` propagated across HTTP, gRPC, and RabbitMQ events, and no PII or secrets logged. `docs/dependencies.md` left the choice between `rs/zerolog` and Go's standard library `log/slog` for P0.

## Decision

Use Go's standard library **`log/slog`** (`slog.NewJSONHandler`) wrapped in `libs/logging` with a `contextHandler` that automatically attaches `service` and `correlation_id` (from `context.Context`) whenever `*Context` logging methods (`InfoContext`, `WarnContext`, `ErrorContext`) are called.

## Consequences

**Positive:**
- Zero external logging dependencies to maintain or scan in `go.mod`.
- Built-in `slog.Handler` wrapping makes `correlation_id` injection automatic across HTTP handlers, gRPC servers, outbox relays, and RabbitMQ consumers.

**Negative / Trade-offs:**
- Slightly higher allocations per log line than `zerolog` at extreme log volumes, which is negligible for our target scale and easy to swap behind `libs/logging` if ever needed.
