# ADR-0013: Use `sqlc` for typed PostgreSQL access

**Date:** 2026-12-16
**Status:** Accepted

## Context

Each Go service owns its PostgreSQL database and runs concurrency-critical SQL (atomic seat decrement `UPDATE ... WHERE sold_count + held_count + 1 <= capacity`, `FOR UPDATE SKIP LOCKED`, `UPDATE ... WHERE checked_in_at IS NULL RETURNING`). Using an ORM would hide exact SQL semantics and risk implicit queries or N+1 loads; hand-writing `pgx` `Rows.Scan` boilerplate for 50+ P1 queries is slow and error-prone.

## Decision

Use **`sqlc` (`v1.31.1`)** per service (`services/<service>/sqlc.yaml`) generating `pgx/v5` Go code directly from `migrations/` DDL and `queries/*.sql`, committed and checked in `make check` / CI.

## Consequences

**Positive:**
- Full control over exact PostgreSQL queries, locks, partial indexes, and atomic conditional updates (`R1`, `R2`, `R6`, `R7`, `R9`).
- Compile-time type checking between SQL queries, migrations, and Go adapters without reflection or runtime ORM magic.
- Generated types stay strictly inside `internal/adapters/postgres/` and are mapped to `domain`/`app` types.

**Negative / Trade-offs:**
- Dynamic multi-filter search/list queries require SQL patterns (e.g. nullable filter parameters) or small explicit `pgx` query builders where SQL structure changes dynamically.
- Contributors must install `sqlc` locally and re-run `make gen` after modifying SQL queries.
