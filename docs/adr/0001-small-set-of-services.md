# ADR-0001: Small, justified set of five services

**Date:** 2026-12-08
**Status:** Accepted (from `PRD-engineering.md` section 1)

## Context

While a modular monolith is fastest for initial product validation, this project also serves as an explicit distributed-systems engineering showcase (independent scaling of ticketing hot paths, isolated payment security surface, async notifications, and message-driven integration). Splitting into too many fine-grained services would create operational overhead and chatty network calls for a solo developer.

## Decision

Cap the backend at **five services** (`core`, `ticketing`, `payment`, `notification`, `discovery`) plus infrastructure (`postgres`, `redis`, `rabbitmq`, gateway). Every service boundary must be justified in an ADR, and services are delivered in stages (P0–P7) with a documented cut order (`discovery` back into `core`, then internal gRPC to REST) if schedule pressure arises.

## Consequences

**Positive:**
- Keeps operational complexity bounded while proving real distributed-systems patterns (outbox/inbox, gRPC saga, async workers).
- Clear ownership per domain without microservices sprawl.

**Negative / Trade-offs:**
- Higher setup cost in P0 than a single-process monolith (multiple Docker images, Compose services, and per-service databases).
