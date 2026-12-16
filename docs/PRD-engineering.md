# Event Platform: Engineering PRD (Microservices, Payments, Concurrency)

**Status:** Draft v0.3
**Date:** 8 December 2026
**Changes in v0.3:** gateway decision updated (NGINX in Docker Compose, Gateway API in Kubernetes; ADR-005); new sections 4.6 (API design standards), 4.7 (gateway and webhooks), and 4.8 (repository scaffold); contracts now live in `contracts/`.
**Changes in v0.2:** RabbitMQ replaces NATS JetStream as the message broker (ADR-004 updated; broker topology added in section 4.5; delivery rules in section 7.3 rewritten).
**Owner:** Miki
**Companion to:** `PRD.md` (product MVP). This document defines *how* the system is built; the product PRD defines *what* it does.
**Goals of this document:** (1) a production-minded backend that correctly handles money, inventory, and concurrency; (2) a portfolio-grade microservices project using Docker and Kubernetes, with evidence a reviewer can verify.

---

## 1. Purpose and framing

This project serves two goals that sometimes conflict:

1. **Product goal:** validate an event discovery and ticketing product with real organizers and attendees.
2. **Engineering goal:** demonstrate sound distributed-systems design: correct payments, no overselling, reliable messaging, caching, observability, and container orchestration.

**Decision (ADR-001): build a small, justified set of services, not a large one.**
The product PRD recommended a modular monolith for speed. This PRD deliberately chooses microservices because the engineering/learning goal is explicit. To keep the cost of that choice under control:

- Cap the system at **five services plus infrastructure**. Every boundary must be justified in an ADR (section 4.2).
- Use a **monorepo**, shared libraries for cross-cutting concerns, and Docker Compose for day-to-day development.
- Build in **stages** (section 15) so there is a working, demonstrable system early, and so the product pilot is never blocked by infrastructure work.
- "Designed perfectly" means **defensible**: each decision has a recorded rationale and trade-off, and each correctness claim has an automated test.

---

## 2. Scope

### 2.1 In scope
- Five services: `core`, `ticketing`, `payment`, `notification`, `discovery`.
- Gateway, service-to-service communication, message broker, caches, per-service databases.
- Checkout saga, transactional outbox, idempotent consumers, webhook handling, reconciliation.
- Concurrency control for inventory, payments, refunds, and check-in.
- Docker images, Compose environment, Kubernetes manifests, CI/CD pipeline.
- Observability (logs, metrics, traces), resilience patterns, load and failure testing.

### 2.2 Out of scope
Service mesh, Kafka or stream-processing clusters, multi-region deployment, full event sourcing, CQRS everywhere, ML training platforms, native mobile apps, and anything the product PRD defers (providers, sponsors, planning workspace).

---

## 3. Engineering principles

1. **Correctness before scale.** Invariants (never oversell, never double-charge, never issue a ticket without confirmed payment) are enforced in the database, not only in application code.
2. **The database is the source of truth.** Redis and the broker are accelerators and transports. Losing a cache must never corrupt state; losing a message must never lose a payment.
3. **At-least-once delivery plus idempotent handlers** instead of pretending exactly-once exists.
4. **Each service owns its data.** No cross-service joins or shared tables.
5. **Make failure visible and recoverable:** timeouts, retries with backoff, dead-letter queues, reconciliation jobs, and runbooks.
6. **Measure, don't claim.** Performance and scale statements in the README come from recorded test runs.

---

## 4. Architecture

### 4.1 Overview

```mermaid
flowchart LR
  Client[Web / PWA] --> Ingress[Gateway: NGINX or Gateway API<br/>TLS, routing, rate limit]
  Ingress --> Core[core-service<br/>identity, orgs, events]
  Ingress --> Ticketing[ticketing-service<br/>inventory, orders, tickets, check-in]
  Ingress --> Discovery[discovery-service<br/>feed, search, ranking]
  Ingress --> Payment[payment-service<br/>webhooks only]

  Ticketing -- gRPC --> Payment
  Payment -- HTTPS --> Provider[(Payment Provider)]
  Provider -- webhooks --> Ingress

  Core --> CoreDB[(core DB)]
  Ticketing --> TicketDB[(ticketing DB)]
  Payment --> PayDB[(payment DB)]
  Discovery --> DiscDB[(discovery DB)]
  Notification[notification-service] --> NotifDB[(notification DB)]

  Core -.events.-> Bus{{RabbitMQ}}
  Ticketing -.events.-> Bus
  Payment -.events.-> Bus
  Bus -.-> Notification
  Bus -.-> Discovery
  Bus -.-> Ticketing

  Discovery --> Redis[(Redis)]
  Core --> Redis
  Ticketing --> Redis
```

### 4.2 Service boundaries and justification

| Service | Responsibility | Language | Why it is a separate service |
|---|---|---|---|
| `core` | Users, authentication, organizations, memberships, follows, events, categories, public profile pages | Go | Standard CRUD domain; owns identity and event content. Identity and catalog are kept together deliberately to avoid a chatty, low-value split. |
| `ticketing` | Ticket types, inventory, holds, orders, tickets, QR signing, check-in, offline sync, refunds (business side) | Go | Strongest consistency requirements; hot path during sales spikes; needs to scale and be tuned independently. |
| `payment` | Provider adapter, payment initiation, webhook ingestion and verification, payment state machine, fees, payables, payouts record, reconciliation | Go | Isolates provider integration, secrets, and webhook endpoints; narrow, security-sensitive surface; independent release cadence. |
| `notification` | Consumes events; sends email, optional Telegram, web push; preferences, templates, retries, rate limits | Go | Asynchronous, bursty, constrained by third-party limits; failures must never block checkout. |
| `discovery` | Feed ranking (rules v1), search, user affinity features, interaction-event ingestion, A/B assignment | Go | Read-heavy; different scaling profile; rules v1 needs SQL, Redis, and singleflight without duplicating `libs/`; ML is deferred behind contracts (ADR-0012). |

**ADR-002:** *Merge identity and catalog into `core`.* Splitting them would create synchronous coupling on almost every request with no independent scaling benefit.
**ADR-003:** *Do not create a separate "orders" or "inventory" service.* Orders, holds, and inventory must change in one local transaction; splitting them would force a distributed transaction on the most critical path.

### 4.3 Data ownership

- One PostgreSQL logical database (or schema with a dedicated role) per service. In development, one Postgres instance hosts all of them; in production-like environments, use separate instances if budget allows.
- Services never read each other's tables. They exchange data through APIs and events.
- Services keep small **local read models** of data they need (for example, `ticketing` stores a minimal copy of event status, dates, and organization ID from `core` events) so that request handling does not depend on a synchronous call to `core`.

### 4.4 Communication

| Style | Used for | Technology |
|---|---|---|
| Synchronous, external | Client to services | REST/JSON with OpenAPI specs |
| Synchronous, internal | Needs an immediate answer (for example `ticketing` asks `payment` to initiate a payment) | gRPC (protobuf) with deadlines |
| Asynchronous | State-change notification, fan-out, integration | RabbitMQ (durable queues, publisher confirms, manual acknowledgements) |

**ADR-004:** *RabbitMQ over NATS JetStream or Kafka.* Chosen because the owner is new to message brokers: RabbitMQ has abundant learning material, a management UI that makes queues, retries, and dead letters visible, and built-in dead-letter exchanges. Trade-offs: acknowledged messages cannot be replayed, the broker does not de-duplicate (the inbox table and idempotent handlers do that job), delayed retries need TTL retry queues, and it is heavier to run than NATS. Publishing and consuming sit behind a small interface in the shared events library so the broker can be swapped later. Revisit if replay or throughput needs outgrow it. This supersedes the earlier choice of NATS JetStream.
**ADR-005:** *A reverse-proxy gateway, not a custom gateway service.* NGINX runs as the gateway in Docker Compose; Kubernetes uses Gateway API (`Gateway` and `HTTPRoute`). The community Ingress NGINX controller was retired in March 2026 and must not be used. TLS, routing, and coarse rate limiting live at the gateway; each service still validates JWTs with a shared library and enforces its own authorization. A dedicated gateway service or backend-for-frontend is added only if a real need appears. See section 4.7.

### 4.5 Event contract

All events share an envelope (CloudEvents-style) and are versioned:

```json
{
  "id": "uuid",
  "type": "ticketing.order.confirmed",
  "source": "ticketing-service",
  "time": "ISO-8601",
  "subject": "order:<uuid>",
  "schema_version": 1,
  "correlation_id": "uuid",
  "data": { }
}
```

Rules: additive changes only within a version; breaking changes bump `schema_version` and run both versions during migration; schemas live in `contracts/events/` (and `contracts/proto/` for gRPC) and are validated in CI.

**Event catalog (initial)**

| Producer | Events |
|---|---|
| `core` | `user.created`, `user.updated`, `organization.created`, `organization.updated`, `organization.member_changed`, `organization.verification_changed`, `event.published`, `event.updated`, `event.closed`, `event.cancelled`, `follow.created`, `follow.deleted` |
| `ticketing` | `hold.created`, `hold.expired`, `order.created`, `order.confirmed`, `order.expired`, `ticket.issued`, `ticket.checked_in`, `refund.requested` |
| `payment` | `payment.initiated`, `payment.succeeded`, `payment.failed`, `refund.succeeded`, `payout.recorded` |
| clients via `discovery` ingest API | `interaction.*` (impression, view, search, save, share, dismiss) |

**Broker topology (RabbitMQ)**

- One durable `topic` exchange named `events`. The routing key is the event type (for example `payment.succeeded`).
- Each consuming service owns its own durable queue(s), bound with patterns (for example `ticketing.payments` bound to `payment.*`). Producers never know who consumes.
- Producers use **publisher confirms** and persistent messages; the outbox relay marks a row sent only after the broker confirms.
- Consumers use **manual acknowledgements**, sent only after the handler's database transaction commits, with a bounded prefetch.
- Failed messages go through TTL-based retry queues with increasing delays, then to a dead-letter exchange and a `<queue>.dlq` queue for inspection and replay.
- Use quorum queues where the broker runs clustered; single-node classic queues are fine for local development.
- Contact details and secrets (6-digit login codes, invitation links) never travel through RabbitMQ events. `core` sends secret-bearing emails directly through the shared mailer (`net/smtp`); `notification` sends all other notifications asynchronously and resolves contact details via `core.v1.UserDirectoryService.GetContacts`.

### 4.6 API design standards

**Contract first.** Write or update the contract before the code. Contracts are the source of truth and live in `contracts/`.

| Kind | Who calls it | Style | Contract file |
|---|---|---|---|
| External | Browser, Telegram bot, scanner app | REST/JSON | `contracts/openapi/<service>/v1.yaml` |
| Internal, answer needed now | Another service | gRPC with a deadline | `contracts/proto/<service>/v1/*.proto` |
| Internal, "something happened" | Any interested service | Event over RabbitMQ | `contracts/events/<type>.v1.json` |

**Versioning**
- The version belongs to the transport layer only: the URL prefix `/v1`, the protobuf package `<service>.v1`, and the event `schema_version`. It never appears in domain or application code.
- Additive changes (a new optional field or endpoint) stay in the same version. Breaking changes (removing or renaming a field, changing meaning) create `/v2` handlers beside `/v1`; both call the same use cases through their own request and response types. Remove v1 only after every consumer has moved.
- Create `/v1` from day one. Do not expect a v2 for a long time.

**Conventions**
- Resource-oriented URLs with nouns (`/v1/events/{id}/registrations`), standard HTTP methods, UUID identifiers.
- Status codes: 200/201 success, 400 malformed, 401 not authenticated, 403 forbidden, 404 not found, 409 conflict (sold out, duplicate), 422 validation, 429 rate limited.
- One error shape everywhere (problem-details style): `{ "type", "title", "status", "detail", "correlation_id" }`.
- `Idempotency-Key` header is required on order, payment, and refund creation.
- Money as `{ "amount_minor": 15000, "currency": "ETB" }`. Times as ISO-8601 in UTC.
- Cursor-based pagination; filters as query parameters.
- Every request accepts and returns a correlation ID header (`X-Correlation-Id`).

**Microservice-specific rules**
- A service's API is a promise to its callers. Never expose its database shape.
- Avoid long synchronous chains (A calls B calls C). Use events for state changes.
- Every outbound call has a timeout. Retry only safe or idempotent operations. Put a circuit breaker around the payment provider.
- Stay backward compatible (expand, migrate, contract) and run contract checks in CI.

### 4.7 Gateway and webhooks (ADR-005)

**What the gateway does:** TLS termination, routing by path prefix (for example `/v1/events` to `core`, `/v1/orders` to `ticketing`, `/webhooks/<provider>` to `payment`), coarse rate limiting, request size and timeout limits, and forwarding of the correlation ID header.

**What it does not do:** hold business logic, merge data from several services, or act as the only place authorization happens. Every service validates the JWT itself and enforces organization-scoped permissions. Internal gRPC endpoints are never routed through the gateway. A backend-for-frontend is added only if the web client needs one call that combines several services.

**By environment**
- **Docker Compose:** an NGINX container configured in `deploy/compose/nginx/nginx.conf`.
- **Kubernetes:** Gateway API (`Gateway` and `HTTPRoute` resources). The community Ingress NGINX controller was retired in March 2026 (no further releases, bug fixes, or security updates), so it must not be used. Choose a maintained Gateway API implementation in Phase 6 after checking current documentation, and keep routing rules simple and documented so the controller can be swapped.
- **No custom gateway service.**

**Webhooks**
- The only webhooks in the system are provider-to-`payment` callbacks at `/webhooks/<provider>`.
- Authenticate by verifying the signature over the **raw request body** (not a JWT), and check the timestamp to reject replays.
- Store the raw payload, respond 200 quickly, and process asynchronously. Deduplicate by the provider's event ID and answer duplicates with 200 as well.
- Treat the webhook as a hint: confirm the payment status with the provider's API before changing state.
- Services never call each other through webhooks; they use gRPC or events.
- Outgoing webhooks for organizers, if ever offered, are a separate feature requiring signing, retries, and a delivery log.

### 4.8 Repository scaffold

```
event-platform/
├── AGENTS.md                      # rules for the AI assistant (always at the root)
├── README.md                      # for humans; written later
├── Makefile                       # up, down, gen, test, migrate, seed, lint
├── go.mod                         # one Go module for all Go code
├── .github/workflows/             # CI
├── docs/
│   ├── PRD.md
│   ├── PRD-engineering.md
│   ├── adr/                       # one short file per decision
│   └── runbooks/
├── contracts/                     # source of truth for what services promise each other
│   ├── openapi/<service>/v1.yaml
│   ├── proto/<service>/v1/*.proto
│   └── events/<type>.v1.json
├── gen/                           # code generated from contracts; committed
├── services/
│   └── {core,ticketing,payment,notification,discovery}/   # Go
├── libs/                          # shared technical libraries (Go)
├── web/                           # Next.js client
├── deploy/
│   ├── compose/                   # docker-compose.yml, nginx/nginx.conf
│   └── k8s/{base,overlays}/       # Kustomize
├── tests/{e2e,load,chaos}/
└── tools/                         # DLQ replay, seed scripts
```

**Inside a Go service (clean architecture applied per service)**

```
services/ticketing/
├── cmd/api/main.go                # HTTP and gRPC server
├── cmd/worker/main.go             # consumers, outbox relay, sweepers
├── internal/
│   ├── domain/                    # entities, rules, state machines; no framework imports
│   ├── app/                       # use cases and the ports (interfaces) they need
│   ├── adapters/
│   │   ├── http/v1/               # Gin handlers and v1 request/response types
│   │   ├── grpc/v1/               # gRPC server
│   │   ├── postgres/              # repositories, sqlc, transaction manager
│   │   ├── messaging/             # RabbitMQ publisher, consumers, outbox relay
│   │   └── payment/               # gRPC client for the payment service
│   └── platform/                  # config, wiring, logging, health
├── migrations/                    # this service's database only
├── queries/                       # sqlc SQL
├── sqlc.yaml
├── Dockerfile                     # built from the repo root
└── README.md
```

- Two entry points (`api` and `worker`) let request handling and background work be scaled and restarted separately.
- Migrations and queries live with the service; no other service touches its tables.
- Build images from the repo root (`docker build -f services/<service>/Dockerfile .`) because images need `libs/` and `gen/`.
- `discovery` follows the same Go clean-architecture layout as the other four services.

**Shared libraries (`libs/`)**: `config`, `logging`, `httpx` (correlation ID, panic recovery, error format), `authn` (JWT verification, organization claims), `idempotency`, `events` (envelope and broker interface, with a `rabbitmq` adapter), `outbox`, `inbox`, `observability`, `testkit` (real Postgres and RabbitMQ for tests).
- Libraries contain only technical code, never business rules. If a rule mentions tickets, payments, or events, it belongs in a service.
- Extract code into `libs/` late, only when two or three services need it. No catch-all `common` package.
- Libraries never import services.

**Dependency rules** (enforced by an import-restriction lint in CI)
1. Services import `libs/` and `gen/`, never another service.
2. Inside a service, dependencies point inward: `adapters` to `app` to `domain`. Domain and app never import frameworks, database drivers, or the broker client.
3. Services talk to each other only through contracts (gRPC, REST, events).
4. Do not share domain models between services. Each service generates client code from the contracts and maps it to its own types.
5. Define interfaces where they are used (in `app`) and keep them small. Put the transaction behind a port (for example `RunInTx`) so a use case can save state and the outbox event atomically.
6. Never reuse HTTP request types as domain types, or domain types as database rows.

---

## 5. Checkout and payments design

### 5.1 Checkout saga (orchestrated by `ticketing`)

```mermaid
sequenceDiagram
  participant C as Client
  participant T as ticketing
  participant P as payment
  participant X as Provider
  participant N as notification

  C->>T: POST /orders (Idempotency-Key)
  T->>T: TX: reserve inventory (hold), create order PENDING, write outbox
  T->>P: gRPC InitiatePayment(order_id, amount, key)
  P->>X: create payment session
  P-->>T: payment_url
  T-->>C: order + payment_url
  C->>X: pays
  X->>P: webhook (signed)
  P->>P: verify signature, store webhook, verify with provider API
  P->>P: TX: payment SUCCEEDED, write outbox
  P-->>T: event payment.succeeded
  T->>T: TX (inbox dedupe): order PAID, hold to sold, issue tickets, write outbox
  T-->>N: event ticket.issued
  N-->>C: ticket via chosen channel
```

**Free RSVP:** reserve and issue in one local transaction; no payment step.

### 5.2 Compensation and edge cases

| Situation | Behavior |
|---|---|
| Payment fails or is cancelled | `payment.failed` releases the hold; order becomes `FAILED`. |
| Hold expires before payment | Sweeper releases inventory; order becomes `EXPIRED`. |
| `payment.succeeded` arrives for an `EXPIRED` order | Ticketing attempts to re-reserve inventory. If successful, proceed to issue tickets. If not, emit `refund.requested`; `payment` refunds automatically. |
| Duplicate or out-of-order webhooks | Deduplicated by provider event ID; payment state machine only allows forward transitions. |
| Redirect-only success from the browser | Ignored for ticket issuance. Tickets are issued only after server-side verification. |
| `ticketing` is down when `payment.succeeded` is published | Message stays in the durable queue and is redelivered until acknowledged; the handler is idempotent. |
| Event cancelled by organizer | `event.cancelled` triggers bulk refund workflow with per-order idempotency. |

### 5.3 Payment service requirements

- **Provider adapter interface** (`CreateSession`, `VerifyPayment`, `Refund`, `ParseWebhook`) so the provider can be swapped or mocked. Provider choice is **TBD** pending verification of eligibility, fees, settlement, and refund support.
- A **fake provider simulator** for tests and demos, including delayed, duplicated, and out-of-order webhooks.
- **Money as integers** in minor units plus an ISO currency code. No floating point anywhere near money.
- **Payment state machine:** `CREATED → PENDING → SUCCEEDED | FAILED | EXPIRED`, with `SUCCEEDED → REFUNDED | PARTIALLY_REFUNDED`. Illegal transitions are rejected and logged.
- **Webhook endpoint:** verify signature, store raw payload in `webhook_events` (unique on provider event ID), acknowledge quickly, process asynchronously, and always confirm status with the provider API before trusting it.
- **Fees and payables:** record gross amount, gateway fee, platform fee, and organizer payable as separate rows.
- **Append-only financial records** (payments, payables, payouts, refunds). Corrections are reversal entries, never edits.
- **Reconciliation job (CronJob):** daily comparison of provider transactions against local payments; discrepancies create alerts and a report.
- **Manual payouts** recorded in a `payouts` table first; a double-entry ledger is a later, optional upgrade.
- **Secrets** (provider keys, webhook secrets) stored as Kubernetes Secrets (or an external secret manager), never in images or the repository.

---

## 6. Concurrency and race-condition handling

The goal is to prove invariants under load, not just describe them.

### 6.1 Core invariants

1. `sold + held <= capacity` for every ticket type, at all times.
2. A ticket exists only for an order that is `PAID` (or a confirmed free RSVP).
3. A ticket can be checked in at most once.
4. A payment is confirmed or refunded at most once per provider transaction.
5. A refund for an order item happens at most once.

### 6.2 Scenario matrix

| # | Scenario | Mechanism | Verified by |
|---|---|---|---|
| R1 | Many buyers compete for the last tickets (overselling) | Atomic conditional update: `UPDATE ticket_types SET held = held + $n WHERE id = $1 AND sold + held + $n <= capacity`; zero rows updated means sold out. Database `CHECK` constraint as a backstop. | Concurrent test: N parallel buyers for K tickets must produce exactly K sold. |
| R2 | User double-clicks "Pay" or client retries | `Idempotency-Key` header; unique constraint on `(user_id, key)`; repeated request returns the original response. | Test sends the same request concurrently; one order exists. |
| R3 | Duplicate webhook deliveries | Unique constraint on provider event ID; idempotent processing. | Replay the same webhook 50 times; one state change. |
| R4 | Out-of-order webhooks (for example `failed` after `succeeded`) | Monotonic state machine; stale transitions ignored. | Property-style test over event permutations. |
| R5 | Hold expiry racing with payment confirmation | Row-level lock on the order during both transitions; defined rule: re-reserve or refund (section 5.2). | Test forces expiry and payment at the same instant. |
| R6 | Two scanners check in the same ticket | `UPDATE tickets SET checked_in_at = now() WHERE id = $1 AND checked_in_at IS NULL RETURNING id`; no row means already scanned. | Concurrent scan test; exactly one success. |
| R7 | Offline devices sync conflicting scans | Server applies batch idempotently; earliest valid `scanned_at` wins; conflicts written to `check_in_conflicts` for review. | Simulated two-device offline scenario. |
| R8 | Refund racing with check-in or a second refund | Lock the ticket/order row; state machine forbids refund after check-in unless an admin override is logged; unique refund per order item. | Concurrent refund/check-in tests. |
| R9 | Concurrent hold sweepers (multiple replicas) | `SELECT ... FOR UPDATE SKIP LOCKED` batches; safe to run on every replica. | Run several sweepers against expired holds; each hold released once. |
| R10 | Same message consumed twice (redelivery) | Inbox table with unique message ID checked inside the handler's transaction. | Redeliver messages after a simulated crash. |
| R11 | Cache stampede on a hot event page | Request coalescing (singleflight), TTL jitter, stale-while-revalidate. | Load test with cold cache; origin QPS stays bounded. |

### 6.3 Guidance

- Prefer **database constraints and atomic statements** over distributed locks. Avoid Redis locks for correctness-critical paths; if ever used, they require fencing tokens.
- Default isolation `READ COMMITTED` with explicit row locks or atomic updates; use `SERIALIZABLE` with retry only where reasoning about anomalies is otherwise hard, and document it.
- Keep transactions short; never call an external service while holding a database transaction open.
- Redis counters may power an approximate "few tickets left" display but are **never** the authority for purchase.

---

## 7. Messaging reliability

### 7.1 Transactional outbox
State change and the outgoing event are written in the **same local transaction** to an `outbox` table. A relay process publishes unpublished rows to RabbitMQ (with publisher confirms) and marks them sent only after the broker confirms. This removes the dual-write problem (database commit succeeds but publish fails, or the reverse).

### 7.2 Idempotent consumers (inbox)
Each consumer records processed message IDs in an `inbox` table inside the handler's transaction. Redelivery becomes a no-op.

### 7.3 Delivery rules
- Durable queues, persistent messages, and manual acknowledgements (ack only after the handler's transaction commits; nack or reject on failure).
- Retries with exponential backoff and jitter using TTL retry queues; after a max-delivery count, **dead-letter** through the dead-letter exchange to a DLQ queue.
- A small admin tool to inspect and replay DLQ messages.
- Ordering is not guaranteed across retries and redelivery. Handlers must tolerate reordering; where strict per-aggregate order matters, process that queue with a single consumer.
- Backpressure: bounded prefetch per consumer.
- RabbitMQ does not de-duplicate messages. Every message carries a unique `message_id`, and the consumer's inbox table provides the idempotency.
- Publisher confirms are enabled; unconfirmed messages stay in the outbox and are retried.

### 7.4 Queue use cases

| Use case | Producer to consumer | Notes |
|---|---|---|
| Ticket delivery and reminders | `ticketing` to `notification` | Never blocks checkout. Scheduled reminders use a scheduler job. |
| Event updates and cancellations | `core` to `ticketing`, `notification`, `discovery` | Keeps read models and search current. |
| Payment results | `payment` to `ticketing` | Core of the saga. |
| Refund requests | `ticketing` to `payment` | Idempotent per order item. |
| Interaction logging | clients to `discovery` ingest to batch writer | High volume; batched inserts into a time-partitioned table. |

---

## 8. Caching strategy

| Cache | Key pattern | TTL / invalidation | Notes |
|---|---|---|---|
| Event details | `event:{id}` | Short TTL plus invalidation on `event.updated` | Cache-aside; negative caching for 404s. |
| Organization profile | `org:{id}` | Short TTL plus invalidation | |
| User feed | `feed:{user}:{ranker_version}` | Short TTL | Skipped for holdout group where required for fairness of the A/B test. |
| Approximate availability | `avail:{ticket_type}` | Few seconds | Display only; purchase always checks the database. |
| Rate limiting | `rl:{route}:{subject}` | Window-based | Token bucket via Lua script. |
| Login code throttles | `login_code:{email_hash}` / `ip` | Minutes | Prevents email bombing and brute-force code guessing. |
| Idempotency fast path | `idem:{key}` | Hours | Database record is authoritative. |

Principles: cache-aside by default; **correctness must survive a full Redis flush** (this is a test); protect against stampedes with singleflight and jittered TTLs; use CDN or object-storage caching for images and static assets.

---

## 9. Service specifications (summary)

### 9.1 `core`
- Endpoints: auth (email login codes / Google), users, organizations (including public home page stats and paid verification), memberships, invitations, follows, events (CRUD, immediate publish lifecycle, post-publish moderation), categories and tags, public profiles.
- Issues short-lived JWT access tokens and rotating refresh cookies; exposes an internal-only `/.well-known/jwks.json` endpoint for other services.
- Emits `event.*`, `organization.*` (including `organization.member_changed` and `organization.verification_changed`), `user.*`, and `follow.*`.
- Sends secret-bearing emails (login codes, team invitations) directly via the shared mailer (`net/smtp`), never via RabbitMQ.

### 9.2 `ticketing`
- Endpoints: ticket types, registration settings & questions, registrations (open, approval, waitlist), orders, tickets, check-in (single, batch, offline manifest, `/v1/checkin/keys`), refund requests, certificates, and verified reviews (`P3`).
- Signs ticket QR payloads (Ed25519): `ticket_id`, `event_id`, version, signature. Scanners verify authenticity offline with the public key; the downloaded manifest adds cancelled/refunded status.
- Runs the hold sweeper and saga state machine; consumes `payment.*` and `event.*` events.
- Offline sync endpoint accepts batches `{device_id, scans[]}` and applies them idempotently.

### 9.3 `payment`
- Internal gRPC: `InitiatePayment`, `GetPayment`, `RequestRefund`.
- Public: webhook endpoint only.
- Jobs: webhook processor, reconciliation CronJob, payout recording tools for admins.

### 9.4 `notification`
- Consumes events, resolves user preferences and channel, renders templates (language-aware), sends with provider rate limits, retries, and records delivery attempts.
- Channels: email (baseline), optional Telegram bot, web push.
- Deduplicates notifications per `(user, template, subject)` within a window.

### 9.5 `discovery`
- Endpoints: feed, search, event dismissals, interaction ingest.
- Ranker v1 as defined in the product PRD (section 8): weighted interest, time, price, distance, affinity, freshness, capped popularity, diversity, exploration.
- Maintains user affinity features in Redis, updated from events; deterministic A/B variant assignment via hash of user ID; every response carries `ranker_version` and `variant`.
- Search: PostgreSQL full-text search plus trigram matching initially; a dedicated search engine is a later option if justified by measurement.
- Maintains its own read model of published events from `core` events.

---

## 10. Data design notes

- **Primary keys:** UUIDv7 (or ULID) for time-ordered inserts.
- **Money:** `BIGINT` minor units + `currency CHAR(3)`.
- **Time:** `TIMESTAMPTZ` stored in UTC; events store the local time zone separately.
- **Constraints as guardrails:** `CHECK (sold + held <= capacity)`, unique `(order_id, ticket_type_id)` where appropriate, unique idempotency keys, unique `webhook_events(provider, provider_event_id)`, unique `refunds(order_item_id)`.
- **Indexes:** partial indexes on active events (for example `status = 'published' AND start_time > now()`), composite on `(city, start_time)`, indexes for expiry sweeps on `holds(expires_at) WHERE released_at IS NULL`.
- **Partitioning:** `interaction_events` partitioned by time with a retention policy.
- **Per-service tables** (initial; aligned with the product PRD's list): `core` (users, organizations, organization_members, events, categories, tags, follows, outbox, inbox, audit_logs); `ticketing` (ticket_types, holds, orders, order_items, tickets, check_ins, check_in_conflicts, refunds, event_read_model, outbox, inbox); `payment` (payments, webhook_events, payables, payouts, refunds, idempotency_keys, outbox, inbox); `notification` (preferences, templates, notifications, delivery_attempts, inbox); `discovery` (event_read_model, user_interests, saves, interaction_events, dismissals, inbox).
- **Migrations:** versioned per service, run as a Kubernetes Job (or init step) before rollout; backward-compatible (expand, migrate, contract).

---

## 11. Security

- JWT validation in every service via shared middleware; internal calls use service credentials; Kubernetes NetworkPolicies restrict which pods can talk to which.
- Organization-scoped authorization checks enforced server-side on every request.
- Signed, unique QR payloads; duplicate-scan detection; screenshot sharing is a known risk, mitigated by scan-once semantics and optional per-ticket attendee name checks.
- Webhook signature verification, replay protection, and provider-API confirmation.
- Rate limiting at the gateway (coarse) and per route in Redis; login-code abuse protection.
- Input validation and parameterized queries; dependency and image scanning in CI.
- PII minimization; logs must never contain tokens, OTPs, or payment secrets.
- Audit log for admin actions, refunds, payouts, and role changes.

---

## 12. Observability and operations

- **Logs:** structured JSON with `correlation_id`, service, and request ID; the correlation ID propagates through HTTP, gRPC, and event envelopes.
- **Metrics (Prometheus):** request rate, errors, latency (RED), queue depth and consumer lag, outbox lag, DLQ size, hold expiries, oversell-guard rejections, webhook failures, payment-state transitions, cache hit ratio, DB pool saturation.
- **Tracing (OpenTelemetry):** end-to-end traces across checkout (HTTP, gRPC, and message hops).
- **Dashboards (Grafana):** checkout funnel, payment health, queue health, per-service golden signals.
- **Alerts:** outbox lag, DLQ growth, reconciliation mismatches, webhook error spikes, readiness failures.
- **Health:** `/healthz` (liveness) and `/readyz` (readiness; checks dependencies) on every service.
- **Runbooks** in `/docs/runbooks`: stuck outbox, DLQ replay, failed reconciliation, provider outage, hold-sweeper failure.
- **SLOs** are defined after baseline load tests (targets set from measurements, not guessed in advance).

---

## 13. Docker and Kubernetes

### 13.1 Containers
- Multi-stage builds; small final images (distroless or alpine); non-root user; read-only filesystem where possible; pinned base image versions.
- Configuration through environment variables (twelve-factor); secrets never baked in.
- Graceful shutdown: handle SIGTERM, stop accepting traffic, drain in-flight work, ack or nack messages safely.

### 13.2 Local development
- `docker compose up` starts the NGINX gateway, all services, Postgres, Redis, RabbitMQ (with its management UI), and observability stack with seed data and the fake payment provider.
- Makefile targets for build, test, migrate, seed, load-test.

### 13.3 Kubernetes
- Local cluster via **kind or k3d**; a small single-node cluster (for example k3s on one VPS) as an optional "live" environment. Managed Kubernetes is optional because of cost; the portfolio does not require a paid cluster to be credible.
- Manifests organized with **Kustomize** (base plus `dev` and `prod` overlays); Helm is an acceptable alternative.
- Per service: Deployment, Service, ConfigMap, Secret references, resource requests and limits, liveness/readiness/startup probes, rolling update strategy, PodDisruptionBudget, HorizontalPodAutoscaler.
- Cluster-level: Namespace separation, Gateway API (`Gateway` and `HTTPRoute`) with TLS, NetworkPolicies, ServiceAccounts with least privilege. The community Ingress NGINX controller is retired and must not be used; choose a maintained Gateway API implementation in Phase 6 after checking current documentation.
- Jobs and CronJobs: database migrations, hold sweeper (if run as a job), reconciliation, DLQ report.
- Stateful dependencies (Postgres, Redis, RabbitMQ): StatefulSets with persistent volumes in dev/demo; managed services are the recommended production choice, and this trade-off is documented.
- Optional: KEDA to scale `notification` and `discovery` consumers on queue depth.

### 13.4 CI/CD (GitHub Actions)
1. Lint and static analysis.
2. Unit and integration tests (real Postgres, Redis, RabbitMQ via testcontainers or service containers).
3. Contract validation (OpenAPI, protobuf, event schemas), a generated-code freshness check (`make gen` must produce no diff), and an import-boundary lint.
4. Build images; vulnerability scan (for example Trivy); push to a container registry.
5. Spin up a kind cluster in CI and run end-to-end smoke tests.
6. Deploy to the demo environment (GitOps with Argo CD is an optional extension).

---

## 14. Testing strategy

| Layer | What |
|---|---|
| Unit | Domain logic, state machines, ranker scoring, money math. |
| Integration | Each service with real Postgres, Redis, and RabbitMQ. |
| Contract | Event schemas and gRPC contracts checked in CI; consumer-driven tests where valuable. |
| Concurrency | The R1–R11 scenario matrix as automated tests. |
| End to end | Full checkout, refund, cancellation, and check-in flows on Compose and kind. |
| Load (k6) | Ticket-sale spike: many concurrent buyers against limited inventory; feed and search under read load; webhook bursts. Scenario sizes fit the test machine; the key assertion is that invariants hold. |
| Chaos / failure injection | Kill pods mid-saga; restart or pause RabbitMQ; restart Postgres; flush Redis; delay webhooks; confirm no lost payments, no oversell, and automatic recovery. |

---

## 15. Delivery stages

| Stage | Deliverable | Exit criteria |
|---|---|---|
| **S0: Walking skeleton** | Monorepo, shared libs (config, logging, auth, outbox/inbox), Compose, CI, one trivial service end to end. | CI green; one request traced across two services. |
| **S1: Core + ticketing (free flow)** | `core` and `ticketing` with events, ticket types, free RSVP, QR signing, check-in. | Concurrency tests R1, R6 pass; a real event can run (product M1). |
| **S2: Payments** | `payment` service, fake provider, saga, webhooks, outbox/inbox, refunds, reconciliation. | R2–R5, R8, R10 pass; paid flow works against the simulator, then a verified real provider. |
| **S3: Notifications** | `notification` service, templates, channel(s), retries, DLQ. | Tickets delivered asynchronously; killing the service never affects checkout. |
| **S4: Discovery** | `discovery` service, ranker v1, interaction ingest, caches, A/B assignment. | Feed served within cache design; holdout works; R11 passes. |
| **S5: Kubernetes and observability** | Kustomize manifests, probes, HPA, NetworkPolicies, dashboards, alerts. | Full system runs on kind; dashboards show a checkout end to end. |
| **S6: Resilience and evidence** | k6 load tests, chaos tests, runbooks, ADRs, README with diagrams and recorded results. | Load and chaos reports published in the repo. |

**Cut order if time runs short** (protect correctness first): drop KEDA and GitOps, then move `discovery` back into `core` as a module, then drop gRPC in favor of REST internally. Never cut the concurrency tests, outbox/inbox, or webhook verification.

---

## 16. Portfolio and CV deliverables

What a reviewer should be able to verify in the repository:
- **README** with the architecture diagram, service responsibilities, and a one-command local run.
- **ADRs** (`/docs/adr`) for every major decision, including this document's ADR-001 to ADR-005 and the alternatives rejected.
- **Concurrency proof:** the oversell test and its results (for example, "N concurrent buyers, K tickets, exactly K sold, run on <hardware>").
- **Failure demo:** a short recording or script showing a pod killed mid-checkout with no lost payment or duplicate ticket.
- **Dashboards:** screenshots of checkout, queue, and payment health during a load test.
- **Runbooks** and a short "what I would change at larger scale" section.

Honesty rule: describe only what you measured. Avoid claims such as "handles millions of users" unless a test supports it; "guarantees no overselling under concurrent load, verified by tests" is stronger and true.

**Example CV bullets (adjust to what you actually build and measure):**
- Designed and built an event ticketing backend as five Go microservices with database-per-service, RabbitMQ messaging, and a transactional-outbox/inbox pattern for reliable delivery.
- Implemented an orchestrated checkout saga with idempotent payment webhook handling, automated reconciliation, and compensation flows; verified no overselling under concurrent load with k6 and automated race-condition tests.
- Containerized with Docker and deployed on Kubernetes (probes, HPA, NetworkPolicies, Kustomize overlays); added Prometheus/Grafana/OpenTelemetry observability and CI/CD with image scanning.

---

## 17. Risks and open decisions

| Risk or decision | Notes |
|---|---|
| Microservice overhead slows product validation | Staged delivery; five-service cap; cut order in section 15; Compose for daily work. |
| Payment provider not finalized | Adapter interface plus simulator; verify provider eligibility, fees, settlement, and refunds before S2 completes. |
| Kubernetes hosting cost | kind/k3d locally; optional single-node k3s; managed cluster only if budget allows. |
| Team capacity | Define owners per service; shared libraries reduce duplication; reduce scope before reducing correctness. |
| Operating stateful systems on Kubernetes | Document the trade-off; prefer managed Postgres/Redis in a real production setting. |
| Offline check-in reliability in browsers | Test on the low-end Android devices staff will use; a native scanner is the fallback. |

**Open decisions**
1. Payment provider (blocked on Phase 0 verification).
2. Optional Telegram bot channel alongside email (SMS dropped).
3. REST vs gRPC internally, if the cut order is triggered.
4. Hosting target for the optional live demo.
5. Exact SLO targets (set after baseline load tests).
