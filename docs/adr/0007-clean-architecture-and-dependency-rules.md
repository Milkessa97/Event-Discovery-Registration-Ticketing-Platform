# ADR-0007: Clean architecture per service and enforced dependency rules

**Date:** 2026-12-16
**Status:** Accepted

## Context

In a single Go module monorepo, nothing in the Go compiler stops `core` from importing a non-`internal` package in `ticketing`, or stops domain logic from importing Gin, `pgx`, or `amqp091-go`. Over time, shortcuts like that turn microservices into a coupled distributed monolith.

## Decision

Organize every Go service into clean-architecture layers (`cmd/{api,worker}`, `internal/domain`, `internal/app`, `internal/adapters`, `internal/platform`) and enforce strict dependency boundaries in [.golangci.yml](../../.golangci.yml) using `golangci-lint` v2 `depguard`:
1. `libs/` must never import `services/`.
2. No service may import any other service (services communicate only via `gen/` contracts and events).
3. `internal/domain` and `internal/app` must never import frameworks/drivers (`gin`, `pgx`, `amqp091-go`, `go-redis`, `grpc`) or `internal/adapters`/`internal/platform`.
4. `internal/domain` must never import `internal/app`.

## Consequences

**Positive:**
- Violations fail `make lint` and GitHub Actions CI automatically before code merges.
- Domain invariants and use cases stay testable in pure Go without running databases or HTTP servers.

**Negative / Trade-offs:**
- Requires defining small ports in `internal/app` and mapping between HTTP/gRPC/DB structs and domain types rather than sharing one struct across layers.
