# P1 build guide and progress tracker

**Status:** Draft v0.1
**Date:** 16 December 2026
**Goal of P1:** a working end-to-end free-event platform (`core`, `ticketing`, gateway routing, and the minimal 4-screen `web/` PWA) where an organizer can create and publish an event, attendees can register (open or approval mode) and receive an Ed25519-signed ticket QR, and staff can check people in online or offline—without overselling (`R1`) or double check-in (`R6`, `R7`).
**Follows:** `AGENTS.md` (P1 section), `docs/PRD.md`, `docs/PRD-engineering.md`, `docs/API-CONTRACT-DRAFT.md`, `docs/schema-p0.md`, `docs/dependencies.md`, `docs/task-template.md`, `docs/GROWTH_RETENTION_ROADMAP.md` (read for future-proofing hooks only; G1–G4 are not built in P1).

**How to use this file:** work top to bottom, one step at a time. Give each step to the assistant as a task using `docs/task-template.md` (restate goal, plan first, wait for `"approved"`). Tick the boxes yourself only after you have checked real command output (`make check`, tests, or logs).

**Status legend:** Not started, In progress, Done, Blocked. **Effort:** S small, M medium, L large (relative sizes, not time estimates).

---

## 1. Progress tracker

| # | Step | Effort | Status | Notes |
|---|---|---|---|---|
| P1.0 | Foundations, doc sync, schema design & P0 cleanup | M | Done | `P1.0a` (docs/schema/ADRs) & `P1.0b` (`sqlc`, UUIDv7, Mailpit, `libs/{idempotency,ratelimit}`) complete |
| P1.1 | `core`: auth, email login codes, Google sign-in & JWKS | L | Done | `0002_auth`, OpenAPI + `user.{created,updated}` events, EdDSA JWT/JWKS, Mailpit SMTP, `libs/authn` |
| P1.2 | `core`: organizations, memberships, invitations & follows | M | Done | `0003_organizations`, 5 event contracts, org-scoped RBAC, last-owner + invite concurrency tests |
| P1.3 | `core`: events, lifecycle, categories, uploads, admin & retire `skeleton` | L | Not started | Lifecycle state machine, outbox `event.*`, presign, post-publish unpublish, `make seed` |
| P1.4 | `ticketing`: read models, ticket types & registration questions | M | Not started | Idempotent inbox (`R10`), `ticket_types` capacity CHECK, availability buckets |
| P1.5 | `ticketing`: registrations, holds, approvals, free tickets & CSV | L | Not started | Open + approval modes, `Idempotency-Key` (`R2`), `R1` concurrency test, CSV export |
| P1.6 | `ticketing`: Ed25519 signed QR & online/offline check-in | L | Not started | Offline manifest, single/batch/manual check-in, `R6` & `R7` concurrency tests |
| P1.7 | Gateway routing & shared-IP / Redis rate limits | M | Not started | `nginx.conf` `/v1/...` routing, resolve `TODO(P1)` CGNAT limit, `libs/ratelimit` |
| P1.8 | Minimal 4-screen `web/` Next.js PWA | L | Not started | Sign-in/create event, register, view ticket QR, offline-capable QR scanner |
| P1.9 | P1 exit review, low-end Android offline test & ADRs | M | Not started | Real event dry run, Android offline scan + sync, P1 ADRs, verify CI |

**P1 exit criteria** (from `AGENTS.md` + `PRD-engineering.md`):
- [ ] All mandatory P1 concurrency tests pass against real Postgres (`testcontainers-go`): `R1` (no overselling), `R2` (idempotent submit), `R6` (atomic double-scan guard), `R7` (offline conflict resolution), `R10` (idempotent inbox delivery).
- [ ] Cross-organization authorization tests pass (`owner`, `staff`, `checkin`, outsider -> `403`).
- [ ] Temporary P0 `skeleton` contracts and ping routes are removed, and `make check` runs real contract + codegen + `web/` checks cleanly.
- [ ] Minimal 4-screen `web/` PWA works end to end (create/publish event -> register -> view QR -> scan & check in).
- [ ] Offline check-in (manifest download, offline Ed25519 QR verification, queued scan sync on reconnect) is tested on a **real low-end Android phone**, not only a desktop browser.
- [ ] A small real event runs end to end, CI is green on GitHub Actions, and P1 ADRs are written in `docs/adr/`.

**Progress log** (add a line when you finish or get blocked):

| Date | Step | What happened |
|---|---|---|
| 2026-12-16 | P1.0a | Synced `AGENTS.md`/`PRD.md`/`PRD-engineering.md` (§15), wrote `docs/schema-p1.md`, updated `docs/dependencies.md`, added ADRs `0013`–`0017`. |
| 2026-12-17 | P1.0b | Installed `sqlc v1.31.1`, wired `sqlc` into `Makefile`/CI, added Mailpit to Compose, switched UUIDv4 helpers to `uuid.NewV7()`, built & tested `libs/idempotency` and `libs/ratelimit`. |
| 2026-12-17 | P1.1 | Added `0002_auth`, `core` OpenAPI + `user.{created,updated}` event contracts, `libs/authn`, SMTP mailer, EdDSA JWT/JWKS, Google OIDC, refresh rotation, and Postgres concurrency tests. |
| 2026-12-17 | P1.2 | Added `0003_organizations`, org/member/invitation/follow contracts & events, ETag/Vary org page, org-scoped RBAC, last-owner & invite concurrency tests. |

---

## 2. Before you start (Lessons from P0 + prerequisites)

P0 surfaced several practical rules that apply to every P1 step:

### 2.1 Vertical-slice build order inside every step

P1 covers ~59 endpoints (`core`: 37, `ticketing`: 22) and 17 RabbitMQ events across the two services. To keep SQL, contracts, generated types, and handlers from drifting, build each step (`P1.1`–`P1.6`) in this order:

1. **Migration:** write `services/<svc>/migrations/NNNN_...up.sql` and `.down.sql`; verify `up -> down -> up` as `<svc>_svc`.
2. **Queries & `sqlc`:** write SQL in `services/<svc>/queries/*.sql` and regenerate Postgres adapter code (`make gen` / `sqlc generate`).
3. **Contracts:** update `contracts/openapi/<svc>/v1.yaml` and/or `contracts/events/*.v1.json`; run `make gen` and verify `make validate-contracts`.
4. **Domain & App:** write entities, state machines, use cases, and ports in `internal/domain/` and `internal/app/` (no frameworks/drivers allowed by `.golangci.yml` `depguard`).
5. **Adapters & Wiring:** implement HTTP/worker/outbox/inbox adapters in `internal/adapters/` and wire them in `internal/platform/`.
6. **Tests & Gate:** write unit tests, authorization (`403`) tests, and real-Postgres (`testcontainers-go`) concurrency/constraint tests; run `make check` and paste real output.

### 2.2 Required vs deferrable (`*`) P1 endpoints

`docs/API-CONTRACT-DRAFT.md` section 10 marks optional polish endpoints with `*`. Keep those optional or skip them if time runs short so the free-event critical path ships cleanly:

- **Deferrable in `core` P1:** `PATCH /v1/organizations/{id}/members/{userId}` (change role), `POST /v1/organizations/{id}/invitations/{invitationId}/resend` (users can revoke & re-invite).
- **Mandatory in P1:** everything on the sign-in, org/team invite, event create/publish, register/approve, ticket QR, and online/offline check-in paths, plus the baseline post-publish admin takedown endpoints (`GET /v1/admin/events`, `POST /v1/admin/events/{id}/unpublish`).

### 2.3 Tooling & Windows prerequisites

- **Postgres port conflict:** keep `DB_PORT=5433` in local `.env` if host Windows already runs Postgres on `5432` (used in `tools/migrate.sh` and Docker Compose).
- **Tight Docker Desktop memory (e.g. 2 GB VM):** build Compose services sequentially or with a single worker (`docker compose build --parallel` off / `-p 1` style) if parallel builds trigger OOM exits.
- **Line endings & Git Bash:** keep LF (`\n`) on all `.sh` files (`.gitattributes` or editor setting); `Makefile` already invokes `"C:/Program Files/Git/bin/bash.exe"` on Windows.
- **Keep `docs/GROWTH_RETENTION_ROADMAP.md` scoped out:** read section 3 below for lightweight design hooks, but do **not** implement G1–G4 features (share posters, referrals, weekly digests, friends going, personalization) during P1.

---

## 3. Future-proofing hooks for Growth & Retention (G1–G4) without changing P1 scope

`docs/GROWTH_RETENTION_ROADMAP.md` adds G1–G4 **after** P1 ships and runs a real event. Respect `AGENTS.md` ("Stay in scope") by **not** building G1–G4 tables, workers, or UI in P1—instead, make these small, clean P1 choices so G1–G4 plug in without schema rewrites or breaking contract changes later:

| Future phase | Why it depends on P1 | Zero-bloat P1 design habit |
|---|---|---|
| **G1** (Open Graph previews, share kit, `"I'm going"` share prompt, attribution) | Telegram previews and shared links hit public `/events/{slug}` and `/orgs/{slug}` first | 1. Render public event & org pages with Next.js SSR metadata slots (`title`, `description`, `cover_image`, `starts_at`, `city`, `price_summary`) ready for Open Graph tags.<br>2. Keep `EventSummary` URL slugs canonical and unique.<br>3. Include additive metadata fields (`slug`, `title`, `starts_at`, `city`, `is_free`) in `core`'s `event.published` outbox payload so a future G1 share-image worker needs zero extra DB reads.<br>4. Keep the post-registration success state cleanly isolated in `web/` so an `"I'm going"` share modal can drop in later. |
| **G2** (Follow org/category, save/remind, referral rewards) | Fan-out notifications and referral counting subscribe to P1 lifecycle events and registration questions | 1. P1 already builds `organization_follows` (`follow.created`, `follow.deleted`), `registration.confirmed`, `registration.cancelled`, and `ticket.checked_in`—emit clean, accurate `registration.cancelled` events so future referral counts can subtract cancellations reliably.<br>2. Keep P1 `registration_questions` working on `approval` mode (G2 explicitly relies on custom questions rather than adding forced-share features).<br>3. Put `core`'s secret-bearing mailer behind a narrow interface so adding unsubscribe/channel prefs in P4/G2 stays cleanly separated in `notification`. |
| **G3** (Weekly digest, SEO city/category pages) | City/category pages and cache invalidation query published events by city & category | 1. Store normalized `city` and structured `categories`/`tags` (slugs, not free-form blobs) on `core` events.<br>2. Emit `event.published`, `event.updated`, and `event.cancelled` consistently so future G3 cache invalidation works out of the box. |
| **G4** (For-you feed, Friends going, Event passport, Post-event media, Telegram) | Passport and "friends going" rely on verified check-ins and strict privacy defaults | 1. Treat attendee lists as organizer-only (`staff`/`checkin`) and never expose public attendee identities on event GETs by default.<br>2. Follow the roadmap's **"hide what is empty"** rule in `web/` components so future social/passport blocks never leave empty shells when zero items exist. |

---

## 4. Step by step

### P1.0 Foundations, doc sync, schema design & P0 cleanup (M)

**Goal:** align documentation with `API-CONTRACT-DRAFT.md` v0.2, lock the P1 schemas and open libraries, install `sqlc`, and finish P0 cleanup items before writing P1 business logic.

- [ ] **Doc sync (from `API-CONTRACT-DRAFT.md` §15):** update `PRD.md`, `PRD-engineering.md`, and `AGENTS.md` to reflect:
  - `pending_review` removed from event lifecycle (free events publish immediately; post-publish admin review & unpublish; paid tickets require verified org in P2).
  - Email 6-digit `/v1/auth/login-codes` replacing phone SMS OTP; invitations replacing direct member add; `core` sending secret-bearing emails via a shared mailer (`notification` sends non-secret emails later); `reviews` living in `ticketing`.
- [ ] **Write `docs/schema-p1.md`:** design all P1 tables, PK/FK/CHECK/UNIQUE rules, indexes, and outbox/inbox payload JSON schemas for `core` (`0002`–`0004`) and `ticketing` (`0002`–`0005`). Keep `docs/schema-p0.md` conventions (UUIDv7 PKs, `TIMESTAMPTZ`, explicit constraint names, minor-unit integer money).
- [ ] **Resolve open P1 choices in `docs/dependencies.md` & write upfront ADRs:**
  - JWT/JWKS library (`golang-jwt/jwt` vs `lestrrat-go/jwx` — pin exact version).
  - Email library (`net/smtp` + Mailpit container in Compose for local dev, or approved SMTP/API client — pin exact version).
  - S3-compatible presigned URL strategy for `POST /v1/uploads/presign` (or local dev MinIO/stub — document decision).
  - `sqlc` version + `web/` Next.js, TypeScript, `openapi-typescript`, and UI/CSS choice.
- [ ] **Wire `sqlc`:** create `services/core/sqlc.yaml` and `services/ticketing/sqlc.yaml`, install `sqlc`, and add `sqlc` generation/vetting to `Makefile` (`gen` / `lint`).
- [ ] **Shared helper foundations:**
  - Replace the three temporary `newUUIDv4` helpers (`libs/httpx/httpx.go`, `services/core/internal/app/events.go`, `tests/db/infrastructure_test.go`) with `uuid.NewV7()` (`ADR-0010`).
  - Implement `libs/idempotency` backed by P0's `idempotency_keys` table (claim, payload hash mismatch check, complete & store JSON response, handle concurrent `in_progress` wait/conflict).
  - Add minimal `libs/ratelimit` interface/Redis sliding-window or token-bucket skeleton (used in `P1.1` and `P1.7`).
  - Keep temporary `skeleton` ping working until `P1.3` replaces it.

**Tests:**
- Unit + Postgres integration tests for `libs/idempotency` (concurrent identical keys, mismatched payload -> conflict, completed replay).
- Existing `tests/db/` tests pass with `uuid.NewV7()`.

**Done when:** docs match `API-CONTRACT-DRAFT.md` §15, `docs/schema-p1.md` is reviewed, `sqlc` works locally, `libs/idempotency` passes real-Postgres concurrency tests, and `make check` is green.

**Watch out for:** skipping `docs/schema-p1.md` or dependency approvals and baking undocumented schema assumptions into migrations.

---

### P1.1 `core`: Auth, email login codes, Google sign-in & JWKS (L)

**Goal:** users can sign in with a 6-digit emailed login code or Google ID token, manage sessions with rotating refresh cookies, and `core` exposes internal JWKS keys for all services.

- [ ] **Migration (`core/migrations/0002_auth`):** `users` (id, email, name, city, language, phone nullable, role/is_admin), `auth_identities`, `email_login_codes` (hashed code, expires_at, attempts, consumed_at), `refresh_tokens` (hashed token, family_id/rotated_from, revoked_at, expires_at).
- [ ] **Queries (`sqlc`):** CRUD for users, login code lookup/atomic consume, refresh token rotation/family revocation.
- [ ] **Contracts (`contracts/openapi/core/v1.yaml` + `contracts/events/`):**
  - `POST /v1/auth/login-codes` (always `202` regardless of whether email exists — prevent account enumeration)
  - `POST /v1/auth/login-codes/verify` (sets refresh token cookie + returns short-lived JWT access token)
  - `POST /v1/auth/google` (verify Google ID token via provider verifier interface + fake verifier in tests; link by verified email)
  - `POST /v1/auth/refresh` (rotate refresh token; revoke token family on reuse)
  - `POST /v1/auth/logout`
  - `GET /.well-known/jwks.json` (internal-only JWKS; **must not** be exposed via NGINX)
  - `GET /v1/me`, `PATCH /v1/me`
  - Outbox event contracts: `core.user.created.v1.json`, `core.user.updated.v1.json`
- [ ] **Shared packages:**
  - Mailer adapter in `core` (or `libs/mailer` with a fake/Mailpit dev sink — secrets/OTP codes must **never** go into RabbitMQ or logs).
  - `libs/authn`: JWT validator fetching & caching `core`'s `/.well-known/jwks.json` (plus helper middleware for Gin services).
- [ ] **Domain & App:** enforce max OTP verification attempts, constant-time code hash comparison, CSRF/cookie policy on refresh, and atomic user create + `user.created` outbox insert.

**Tests:**
- Unit & Postgres tests: invalid/expired/exhausted login code; reuse of rotated refresh token revokes token family; `POST /v1/auth/login-codes` returns identical response/shape for unknown emails; Google token link by verified email.
- Log check: ensure login codes, refresh tokens, and PII are never logged.
- Integration test: `libs/authn` verifies JWT issued by `core` against `/.well-known/jwks.json`.

**Done when:** login-code flow works end to end against the local dev mailer/Mailpit, `ticketing` can validate a `core` JWT via `libs/authn`, and `make check` passes.

**Watch out for:** leaking emails, 6-digit codes, or tokens into JSON logs or outbox events (`API-CONTRACT-DRAFT.md` §12 forbids contact details/secrets in events).

---

### P1.2 `core`: Organizations, memberships, invitations & follows (M)

**Goal:** organization accounts, role-based access (`owner`, `staff`, `checkin`), email-based team invitations, and organization follows work with strict server-side org authorization.

- [ ] **Migration (`core/migrations/0003_organizations`):** `organizations` (slug, name, description, logo_url, verified bool default false), `organization_members` (org_id, user_id, role `CHECK (role IN ('owner', 'staff', 'checkin'))`), `organization_invitations` (token_hash, email, role, expires_at, accepted_at, revoked_at), `organization_follows` (user_id, org_id).
- [ ] **Contracts (`contracts/openapi/core/v1.yaml` + `contracts/events/`):**
  - `GET /v1/me/organizations`, `GET /v1/me/following`
  - `GET /v1/organizations/{idOrSlug}` (returns `featured_event`, `upcoming_count`, `follower_count`, `verified`, `my_follow`; `ETag` + `Cache-Control`)
  - `PATCH /v1/organizations/{id}` (`owner`)
  - `GET /v1/organizations/{id}/members` (`owner`), `DELETE /v1/organizations/{id}/members/{userId}` (`owner`, supports `me`, enforces last-owner invariant)
  - Invitations: `POST /v1/organizations/{id}/invitations` (emails invite link via `core` mailer), `GET /v1/organizations/{id}/invitations`, `DELETE .../invitations/{invitationId}`, `GET /v1/invitations/{token}` (`public` preview), `POST /v1/invitations/{token}/accept` (`user` — email must match)
  - Follows: `PUT /v1/organizations/{id}/follow`, `DELETE /v1/organizations/{id}/follow`
  - *(Deferrable `*`: `PATCH .../members/{userId}`, `POST .../invitations/{invitationId}/resend`)*
  - Outbox event contracts: `core.organization.created.v1.json`, `core.organization.updated.v1.json`, `core.organization.member_changed.v1.json`, `core.follow.created.v1.json`, `core.follow.deleted.v1.json`.

**Tests:**
- Cross-org authorization matrix (`401` unauthenticated, `403` non-member or insufficient role, `200` allowed role).
- Concurrency/invariant test: two simultaneous attempts to remove/leave the last two owners cannot leave zero owners; invitation cannot be accepted twice concurrently or by a different email.
- Verify `organization.member_changed` is written atomically in the same transaction as member removal/addition.

**Done when:** invitations, follows, and org-scoped authorization pass all tests and `make check` is green.

**Watch out for:** storing raw invitation tokens in DB or outbox (hash token in DB; send raw token only via `core`'s mailer).

---

### P1.3 `core`: Events, lifecycle, categories, uploads, admin & retire `skeleton` (L)

**Goal:** organizers can create events (auto-creating their organization on first event), move events through the v0.2 lifecycle (`draft -> published -> closed -> completed`, or `cancelled`), export `.ics`, upload images via presigned URLs, admins can review/unpublish post-publish, and temporary `skeleton` code is deleted.

- [ ] **Migration (`core/migrations/0004_events`):** `categories` (seedable slugs), `tags`, `events` (org_id, slug unique, title, description, status `CHECK`, starts_at, ends_at, timezone, city, venue/format, cover_image JSONB `thumb`/`card`/`full`, `ever_published` bool), `event_tags`.
- [ ] **Lifecycle domain state machine (`core/internal/domain/event.go`):**
  - Legal transitions: `draft -> published -> closed -> completed`, `published -> cancelled`, `closed -> cancelled`.
  - Delete (`DELETE /v1/events/{id}`) permitted **only** when `status = 'draft'` AND `ever_published = false` (otherwise `409 event_not_deletable`).
  - Publish (`POST /v1/events/{id}/publish`) immediately publishes free events (`pending_review` does not exist).
- [ ] **Contracts (`contracts/openapi/core/v1.yaml` + `contracts/events/`):**
  - `POST /v1/events` (atomic auto-create organization + owner membership + event draft + `organization.created` outbox event if first event)
  - `GET /v1/events/{idOrSlug}` (`public` for published/closed/cancelled/completed; `draft` visible to org members only; returns `ETag`)
  - `PATCH /v1/events/{id}` (`staff`), `DELETE /v1/events/{id}` (`owner`), `POST /v1/events/{id}/publish` (`staff`), `POST /v1/events/{id}/close` (`staff`), `POST /v1/events/{id}/cancel` (`owner`)
  - `GET /v1/organizations/{idOrSlug}/events` (`when=upcoming|past`, cursor pagination; `status` filter for org `staff`)
  - `GET /v1/events/{id}/calendar.ics` (`public`)
  - `GET /v1/categories` (`public`), `POST /v1/uploads/presign` (`user` — bounded MIME types and size)
  - Admin endpoints (`admin`): `GET /v1/admin/events`, `POST /v1/admin/events/{id}/unpublish`, `GET /v1/admin/users`
  - Outbox event contracts: `core.event.published.v1.json`, `core.event.updated.v1.json`, `core.event.closed.v1.json`, `core.event.cancelled.v1.json` (include additive summary fields `slug`, `title`, `city`, `starts_at`, `categories` cleanly for future G1/G3 consumers).
- [ ] **Retire P0 `skeleton`:** delete `contracts/proto/skeleton/`, `contracts/openapi/skeleton/`, `contracts/events/skeleton.ping.v1.json`, `gen/*/skeleton/`, ping handlers/clients, and update `Makefile` `gen` target to generate `core` (and `ticketing` stub/spec).
- [ ] **Seed tool (`tools/seed/`):** wire `make seed` so local dev starts with categories (`tech`, `bootcamp`, `hackathon`, `contest`, `workshop`, etc.) and optional dev admin user.

**Tests:**
- Domain + Postgres state machine tests covering every allowed and forbidden transition, draft-only delete (`409` after ever published), and atomic first-event org creation.
- `ETag` / `If-None-Match` returns `304 Not Modified` for unchanged public event/org pages.
- Cursor pagination tests (no duplicates/skips across pages).

**Done when:** `core` covers its 35 required P1 endpoints cleanly, `skeleton` is gone, `make seed` works, and `make check` passes.

**Watch out for:** breaking cursor stability when two events have identical `starts_at` (tie-break cursor by `(starts_at, id)` or `(created_at, id)`).

---

### P1.4 `ticketing`: Event & org read models, ticket types & questions (M)

**Goal:** `ticketing` keeps a local read model synchronized from `core` outbox events (`R10` idempotent inbox) and lets organizers configure ticket types, registration settings, and registration questions.

- [ ] **Migration (`ticketing/migrations/0002_read_models`):** `organizations_rm`, `organization_members_rm`, `events_rm` (no cross-DB queries to `core`!).
- [ ] **RabbitMQ consumer in `ticketing` (`cmd/worker`):** subscribe to `core` events (`organization.created`, `organization.updated`, `organization.member_changed`, `event.published`, `event.updated`, `event.closed`, `event.cancelled`), check/insert `inbox_messages` inside the same DB transaction before mutating read models (`R10`), handle staleness/out-of-order timestamps monotonically, use TTL retry + DLQ on transient failure.
- [ ] **Migration (`ticketing/migrations/0003_ticket_types_and_questions`):**
  - `ticket_types`: `event_id`, `name`, `price_amount_minor BIGINT NOT NULL DEFAULT 0`, `currency TEXT NOT NULL DEFAULT 'ETB'`, `capacity INTEGER`, `sold_count INTEGER NOT NULL DEFAULT 0`, `held_count INTEGER NOT NULL DEFAULT 0`, `CONSTRAINT ck_ticket_types_inventory CHECK (capacity IS NULL OR (sold_count >= 0 AND held_count >= 0 AND sold_count + held_count <= capacity))`.
  - `registration_settings`: `event_id PK`, `mode CHECK (mode IN ('open', 'approval', 'application'))`, `event_capacity INTEGER`, `waitlist_enabled BOOLEAN`.
  - `registration_questions`: `id`, `event_id`, `position`, `label`, `type`, `required`, `options JSONB`.
- [ ] **Contracts (`contracts/openapi/ticketing/v1.yaml`):**
  - `GET /v1/events/{eventId}/ticket-types` (`public` — returns availability buckets `available`, `few_left`, `sold_out`, never raw `capacity - sold_count`)
  - `POST /v1/events/{eventId}/ticket-types`, `PATCH /v1/ticket-types/{id}`, `DELETE /v1/ticket-types/{id}` (`staff`; `DELETE` rejects if `sold_count + held_count > 0`; P1 enforces `price_amount_minor = 0` or rejects paid creation until P2 unless org verified check exists)
  - `GET / PUT /v1/events/{eventId}/registration-settings` (`staff`)
  - `GET /v1/events/{eventId}/registration-questions` (`public`), `PUT /v1/events/{eventId}/registration-questions` (`staff`)
  - Authorization in `ticketing` checks `organization_members_rm` populated from `core` events (revoking staff access promptly when `organization.member_changed` arrives).

**Tests:**
- **R10:** delivering `core.event.published` or `core.organization.member_changed` multiple times updates read model once and records one `inbox_messages` row.
- Member removal event from `core` causes subsequent organizer API calls in `ticketing` to return `403`.
- Availability bucket threshold tests (`available` / `few_left` / `sold_out`) + `CHECK` constraint test rejecting `sold_count + held_count > capacity`.

**Done when:** publishing an event in `core` populates `ticketing`'s `events_rm` via RabbitMQ, organizers can manage ticket types/questions, and `make check` passes.

**Watch out for:** exposing exact remaining seat counts on public ticket-type responses (`API-CONTRACT-DRAFT.md` §3 requires availability buckets so public GETs stay cacheable).

---

### P1.5 `ticketing`: Registrations (open & approval), holds, free tickets & CSV (L)

**Goal:** attendees can register in `open` or `approval` mode with `Idempotency-Key`, capacity cannot oversell under concurrency (`R1`, `R2`), organizers can bulk decide applicants and export CSV, and confirmed free registrations issue tickets.

- [ ] **Migration (`ticketing/migrations/0004_registrations_and_tickets`):**
  - `registrations`: `id`, `event_id`, `user_id`, `ticket_type_id`, `status CHECK (status IN ('submitted', 'confirmed', 'rejected', 'waitlisted', 'cancelled'))`, `created_at`, `decided_at`, `cancelled_at`. Add partial unique index `ux_registrations_active_user_event ON registrations (event_id, user_id) WHERE status IN ('submitted', 'confirmed', 'waitlisted')` to enforce one active registration per user per event in the DB.
  - `registration_answers`: `registration_id`, `question_id`, `value TEXT`.
  - `tickets`: `id`, `registration_id UNIQUE`, `event_id`, `ticket_type_id`, `user_id`, `holder_name`, `status CHECK (status IN ('valid', 'cancelled', 'used'))`, `issued_at`.
- [ ] **Atomic inventory & registration paths:**
  - `open` mode (free ticket): inside `RunInTx`, claim `Idempotency-Key`, validate active registration uniqueness + required questions + published event, execute `UPDATE ticket_types SET sold_count = sold_count + 1 WHERE id = $1 AND (capacity IS NULL OR sold_count + held_count + 1 <= capacity) RETURNING ...`, insert `registrations` (`confirmed`), insert `tickets` (`valid`), insert `registration.confirmed` + `ticket.issued` to `outbox_events`, store response in `idempotency_keys`.
  - `approval` mode: insert `registrations` (`submitted`) + `registration_answers` + `registration.submitted` outbox event (does **not** decrement capacity until approved).
  - Bulk decisions (`POST /v1/events/{eventId}/registrations/decisions`): inside `RunInTx`, lock/update rows atomically, decrement/increment `sold_count` safely so concurrent approvals cannot exceed capacity, issue tickets on approve, emit `registration.decided` / `registration.confirmed` / `ticket.issued`.
  - Cancellation (`DELETE /v1/registrations/{id}`): inside `RunInTx`, transition to `cancelled`, decrement `sold_count` if it had a confirmed seat, void `tickets`, emit `registration.cancelled` (keeps future G2 referral math accurate).
- [ ] **Contracts (`contracts/openapi/ticketing/v1.yaml` + `contracts/events/`):**
  - `POST /v1/events/{eventId}/registrations` (with `Idempotency-Key`), `GET /v1/me/registrations?event_id=`, `GET /v1/registrations/{id}`, `DELETE /v1/registrations/{id}`
  - `GET /v1/events/{eventId}/registrations` (`staff` filters), `POST /v1/events/{eventId}/registrations/decisions` (`staff`), `GET /v1/events/{eventId}/registrations/export` (`staff` CSV stream)
  - `GET /v1/me/tickets`, `GET /v1/tickets/{id}` (holder only)
  - Event contracts: `ticketing.registration.{submitted,decided,confirmed,cancelled}.v1.json`, `ticketing.ticket.issued.v1.json`.

**Mandatory concurrency tests (real Postgres via `testcontainers-go`):**
- **R1 (No overselling):** 50 goroutines attempt `POST .../registrations` simultaneously against a ticket type with `capacity = 10`. Assert: `confirmed_count == 10`, `sold_count == 10`, `tickets_count == 10`, remaining 40 get `409 sold_out`.
- **R1 (Approval race):** 20 concurrent bulk-approve requests compete for 5 remaining seats. Assert: `sold_count <= 5`.
- **R2 (Idempotency):** 10 concurrent retries with the same `Idempotency-Key` create 1 registration and 1 ticket (`sold_count == 1`).
- **One active registration per user:** 10 concurrent attempts by the same user with different `Idempotency-Key`s succeed at most once.
- **CSV export injection & auth check:** CSV neutralizes formula cells (`=`, `+`, `-`, `@`) and rejects non-staff (`403`).

**Done when:** all `R1` and `R2` concurrency tests pass consistently (`go test -race ./...`) and free registration issues valid tickets.

**Watch out for:** holding DB locks while waiting on external calls, or checking `capacity` with a `SELECT` followed by an unconditional `UPDATE` instead of the conditional `UPDATE ... WHERE sold_count + held_count + 1 <= capacity`.

---

### P1.6 `ticketing`: Ed25519 QR tokens & online/offline check-in (L)

**Goal:** every ticket carries an offline-verifiable Ed25519 QR payload, single/batch/manual check-in never double check-in (`R6`), and offline scanner conflicts follow earliest-valid-timestamp-wins (`R7`).

- [ ] **Migration (`ticketing/migrations/0005_checkins`):**
  - Add `checked_in_at TIMESTAMPTZ`, `checked_in_by UUID`, `checkin_device_id TEXT` to `tickets` (or keep `checkins` table + unique constraint per `(ticket_id)` — choose cleanly in `docs/schema-p1.md`; `AGENTS.md` specifically notes `UPDATE ... WHERE checked_in_at IS NULL RETURNING` for `R6`).
  - `checkin_conflicts` table: `id`, `event_id`, `ticket_id`, `device_id`, `scanned_at`, `winner_scanned_at`, `winner_device_id`, `reason`, `recorded_at`.
  - `qr_signing_keys` metadata (key_id, public_key_pem/jwk, active, created_at; private key injected via env/secret, never committed).
- [ ] **Ed25519 QR & offline manifest:**
  - Compact signed QR token format (e.g. JSON/compact payload `{v, tid, eid, uid, kid}` signed with Ed25519) so offline scanners verify signature + event_id + manifest membership without network.
  - Separate from JWT keys (`GET /v1/checkin/keys` returns active + recently rotated public keys for check-in staff).
  - `GET /v1/events/{eventId}/checkin/manifest`: returns event snapshot, valid ticket IDs/revoked IDs/holder summary, key reference, and server signature/ETag so the PWA can verify locally while offline.
- [ ] **Check-in endpoints (`contracts/openapi/ticketing/v1.yaml` + `contracts/events/`):**
  - `POST /v1/events/{eventId}/checkins` (`checkin` — single online scan): verify Ed25519 signature, validate ticket belongs to `{eventId}` and is `valid`, atomically `UPDATE tickets SET checked_in_at = $1, ... WHERE id = $2 AND event_id = $3 AND status = 'valid' AND checked_in_at IS NULL RETURNING ...`, write `ticket.checked_in` outbox event.
  - `POST /v1/events/{eventId}/checkins/batch` (`checkin` — offline sync): process `device_id` + list of `{qr_token, scanned_at}` deterministically:
    - Reject forged/wrong-event/cancelled tokens in `rejected[]`.
    - Reject suspiciously far-future timestamps (`scanned_at > now() + skew`).
    - For valid scans on already checked-in tickets: compare timestamps inside row lock — if new `scanned_at < existing.checked_in_at`, record conflict (and update earliest valid winner if needed, or record duplicate if same `(device_id, ticket_id, scanned_at)` retry); return `{accepted, duplicates, rejected, conflicts}`.
  - `POST /v1/events/{eventId}/checkins/manual` (`checkin` — search/check in by name or email via `events_rm`/ticket holder info).
  - Outbox event contract: `ticketing.ticket.checked_in.v1.json`.

**Mandatory concurrency & unit tests:**
- **R6 (Double check-in):** 20 goroutines scan the same `ticket_id` simultaneously via `POST .../checkins`. Assert: `accepted == 1`, 19 return already checked in, 1 `ticket.checked_in` outbox event created.
- **R7 (Offline sync conflict):** Device A (`08:05:00Z`) syncs first, then Device B (`08:02:00Z`) syncs later. Assert: `08:02:00Z` wins as earliest valid timestamp, 1 `checkin_conflicts` row recorded, re-posting Device B's batch is idempotent (`duplicates`, no new conflict).
- Tampered QR payload / wrong `eventId` / cancelled ticket all rejected cleanly.

**Done when:** `R6` and `R7` concurrency tests pass (`go test -race ./...`), offline manifest verifies with `crypto/ed25519`, and `make check` passes.

**Watch out for:** reusing the JWT signing key for QR tokens (`API-CONTRACT-DRAFT.md` §2 & §6 require `/v1/checkin/keys` to be separate), or letting `batch` emit duplicate `ticket.checked_in` events on retry.

---

### P1.7 Gateway routing & shared-IP / Redis rate limits (M)

**Goal:** NGINX routes all external `core` and `ticketing` endpoints cleanly, blocks internal endpoints (`/.well-known/jwks.json`, gRPC), handles campus Wi-Fi / mobile CGNAT shared IPs safely, and Redis enforces per-user/per-email limits.

- [ ] **NGINX routing (`deploy/compose/nginx/nginx.conf`):**
  - Route exact prefixes/paths between `core:8080` and `ticketing:8080` (especially splitting `/v1/events/{id}/...` cleanly—e.g. `ticket-types`, `registration-*`, `registrations*`, `checkin*`, `checkins*` -> `ticketing`; event CRUD, `publish`, `close`, `cancel`, `calendar.ics` -> `core`).
  - Explicitly return `404` or `403` for `/.well-known/jwks.json` at the gateway so internal keys are never routed externally.
  - Resolve the `TODO(P1)` comment in `nginx.conf`: raise the coarse per-IP ceiling (e.g. comfortable burst + ceiling for 100+ students scanning QR codes or registering behind campus Wi-Fi / Ethio Telecom CGNAT).
- [ ] **Redis application-level rate limiting (`libs/ratelimit`):**
  - Key by normalized email + coarse IP on `POST /v1/auth/login-codes` (prevent email bombing).
  - Key by `user_id` on sensitive writes (`POST /v1/events`, `POST .../registrations`, `POST /v1/uploads/presign`), returning standard error shape (`429 rate_limited` + `Retry-After`) with `correlation_id`.
- [ ] **CORS & cookie headers (dev):** allow local `web/` origin (`http://localhost:3000`) through the gateway for browser testing.

**Tests:**
- Gateway smoke tests (via Compose or integration script): verify `core` route, `ticketing` route, shared `/v1/events/{id}/...` split, `X-Correlation-Id` echo, and `/.well-known/jwks.json` blocked externally.
- Redis rate-limit unit/integration tests verifying `429` + `Retry-After` and isolation across distinct `user_id`s sharing one IP.

**Done when:** every P1 endpoint is reachable at `http://127.0.0.1:8080/v1/...`, `/.well-known/jwks.json` is blocked externally, and `make check` passes.

**Watch out for:** breaking path routing where `/v1/events/{id}` (core) overlaps `/v1/events/{id}/registrations` (ticketing)—use exact regex locations in `nginx.conf` and test both paths.

---

### P1.8 Minimal 4-screen `web/` Next.js PWA (L)

**Goal:** build the thinnest usable mobile-first PWA covering `AGENTS.md`'s four P1 flows using contract-generated TypeScript types, ready for real-device offline check-in.

- [ ] **Setup `web/`:** Next.js (App Router, TypeScript), generate API client/types from `contracts/openapi/{core,ticketing}/v1.yaml` via `openapi-typescript` (and wire `web` typecheck/lint into `Makefile` or CI).
- [ ] **Shared client auth plumbing:** Sign in page (`POST /v1/auth/login-codes` + `/verify`, Google button, invite preview/accept `/v1/invitations/{token}`), auto-refresh via `/v1/auth/refresh`.
- [ ] **The 4 minimal P1 screens:**
  1. **Create & publish event:** create/edit draft, pick category/city/dates, add ticket types + registration settings/questions, publish (`POST /v1/events/{id}/publish`), view applicant approval queue & CSV download.
  2. **Public event page & Register:** server-rendered `/events/[slug]` (with Open Graph meta tags for Telegram link previews—G1 hook, and "hide what is empty" pattern—G4 hook), show `EventSummary` + availability bucket, submit registration (with client `Idempotency-Key` UUID), show `submitted` vs `confirmed`.
  3. **My tickets & QR:** `/me/tickets` and `/tickets/[id]` rendering the Ed25519 `qr_token` as an inline QR code that caches cleanly in PWA/browser storage for attendees with flaky venue signal.
  4. **Check-in scanner (offline-capable PWA):** while online, fetch `GET .../checkin/manifest` and `GET /v1/checkin/keys` into IndexedDB; scan camera QR (and support manual name/email fallback); verify Ed25519 signature + manifest state locally in the browser; queue scans in IndexedDB while offline; sync via `POST .../checkins/batch` when reconnected and display accepted/duplicate/conflict counts.
- [ ] **Keep scope minimal:** no custom design polish, no discovery feed, no paid checkout UI.

**Tests:**
- TypeScript build + generated OpenAPI client freshness check (`npm run typecheck` / `next build`).
- Automated or scripted offline check-in smoke test (queue scans offline, replay `batch` sync, check conflicts/duplicates UI).

**Done when:** all 4 screens work against `http://127.0.0.1:8080` and offline scans survive page reload in IndexedDB and sync cleanly when network returns.

**Watch out for:** using client-only rendering for `/events/[slug]` (breaks Telegram Open Graph link previews later) or using desktop-only camera APIs without testing low-end Android constraints (HTTPS/localhost camera permissions, low memory, slow QR decode).

---

### P1.9 P1 Exit review, low-end Android offline test & ADRs (M)

**Goal:** prove P1 works under concurrency, across containers, and on real hardware before moving to P2 (Payments).

- [ ] **Walk through section 1 exit criteria** and verify every checkbox with real output.
- [ ] **Full end-to-end free-event dry run (Compose):**
  1. Sign in as organizer -> create first event (auto-creates org) -> add free ticket type & question -> publish.
  2. Verify `core` outbox -> RabbitMQ -> `ticketing` `events_rm` sync.
  3. Sign in as attendee -> register -> verify QR ticket issued -> simulate/check concurrent capacity test.
  4. Invite/use `checkin` user -> open scanner PWA on a **real low-end Android phone** -> download manifest -> enable Airplane Mode -> scan ticket QR -> verify offline green/duplicate state -> disable Airplane Mode -> sync batch -> verify `checkins` + `ticket.checked_in` event in Postgres/RabbitMQ.
- [ ] **Write P1 ADRs in `docs/adr/`:**
  - `0013` `sqlc` for typed Postgres queries
  - `0014` Auth tokens, JWKS (`core` internal), and refresh cookie handling
  - `0015` Email login codes & `core` direct mailer vs `notification`
  - `0016` Ed25519 QR payload & offline check-in manifest/conflict policy
  - `0017` Image upload presigning & frontend stack (`Next.js` + `openapi-typescript`)
- [ ] **Run `make check`** (`golangci-lint`, `go vet`, unit + `testcontainers-go` concurrency tests, `buf lint`, OpenAPI/codegen freshness, `web/` build/typecheck) and confirm CI is green on GitHub Actions.
- [ ] **Update `AGENTS.md`:** ask owner to confirm P1 completion before changing `Current phase` from `P1` to `P2`.

**Done when:** all boxes in section 1 are checked with real evidence, CI is green, and the owner confirms readiness for P2.

---

## 5. What `make check` runs by the end of P1

| Part | What it checks |
|---|---|
| Lint | `golangci-lint` (`depguard` enforces service isolation & no frameworks in `domain`/`app`) + `go vet` |
| SQL / `sqlc` | `sqlc vet` (if configured) + generated query code matches `migrations/` and `queries/` |
| Tests | Unit tests + `tests/db/` + real-Postgres (`testcontainers-go`) concurrency tests (`R1`, `R2`, `R6`, `R7`, `R10`) |
| Contract validation | `buf lint` + OpenAPI v3 validation + JSON event schema checks |
| Generated-code check | `make gen` (`buf`, `oapi-codegen`, `sqlc`, `openapi-typescript`) leaves no diff in `gen/` or `web/` generated types |

CI runs the exact same checks on every push.

---

## 6. Windows & local troubleshooting notes for P1

- **Host Postgres on `5432`:** set `DB_PORT=5433` (and `POSTGRES_PORT=5433`) in `.env`; never stop checking which Postgres `migrate.sh` hits.
- **`testcontainers-go` fails to start:** make sure Docker Desktop is running before `make check` or `go test ./...`.
- **Container build OOMs or hangs in 2 GB Docker Desktop VM:** build services one at a time (`docker compose build core`, then `ticketing`, then `web`) before `make up`.
- **Script fails with `\r` / `bad interpreter`:** ensure `.sh` scripts use LF line endings, not CRLF.
- **`make check-gen` fails after editing `contracts/` or `queries/`:** run `make gen` locally and stage/include the regenerated files under `gen/` before committing.
- **Mobile phone cannot reach local Compose gateway for Android offline test:** use local LAN IP or a safe local dev tunnel with HTTPS (Android Chrome requires a secure context — HTTPS or `localhost` via `adb reverse` — to access the camera API). Tip: `adb reverse tcp:8080 tcp:8080` and `adb reverse tcp:3000 tcp:3000` over USB gives the Android phone `http://localhost:3000` camera permission immediately without external tunneling.

---

## 7. After P1

Once every box in section 1 is ticked and confirmed by the owner:
1. Update `Current phase` in `AGENTS.md` to **P2 (Payments with a simulator)** — bringing up the `payment` service, checkout saga, webhooks, and `R3`, `R4`, `R5`, `R8`, `R9`.
2. Keep `docs/GROWTH_RETENTION_ROADMAP.md` (`G1`–`G4`) queued as planned: start `G1` only after the P1 core is deployed and at least one real event runs through it end to end (unless the owner chooses to advance `G1` alongside P2+).
