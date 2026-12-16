# ADR-0012: Build the `discovery` service in Go

**Date:** 2026-12-09
**Status:** Accepted

## Context

`PRD-engineering.md` originally specified Python (FastAPI) for the `discovery` service, primarily to leave a natural home for future machine-learning work. However, Phase 1 / P5 explicitly excludes ML: ranker v1 is a rules-based weighted sum over normalized signals, Postgres full-text and trigram search, Redis caching with singleflight and jittered TTLs (R11), and batched `interaction_events` ingestion.

Keeping `discovery` as the sole Python service in a Go monorepo introduces significant cross-cutting overhead:
- `discovery` cannot import the shared Go libraries in `libs/` (`config`, `logging`, `httpx`, `authn`, `events`, `inbox`, `observability`, `testkit`), forcing duplicate implementations in Python.
- A second language runtime requires separate migration tooling (`Alembic` vs `golang-migrate`), CI linters/test runners, and container base images.
- The documented cut-order fallback ("merge `discovery` back into `core` as a module") would require rewriting `discovery` from Python to Go if triggered.

## Decision

Implement the `discovery` service in **Go**, using the same stack (`Gin`, `sqlc`, `pgx`, `golang-migrate`), clean-architecture layout, and shared `libs/` as `core`, `ticketing`, `payment`, and `notification`.

## Consequences

**Positive:**
- Full reuse of `libs/` for JWKS auth, correlation IDs, problem-details error responses, RabbitMQ inbox/consumer handling, OpenTelemetry, and `testkit`.
- Native Go `singleflight` and goroutine/channel batching fit R11 (cache stampede protection) and batched interaction writes cleanly.
- Single backend toolchain (`go.mod`, `golangci-lint`, `sqlc`, `golang-migrate`, multi-stage Go Dockerfiles) across all five services.
- Merging `discovery` into `core` later (if the cut order is triggered) is straightforward package movement rather than a rewrite.

**Negative / Trade-offs:**
- Python ML libraries are not available in-process in `discovery`. When ML ranking is justified by A/B holdout results post-MVP, offline training will run in Python against exported `interaction_events`, and inference will either load exported weights/models in Go or call a separate scoring component behind an interface.
