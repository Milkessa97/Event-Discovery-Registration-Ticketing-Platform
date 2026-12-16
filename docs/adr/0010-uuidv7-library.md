# ADR-0010: UUIDv7 library (`github.com/google/uuid`)

**Date:** 2026-12-16
**Status:** Accepted

## Context

`PRD-engineering.md` section 10 and `docs/schema-p0.md` section 3 standardize on application-generated **UUIDv7** primary keys for time-ordered PostgreSQL B-tree inserts. During P0, temporary `crypto/rand` UUIDv4 helpers were used in three places (`tests/db`, `libs/httpx`, `services/core`) until a UUIDv7 package was formally chosen and added to `docs/dependencies.md`.

## Decision

Adopt **`github.com/google/uuid`** (`uuid.NewV7()`, pinned at `v1.6.0` in `go.mod`) as the approved UUIDv7 library across all Go services and shared libraries, and add it to `docs/dependencies.md`. Replace the temporary P0 `crypto/rand` v4 helpers as P1 services and migrations are built.

## Consequences

**Positive:**
- Standard, widely maintained package (`google/uuid`) with native RFC 9562 UUIDv7 support (`NewV7`) and zero extra transitive dependencies (already in `go.mod` via `testcontainers-go`).
- Time-ordered primary keys reduce Postgres index fragmentation compared to random UUIDv4.

**Negative / Trade-offs:**
- `uuid.NewV7()` embeds millisecond timestamps in the ID prefix (acceptable for internal/public resource IDs; security tokens and verification codes still use `crypto/rand`).
