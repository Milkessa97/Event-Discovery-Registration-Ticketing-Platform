# AGENTS.md: Event Platform (AI assistant guide)

> **Current phase:** P1 (core and ticketing — free flow)
> The owner updates this line when a phase is finished. Work only on the current phase unless told otherwise.

## Guardrails (read before every task)

You are expected to be fast and literal. **When unsure, stop and ask. Do not guess, and do not make design decisions on your own.**

**Stop and ask first if the task would:**
- change anything in `contracts/` or `gen/`;
- add or upgrade a dependency, service, queue, table, or index;
- touch payment, refund, ticket-issuing, inventory, or check-in code;
- change a database constraint, a state machine, or an event schema;
- need changes outside the files listed in the task, or more than about five files;
- belong to a later phase than the current one;
- conflict with another rule in this file.

**Task protocol**
1. Read this file and the task. Restate the goal in two sentences.
2. Post a plan: files, steps, tests, risks. **Stop and wait for "approved".**
3. Make only the approved change. No drive-by refactors, renames, formatting changes, or cleanup.
4. Run `make check` and paste the real output. If you did not run something, write "not run". Never write "tests pass" without the output that shows it.
5. Report: files changed, commands run with output, what is left, and anything you were unsure about.

**Never do these** (full list in section 9)

| Wrong | Right |
|---|---|
| `Price float64` | `AmountMinor int64` plus `Currency string` |
| `tx.Commit(); broker.Publish(evt)` | Write the event to the outbox in the same transaction; the relay publishes it |
| Issue a ticket when the browser returns from the payment page | Issue it only after `payment.succeeded` (verified server-side) |
| `import ".../services/payment/internal/..."` | Call its gRPC contract or consume its events |
| Edit a test, contract, or constraint so something passes | Fix the code. If you believe the test is wrong, stop and ask |

**Dependencies:** use only packages listed in `docs/dependencies.md`. To suggest another, first verify it exists and is maintained, then propose it with a reason and wait for approval. Pin exact versions. Never invent function or package names; if you are not sure an API exists, read its source or documentation, or ask.

**Proof means command output.** Do not say something works, passes, or is fixed unless you pasted the output that shows it.

**Keep tasks small.** One concern per task. If the task grows while you work, stop and propose a split.

For task wording, the owner uses `docs/task-template.md`.

## 1. What this project is

An event registration, ticketing, and discovery platform for Ethiopia, starting with campus and club programs (bootcamps, hackathons, contests). It has two goals:

1. **Product:** organizers run registration, selection, check-in, certificates, and (later) paid tickets; attendees discover events and build a verified attendance history.
2. **Engineering showcase (CV project):** correct payments, no overselling, reliable messaging, caching, observability, Docker and Kubernetes.

The owner is a student developer learning backend and distributed systems. **Every line you write must be something the owner can understand and explain in an interview.** Prefer clear code over clever code, and briefly explain the *why* of any non-obvious decision.

Reference documents (read them when a task touches their area, do not paste them into context by default):
- `docs/PRD.md`: product requirements (requirement IDs such as EVT-1, REG-3, TKT-6).
- `docs/PRD-engineering.md`: architecture, saga, concurrency matrix (R1–R11), infrastructure.
- `docs/adr/`: decision records. Add one for every significant decision.
- `contracts/`: OpenAPI, protobuf, and event schemas. They are the source of truth; update them before writing code.

## 2. How to work

The task protocol is in the Guardrails section at the top. In addition:

1. **Tests ship with code.** No feature is done without tests. Concurrency-sensitive code requires concurrency tests (section 7).
2. **Stay in scope.** Do not add services, features, or dependencies that are not in the current phase. If something seems missing, ask.
3. **Ask when ambiguous.** Especially for the open decisions in section 10. Never guess a payment provider, fee, or channel.
4. **Flag unverified assumptions** out loud instead of building on them.

## 3. Non-negotiable engineering rules

**Data and correctness**
- Each service owns its database. **No cross-service table access or joins.** Share data via APIs or events, and keep small local read models where needed.
- Invariants are enforced **in the database** (constraints, atomic updates), not only in application code.
- **Money:** integers in minor units plus a currency code. Never floats.
- Financial records are **append-only**; fix mistakes with reversal entries.
- **Never call an external service while holding a database transaction open.**
- Prefer DB constraints and atomic statements to distributed locks. Redis is never the source of truth.

**Messaging**
- Delivery is **at-least-once**. Every consumer must be idempotent (inbox table with unique message ID checked inside the handler's transaction).
- State change and outgoing event are written in **one transaction** (transactional outbox). Never publish directly after a commit.
- Every event uses the standard envelope (id, type, source, time, subject, schema_version, correlation_id, data). Only additive changes within a schema version.
- Retries use exponential backoff with jitter (TTL retry queues), a max delivery count, then a dead-letter exchange and a DLQ queue.
- RabbitMQ topology: one durable topic exchange named `events`; the routing key is the event type; each consuming service owns its own durable queues.
- Publish with publisher confirms and persistent messages; mark outbox rows sent only after confirmation.
- Consume with manual acknowledgements, sent only after the handler's transaction commits; set a bounded prefetch.
- Business code never uses the RabbitMQ client directly; publishing and consuming go through the interface in `/libs/events` so the broker can be swapped later.
- Secrets (login codes, invitation tokens) and contact details never travel through RabbitMQ events; `core` sends secret-bearing emails directly through the shared mailer (`net/smtp`), while `notification` consumes events and looks up contacts over internal gRPC.

**Payments**
- **Never issue a ticket from a browser redirect.** Tickets are issued only after server-side payment verification and webhook signature validation.
- Webhook handlers are idempotent, store the raw payload, and confirm status with the provider API.
- Payment state only moves forward through a defined state machine; illegal transitions are rejected and logged.
- Provider access goes through an adapter interface. A fake provider simulator exists for tests.

**Security and privacy**
- Authorization is **organization-scoped** and enforced server-side on every request.
- No secrets in code, images, or the repo. Use environment variables and `.env.example`.
- No PII, tokens, OTPs, or payment secrets in logs.
- Collect the minimum data needed. Some programs involve participants under 18; do not add data collection beyond the spec without asking.
- QR payloads are signed (Ed25519) so authenticity can be checked offline.

**Operations**
- Every service has `/healthz` (liveness) and `/readyz` (readiness, checks dependencies).
- Structured JSON logs with a `correlation_id` propagated through HTTP, gRPC, and event envelopes.
- Timeouts on every outbound call; retries only on safe operations; circuit breaker around the payment provider.
- Graceful shutdown: handle SIGTERM, drain in-flight work, ack or nack messages safely.
- Migrations are versioned per service and backward compatible (expand, migrate, contract).

**API and gateway**
- Contract first: write or update the file in `contracts/` before the code, then run `make gen`.
- Version only in the transport layer (`/v1`, protobuf package `<service>.v1`, event `schema_version`), never in domain or app code. Additive changes stay in the same version; a breaking change adds `/v2` beside `/v1`.
- One error shape (`type`, `title`, `status`, `detail`, `correlation_id`); `Idempotency-Key` on order, payment, and refund creation; money as `amount_minor` plus `currency`; times in ISO-8601 UTC; cursor pagination; `X-Correlation-Id` accepted and returned.
- The gateway (NGINX in Docker Compose, Gateway API in Kubernetes) only does TLS, routing, coarse rate limits, and header forwarding. Every service still validates the JWT and checks organization-scoped permissions itself. Internal gRPC endpoints are never exposed through it.
- The only webhooks are provider-to-`payment` callbacks: verify the signature over the raw body, store the payload, respond 200 fast, process asynchronously, deduplicate by provider event ID, and confirm with the provider API. Services never call each other with webhooks; they use gRPC or events.
- Do not install the community Ingress NGINX controller; it was retired in March 2026.

## 4. Default tech stack

Confirm with the owner before deviating.

| Area | Choice |
|---|---|
| Backend services (`core`, `ticketing`, `payment`, `notification`, `discovery`) | Go, Gin, sqlc, golang-migrate, zerolog (or slog), testcontainers-go |
| Database | PostgreSQL (one logical DB per service) |
| Messaging | RabbitMQ (topic exchange, durable queues, manual acks, publisher confirms) |
| Cache and rate limits | Redis |
| Internal calls | gRPC (protobuf); external API is REST with OpenAPI |
| Gateway | NGINX in Docker Compose; Gateway API (`Gateway`, `HTTPRoute`) in Kubernetes |
| Frontend | Next.js, TypeScript, mobile-first web/PWA |
| Local dev | Docker Compose |
| Orchestration (later) | Kubernetes via Kustomize; kind or k3d locally |
| CI | GitHub Actions |
| Observability | Prometheus, Grafana, OpenTelemetry |

## 5. Repository layout

```
event-platform/
├── AGENTS.md                  # this file (always at the root)
├── README.md                  # for humans; written later
├── Makefile                   # up, down, gen, test, migrate, seed, lint
├── go.mod                     # one Go module for all Go code
├── .github/workflows/
├── docs/{PRD.md, PRD-engineering.md, adr/, runbooks/}
├── contracts/                 # source of truth for API and event contracts
│   ├── openapi/<service>/v1.yaml
│   ├── proto/<service>/v1/*.proto
│   └── events/<type>.v1.json
├── gen/                       # code generated from contracts; committed
├── services/{core,ticketing,payment,notification,discovery}/   # Go
├── libs/                      # shared technical Go libs
├── web/                       # Next.js client
├── deploy/{compose/,k8s/{base,overlays}/}   # compose includes nginx/nginx.conf
├── tests/{e2e,load,chaos}/
└── tools/                     # DLQ replay, seed scripts
```

Each Go service uses clean architecture and has two entry points:

```
services/<service>/
├── cmd/api/main.go            # HTTP and gRPC server
├── cmd/worker/main.go         # consumers, outbox relay, sweepers
├── internal/
│   ├── domain/                # entities, rules, state machines (no framework imports)
│   ├── app/                   # use cases and the ports (interfaces) they need
│   ├── adapters/{http/v1, grpc/v1, postgres, messaging, <clients>}/
│   └── platform/              # config, wiring, logging, health
├── migrations/  queries/  sqlc.yaml  Dockerfile  README.md
```

**Dependency rules (enforced by an import-boundary lint in CI):**
1. Services import `libs/` and `gen/`, never another service.
2. Inside a service, dependencies point inward: `adapters` to `app` to `domain`. Domain and app never import frameworks, database drivers, or the RabbitMQ client.
3. Services talk to each other only through contracts (gRPC, REST, events). Do not share domain models; generate clients from contracts and map to local types.
4. Define interfaces where they are used (in `app`) and keep them small. Put transactions behind a port (for example `RunInTx`) so a use case can save state and the outbox event atomically.
5. Never reuse HTTP request types as domain types, or domain types as database rows.
6. Build images from the repo root (`docker build -f services/<service>/Dockerfile .`).

Keep `libs/` technical and small (config, logging, httpx, authn, idempotency, events, outbox, inbox, observability, testkit). No business logic in `libs/`, no catch-all `common` package, extract code there only when two or three services need it, and libs never import services.

## 6. Phases

Each phase lists **goal**, **build**, **watch out for**, and **done when**. Do not start the next phase until the owner confirms the current one is done. After Phase 0 product research, the owner may reorder P2 and P3.

### P0: Walking skeleton
**Goal:** a working repo, tooling, and one request traced across two services.
**Build:** monorepo layout; Docker Compose with Postgres, Redis, RabbitMQ (management UI on); a small RabbitMQ spike (publisher, consumer, forced failure, retry, dead-letter queue) before writing the shared events lib; shared libs (config, logging, health, auth middleware stub); migration tooling; Makefile (`up`, `down`, `test`, `migrate`, `seed`, and a single `check` target that runs lint, the import-boundary rule, tests, contract validation, and the generated-code diff check); CI (lint, test, build, generated-code freshness, import-boundary lint); `contracts/` skeleton with `make gen`; NGINX gateway container routing to the services.
**Watch out for:** over-engineering shared libs; unpinned versions; missing `/healthz` and `/readyz`; secrets in files; correlation ID not propagated.
**Done when:** `make up` starts everything; CI is green; one request passes through the NGINX gateway and two services and shows the same `correlation_id` in both logs; the RabbitMQ spike shows a failed message retried and then landing in a dead-letter queue.

### P1: Core and ticketing (free flow)
**Goal:** a real event can be created, registered for, ticketed, and checked in.
**Build:**
- `core`: auth (6-digit email login codes and Google; Mailpit/fake mailer in dev), users, organizations (auto-created on first event), memberships (`owner`, `staff`, `checkin`) and email invitations, follows, events with lifecycle states (`draft -> published -> closed -> completed`, or `cancelled`), custom slugs, categories and tags, post-publish admin takedown, outbox events.
- `ticketing`: ticket types, registration questions, registration modes (open, approval), approval queue, free registration, inventory holds, tickets with signed QR, check-in (single, batch, offline manifest), attendee list and CSV export, local read model of events.
- Minimal `web` UI for exactly four things: create event, register, view ticket QR, scan and check in. Everything else can be API docs or simple admin pages.

**Watch out for:**
- Overselling (R1) and double check-in (R6, R7).
- The lifecycle state machine: reject invalid transitions.
- Organization-scoped authorization on every endpoint.
- Capacity counts confirmed registrations only.
- One active registration per user per event.
- Offline check-in must be tested on a low-end Android phone, not just a desktop browser.

**Done when:** concurrency tests R1 and R6 pass; a small real event can run end to end; an offline scan syncs correctly after reconnect.

### P2: Payments (with a simulator)
**Goal:** paid tickets that are correct under failure.
**Build:** `payment` service, provider adapter interface, fake provider (delayed, duplicated, out-of-order webhooks), checkout saga orchestrated by `ticketing`, webhook endpoint, payment state machine, outbox and inbox used end to end, refunds, hold-expiry sweeper, daily reconciliation job, manual payout records, all-in price display, promo codes and early-bird tiers if time allows, payment screen in the UI.
**Watch out for:** R2–R5, R8–R10; redirect-only success; payment arriving after hold expiry (re-reserve if possible, otherwise refund automatically); webhooks arriving out of order; floats in money math; provider-specific assumptions leaking into core logic.
**Done when:** the paid flow works against the simulator; replaying one webhook 50 times causes one state change; killing `ticketing` mid-saga loses no payment and issues no duplicate ticket.

### P3: Programs, attendance, and trust
**Goal:** the features most likely to differentiate the product for campus programs.
**Build:** multi-session events, per-session check-in with attendance percentage, certificates with public verification page, "My attendance" page (private by default), waitlist with auto-promotion, basic applicant selection tools (sort, filter, tag, shortlist), verified reviews (check-in required), organizer responses, reporting and admin queues.
**Watch out for:** certificate verification must expose only name, event, organization, and date; attendance data visibility (organizers see only what the user consented to); waitlist promotion races (two seats freed at once, claim windows); reviews must never be removable just because an organizer disputes them.
**Done when:** a multi-session program issues correct certificates; concurrent waitlist promotion never double-promotes.

### P4: Notifications
**Goal:** reliable asynchronous delivery that never blocks checkout.
**Build:** `notification` service consuming events; channel(s) per the owner's decision (email baseline plus optional Telegram bot and web push); templates ready for multiple languages; user preferences and unsubscribe; reminders; retries with backoff; DLQ and replay tool; wire up waitlist promotion and ticket delivery.
**Watch out for:** duplicate sends on redelivery (dedupe per user, template, and subject); provider rate limits; PII in logs; never calling notification code from the checkout path.
**Done when:** tickets arrive asynchronously; stopping the service does not affect checkout; DLQ messages can be replayed.

### P5: Discovery
**Goal:** preference-based feed that can be measured against a plain chronological feed.
**Build:** `discovery` service (Go); local read model of published events; rules-based ranker v1 with reason labels; search via Postgres full-text and trigram; interaction-event ingest with batched writes; A/B holdout; caches with singleflight and jittered TTLs.
**Watch out for:** every impression must log `ranker_version` and `variant`; popularity must be capped so it cannot dominate; cold start for new users and new events; the feed must still work if Redis is flushed; no ML yet.
**Done when:** the ranked and chronological variants can be compared on save and RSVP rate; cold-cache load does not overwhelm the database (R11).

### P6: Kubernetes and observability
**Goal:** the system runs on Kubernetes with dashboards.
**Build:** Kustomize manifests (base plus dev overlay); Deployments, Services, ConfigMaps, Secrets, probes, resource requests and limits, HPA, PodDisruptionBudgets, NetworkPolicies, Gateway API routes (`Gateway` and `HTTPRoute`; never the retired Ingress NGINX); migration Jobs; CronJobs (reconciliation, sweepers); Prometheus metrics, Grafana dashboards, OpenTelemetry traces, alerts.
**Watch out for:** stateful dependencies on Kubernetes are a trade-off, so document it in an ADR; secrets never in manifests; probes that check dependencies too aggressively and cause restarts.
**Done when:** the full system runs on kind or k3d; a dashboard shows a checkout end to end.

### P7: Resilience and evidence
**Goal:** proof, not claims.
**Build:** k6 load tests (ticket sale spike, feed and search, webhook bursts); chaos tests (kill pods mid-saga, restart or pause RabbitMQ, restart Postgres, flush Redis, delay webhooks); runbooks; ADR cleanup; README with architecture diagram and recorded results.
**Watch out for:** describing only what was measured; scenario sizes should fit the test machine, because the key assertion is that invariants hold.
**Done when:** results and recordings are in the repo and the README links to them.

**Cut order if time runs short** (protect correctness first): drop KEDA and GitOps, then merge `discovery` back into `core` as a module, then use REST instead of gRPC internally. Never cut the concurrency tests, outbox and inbox, or webhook verification.

## 7. Race conditions and required tests

These are mandatory automated tests, run against a real Postgres (testcontainers), not mocks.

| ID | Scenario | Mechanism |
|---|---|---|
| R1 | Many buyers, few tickets | Atomic conditional update (`sold + held + n <= capacity`) plus CHECK constraint |
| R2 | Double submit or client retry | `Idempotency-Key` with unique constraint |
| R3 | Duplicate webhooks | Unique provider event ID; idempotent processing |
| R4 | Out-of-order webhooks | Monotonic state machine |
| R5 | Hold expiry vs. payment | Row lock on the order; re-reserve or refund rule |
| R6 | Two scanners, same ticket | `UPDATE ... WHERE checked_in_at IS NULL RETURNING` |
| R7 | Offline devices sync conflicts | Earliest valid timestamp wins; conflicts recorded |
| R8 | Refund vs. check-in or second refund | Row lock; state machine; unique refund per order item |
| R9 | Multiple sweeper replicas | `FOR UPDATE SKIP LOCKED` |
| R10 | Message redelivery | Inbox with unique message ID |
| R11 | Cache stampede | Singleflight, TTL jitter, stale-while-revalidate |

## 8. Services: purpose and focus

### `core` (Go)
**Main point:** the source of truth for who people are and which events exist.
**Owns:** users, auth (email login codes, Google), organizations, memberships, invitations, follows, events, lifecycle, categories, public profiles.
**Focus:** organization-scoped authorization, the event lifecycle state machine, JWT and JWKS issuance, sending secret-bearing emails (login codes, invitations) via the shared mailer, clean `event.*` and `organization.*` events through the outbox.
**Does not:** handle tickets or money, or publish secrets/contact details to RabbitMQ.

### `ticketing` (Go)
**Main point:** correctness of seats, registrations, tickets, and check-in.
**Owns:** ticket types, registration questions and answers, holds, orders, tickets, check-ins, refunds (business side), waitlist, certificates, verified reviews (P3).
**Focus:** atomic inventory, the checkout saga, signed QR and offline check-in, idempotent handling of `payment.*` events.
**Does not:** talk to the payment provider directly or send notifications.

### `payment` (Go)
**Main point:** money integrity and isolation of the provider.
**Owns:** payments, webhook events, fees, payables, payouts, provider refunds, reconciliation.
**Focus:** adapter pattern, payment state machine, webhook verification, idempotency, append-only records, daily reconciliation.
**Does not:** contain ticket or event logic.

### `notification` (Go)
**Main point:** reliable, asynchronous delivery of messages.
**Owns:** preferences, templates, notifications, delivery attempts.
**Focus:** idempotent sends, retries with backoff, DLQ, rate limits, unsubscribe handling.
**Does not:** make business decisions or sit on the checkout path.

### `discovery` (Go)
**Main point:** relevant, fast, read-heavy event discovery.
**Owns:** event read model, interests, saves, dismissals, interaction events, ranking.
**Focus:** transparent rules-based ranker, reason labels, A/B variant logging, caching, search.
**Does not:** handle purchases or registrations.

### `web` (Next.js)
**Main point:** a thin, mobile-first client for the API.
**Focus:** contract-first (generate types from OpenAPI), works on slow connections, event pages render well as shared links (Open Graph), offline-capable scanner. No design polish until after the pilot.

## 9. Anti-patterns (do not do these)

- Adding a sixth service or splitting services without an ADR and the owner's approval.
- Shared database tables between services.
- Using Redis locks to guarantee correctness.
- Trusting a redirect or client-side state as proof of payment.
- Floats for money, or editing financial records in place.
- Mocking the database in concurrency tests.
- Publishing events outside the transactional outbox.
- Logging secrets or personal data.
- Writing big untested features, or tests that only assert the happy path.
- Adding "nice to have" features not listed in the current phase.
- Importing one service's code from another service.
- Putting business logic in the gateway or in `libs/`.
- Using webhooks between our own services, or exposing internal gRPC endpoints through the gateway.
- Reusing HTTP request types as domain types, or domain types as database rows.
- Installing the retired community Ingress NGINX controller.

## 10. Open decisions (ask, do not assume)

1. Payment provider (blocked on eligibility verification; build against the adapter and simulator).
2. Messaging channel: Telegram bot (optional alongside email).
3. Launch languages beyond English.
4. Platform fee and who pays it.
5. Exact SLO targets (set after baseline load tests).
6. Phase order between P2 and P3 after product research.

## 11. Definition of done (every task)

- [ ] `make check` passes and its real output is pasted in the report; CI passes.
- [ ] Unit and integration tests added; concurrency tests where relevant.
- [ ] Migrations are backward compatible and reversible where possible.
- [ ] Logs are structured, with `correlation_id`; no sensitive data.
- [ ] Contracts in `contracts/` updated first, and `make gen` produces no diff.
- [ ] ADR added for any significant decision.
- [ ] README or runbook updated if behavior or operations changed.
- [ ] End-of-task summary posted (what, how to run, how tested, what is left, trade-offs).
