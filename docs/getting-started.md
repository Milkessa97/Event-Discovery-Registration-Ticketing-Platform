# Project Structure & Getting Started Guide

This guide explains what every folder and root file in the repository is for, and the exact order to start building **Phase P0 (Walking Skeleton)** without getting overwhelmed or breaking architectural rules.

---

## 1. What Every File & Folder Does

### Root Files

| Path | Purpose |
|---|---|
| `AGENTS.md` | The rulebook and guardrails for AI-assisted tasks: current phase (`P0`), non-negotiable engineering rules, tech stack, and definition of done. |
| `README.md` | Public project overview for humans (architecture diagram, setup, recorded load/chaos results). Written and expanded as milestones complete. |
| `go.mod` | Single Go module (`event-platform`) shared across all five Go services and `libs/`. |
| `Makefile` | Standardized commands (`up`, `down`, `gen`, `test`, `migrate`, `seed`, `lint`, `check`) so local dev and CI run the exact same checks. |
| `.gitignore` | Prevents build artifacts, `node_modules`, `.next`, logs, and `.env` secrets from being committed. |
| `.env.example` | Safe template of non-secret local environment variables. Copy to `.env` when running locally. |

---

### Documentation & CI

| Path | Purpose |
|---|---|
| `docs/PRD.md` | Product requirements (`EVT-*`, `REG-*`, `TKT-*`, etc.), user flows, and milestones. |
| `docs/PRD-engineering.md` | Technical architecture: service boundaries, checkout saga, concurrency matrix (`R1–R11`), RabbitMQ topology, caching, and Kubernetes plan. |
| `docs/API-CONTRACT-DRAFT.md` | Human-readable catalog of endpoints, gRPC calls, events, and screen-to-API mappings before formal specs are written in `contracts/`. |
| `docs/dependencies.md` | Approved packages and tools. Any new package must be proposed and approved before use. |
| `docs/task-template.md` | Prompt template for breaking work into small, plan-first tasks. |
| `docs/adr/` | Architecture Decision Records (why a choice was made and what trade-offs were accepted), e.g., `006-discovery-service-in-go.md`. |
| `docs/runbooks/` | Step-by-step operational recovery guides (stuck outbox, DLQ replay, failed reconciliation, provider outage, hold-sweeper failure), written as those pieces are built. |
| `.github/workflows/` | GitHub Actions CI pipelines (lint, import-boundary check, unit/integration tests, contract validation, generated-code freshness, image builds). |

---

### Contracts & Generated Code

| Path | Purpose |
|---|---|
| `contracts/openapi/` | OpenAPI v1 YAML specs for external REST/JSON endpoints (`contracts/openapi/<service>/v1.yaml`). **Source of truth** for REST APIs. |
| `contracts/proto/` | Protobuf v1 definitions for internal synchronous gRPC calls (`contracts/proto/<service>/v1/*.proto`). |
| `contracts/events/` | JSON schemas for asynchronous RabbitMQ events (`contracts/events/<type>.v1.json`) using the CloudEvents-style envelope. |
| `gen/` | Code generated from `contracts/` by `make gen` (Go server/client stubs, protobuf types, TypeScript API types for `web/`). Committed to Git; never edited by hand. |

> **Rule:** Always edit `contracts/` first, then run `make gen`. CI checks that `make gen` produces no uncommitted diff.

---

### Shared Technical Libraries (`libs/`)

`libs/` holds **only** technical, cross-cutting code—never business logic (if a rule mentions events, tickets, or payments, it belongs in a service). Extract code here only when two or more services need it, and `libs/` never imports `services/`.

| Package | Purpose |
|---|---|
| `libs/config/` | Typed environment-variable loading and validation at startup. |
| `libs/logging/` | Structured JSON logger setup with `correlation_id` and PII/secret redaction rules. |
| `libs/httpx/` | Shared HTTP helpers: `X-Correlation-Id` middleware, panic recovery, `/healthz` & `/readyz` handlers, and standard problem-details error responses. |
| `libs/authn/` | JWT verification via JWKS and extraction of user/organization claims. |
| `libs/idempotency/` | Helpers for `Idempotency-Key` request handling. |
| `libs/events/` | Standard event envelope and broker interface (plus the RabbitMQ implementation) so business code never imports `amqp091-go` directly. |
| `libs/outbox/` | Transactional outbox relay helpers (write event in DB TX → publish with publisher confirms → mark sent). |
| `libs/inbox/` | Idempotent message consumer helpers (record `message_id` inside the handler's DB transaction). |
| `libs/observability/` | Prometheus metrics and OpenTelemetry tracing wiring. |
| `libs/testkit/` | Shared test helpers for spinning up real Postgres and RabbitMQ via `testcontainers-go`. |

---

### Backend Services (`services/`)

There are **five Go services**, each owning its own PostgreSQL logical database (no cross-service table queries or direct service-to-service imports):

| Service | Phase | Responsibility |
|---|---|---|
| `services/core/` | P1 | Users, auth (email login codes / Google), JWKS, organizations, invitations/memberships, follows, events, and event lifecycle. |
| `services/ticketing/` | P1–P3 | Ticket types, registration questions & answers, inventory holds, orders, Ed25519-signed QR tickets, online/offline check-in, refunds (business side), waitlists, certificates, and verified reviews. |
| `services/payment/` | P2 | Payment provider adapter + fake simulator, webhook verification, payment state machine, fees, payables, manual payouts, provider refunds, daily reconciliation. |
| `services/notification/` | P4 | Consumes events and delivers emails, in-app notifications, web push, and optional Telegram messages asynchronously with retries and DLQ. |
| `services/discovery/` | P5 | Event read model, rules-based feed ranker v1 with reason labels, A/B holdout, Postgres full-text/trigram search, saves/dismissals, and batched interaction logging. |

Each service uses the same **clean architecture** layout:

```text
services/<service>/
├── cmd/api/main.go          # HTTP (and gRPC) server entrypoint
├── cmd/worker/main.go       # Background entrypoint: RabbitMQ consumers, outbox relay, sweepers
├── internal/
│   ├── domain/              # Core entities, invariants, state machines (NO framework/DB imports)
│   ├── app/                 # Use cases and small interfaces (ports) they need (e.g. RunInTx)
│   ├── adapters/            # HTTP handlers, gRPC servers/clients, Postgres repos, messaging
│   └── platform/            # Config loading, dependency wiring, logging, health checks
├── migrations/              # Versioned SQL migrations for this service's DB only
├── queries/                 # SQL queries for sqlc code generation
└── README.md                # Service-specific notes (plus sqlc.yaml and Dockerfile when added)
```

---

### Frontend, Deployment, Testing & Tools

| Path | Purpose |
|---|---|
| `web/` | Mobile-first Next.js (TypeScript) PWA client. Uses generated OpenAPI types from `contracts/`, never hand-written request/response types. |
| `deploy/compose/` | Local dev Docker Compose stack (Postgres, Redis, RabbitMQ, services) and `nginx/` reverse-proxy gateway config. |
| `deploy/k8s/base/` | Base Kubernetes manifests (Deployments, Services, probes, NetworkPolicies, Gateway API `Gateway`/`HTTPRoute`, migration Jobs) for Phase P6. |
| `deploy/k8s/overlays/` | Kustomize environment overlays (`dev`, `prod`) for `kind`/`k3d` or a cluster. |
| `tests/e2e/` | End-to-end flow tests across running services (checkout, refunds, check-in). |
| `tests/load/` | `k6` load test scripts (ticket sale spike, feed/search, webhook bursts) for Phase P7. |
| `tests/chaos/` | Failure injection tests/scripts (kill pods mid-saga, pause RabbitMQ, flush Redis, delay webhooks) for Phase P7. |
| `tools/` | Operational and developer scripts (e.g., DLQ message inspection/replay, local seed scripts). |

---

## 2. How to Work Day-to-Day

1. **Follow one phase at a time.** `AGENTS.md` is currently on **P0 (walking skeleton)**. Do not build P1 business features (`core` auth/events, `ticketing` holds) until P0 is complete.
2. **Work in small, plan-first tasks.** Use [docs/task-template.md](task-template.md) for each task (around ≤5 files per task), review the plan before approving edits, and verify `make check` output every time.
3. **Contract first.** Define the OpenAPI / Protobuf / Event schema in `contracts/` before writing service handler/consumer code.

---

## 3. Which Step Comes First (Your Exact P0 Roadmap)

Follow these steps in order. Each step is small, verifiable, and builds directly on the previous one.

### Step 0: Local Environment & Git Baseline (10 minutes)
1. **Open a fresh terminal** (or restart your IDE) so `go`, `docker`, and `make` are all on `PATH`, then verify:
   ```powershell
   go version
   docker --version
   make --version
   ```
2. **Start Docker Desktop** and confirm `docker ps` works without errors.
3. *(Optional)* **Set your real Go module path** if you have a GitHub handle (recommended before adding Go packages):
   ```powershell
   go mod edit -module github.com/<your-username>/event-platform
   ```
4. **Create `.env` locally** (never commit it):
   ```powershell
   Copy-Item .env.example .env
   ```
5. **Make an initial Git commit** of the docs and empty scaffold so every future task has a clean `git diff`.

---

### Step 1: Lock In P0 Tooling Decisions & Doc Sync (Small Docs Task)
Before adding third-party packages to `go.mod`, resolve the `*(choose in P0)*` items in [docs/dependencies.md](dependencies.md) and record short ADRs in `docs/adr/`:
- **Logging:** standard `log/slog` vs `rs/zerolog` (hint: `log/slog` has zero external dependencies and supports JSON + structured context natively).
- **Codegen:** `oapi-codegen` for Go OpenAPI + `buf` (or `protoc`) for Protobuf.
- **JWT / JWKS:** `golang-jwt/jwt` and/or `lestrrat-go/jwx`.
- *(Optional cleanup)* Sync the v0.2 doc changes listed in [docs/API-CONTRACT-DRAFT.md](API-CONTRACT-DRAFT.md#L542-L546) (`pending_review` removal, email login codes) into `PRD.md`, `PRD-engineering.md`, and `AGENTS.md`.

---

### Step 2: Infrastructure via Docker Compose (`make up`)
Build `deploy/compose/docker-compose.yml` and `deploy/compose/nginx/nginx.conf` with:
- **PostgreSQL** (init script creating the 5 logical databases: `core`, `ticketing`, `payment`, `notification`, `discovery`)
- **Redis**
- **RabbitMQ** (with the management UI enabled on port `15672`)
- **NGINX** gateway container (initially routing `/healthz` or `/v1/...` stubs)
- Wire `make up` and `make down` in `Makefile`.

**Done when:** `make up` starts all containers healthy and you can open the RabbitMQ Management UI in your browser.

---

### Step 3: RabbitMQ Spike (Before Writing `libs/events`)
`AGENTS.md` specifically requires a small standalone spike **before** abstracting `libs/events`:
- Write a tiny throwaway/spike publisher and consumer using `rabbitmq/amqp091-go` against your Compose RabbitMQ.
- Configure the durable `events` topic exchange, publisher confirms, manual acks, a TTL retry queue, and a dead-letter exchange + `.dlq` queue.
- Force the consumer to fail and watch the message retry with delay and land in the DLQ in the RabbitMQ UI.

**Why first:** You understand how RabbitMQ retries and dead-letters actually work before designing the `libs/events` interface.

---

### Step 4: Minimal `contracts/` Skeleton & `make gen`
Create a tiny initial contract (for example a `/v1/ping` or `/healthz` OpenAPI/proto stub) and wire `make gen` so code generation into `gen/` works end to end and `git diff` verification is ready.

---

### Step 5: Core `libs/` & Real `make check`
Build only the P0 shared packages needed right now (skip `outbox`, `inbox`, `idempotency` until P1/P2):
1. `libs/config` (env loading)
2. `libs/logging` (JSON logger with `correlation_id`)
3. `libs/httpx` (`X-Correlation-Id` middleware, `/healthz`, `/readyz`, standard error JSON)
4. `libs/authn` (middleware stub for P0; real JWKS verification arrives in P1)
5. Wire `Makefile` targets: `lint` (`golangci-lint` + an import-boundary check enforcing `AGENTS.md` §5), `test` (`go test ./...`), `gen`, and `check` (lint + import-boundary + tests + contract validation + `make gen` diff check).

---

### Step 6: Two Minimal Services Traced Through NGINX
Create minimal `cmd/api/main.go` entrypoints (plus `Dockerfile`s) for **`core`** and **`ticketing`**:
- Both expose `/healthz` and `/readyz` (checking Postgres/Redis/RabbitMQ connectivity).
- One test endpoint routes `Client → NGINX → Service A → Service B`, forwarding `X-Correlation-Id`.
- **Done when:** One request through NGINX produces structured JSON logs in both services with the **exact same `correlation_id`**.

---

### Step 7: GitHub Actions CI (`.github/workflows/ci.yml`)
Add a workflow that runs `make check` and builds the service Docker images on every push/PR.

Once Steps 0–7 pass, **Phase P0 is complete**, and you update `> **Current phase:** P1` in `AGENTS.md` and start building `core` and `ticketing`!
