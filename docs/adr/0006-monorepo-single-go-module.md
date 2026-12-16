# ADR-0006: Monorepo with a single Go module

**Date:** 2026-12-16
**Status:** Accepted

## Context

The platform consists of five Go services (`core`, `ticketing`, `payment`, `notification`, `discovery`), shared technical packages under `libs/`, generated contract packages under `gen/`, and integration tests under `tests/`. Managing six or more separate `go.mod` files (or separate Git repositories) would require constant `replace` directives, multi-repo releases, and version drift across shared libraries.

## Decision

Use a **single repository** with **one root `go.mod`** (`module event-platform`) covering all Go services, `libs/`, `gen/`, `tests/`, and `tools/`. Service Dockerfiles build from the repository root (`docker build -f services/<svc>/Dockerfile .`) and copy only `go.mod`, `go.sum`, `libs/`, `gen/`, and that specific service's directory.

## Consequences

**Positive:**
- `make check` runs `golangci-lint`, `go vet`, and `go test ./...` across the entire codebase in one command.
- Updating `gen/` or `libs/` immediately type-checks all five services together at compile time.

**Negative / Trade-offs:**
- All Go services share one dependency graph in `go.mod`, so service isolation must be enforced explicitly by CI lint rules (`depguard`, ADR-0007) and selective `COPY` in each `Dockerfile`.
