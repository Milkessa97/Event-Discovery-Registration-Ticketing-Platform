# API Contract: Draft v0.2 (catalog)

**Status:** Draft for review. A catalog of what the system exposes, written to show the size of the project and to guide the frontend. It is **not** yet the OpenAPI, protobuf, or event schema files; those come next and become the source of truth in `contracts/`.
**Date:** 9 December 2026
**Follows:** `PRD.md` v0.2 and `PRD-engineering.md` v0.3 (sections 4.6 and 4.7), plus the decisions from the section 3 review.
**Suggested location:** `docs/API-CONTRACT-DRAFT.md` until it is replaced by files in `contracts/`.

---

## 1. Size at a glance

**External endpoints by service and phase** (phases are the ones in `AGENTS.md`):

| Service | P1 core + ticketing | P2 payments | P3 programs and trust | P4 notifications | P5 discovery | Total |
|---|---|---|---|---|---|---|
| `core` | 37 | 2 | 13 | 0 | 0 | **52** |
| `ticketing` | 22 | 9 | 16 | 1 | 0 | **48** |
| `payment` | 0 | 11 | 0 | 0 | 0 | **11** |
| `notification` | 0 | 0 | 0 | 10 | 0 | **10** |
| `discovery` | 0 | 0 | 0 | 0 | 13 | **13** |
| **All services** | **59** | **22** | **29** | **11** | **13** | **134** |

| Other contract surfaces | Count |
|---|---|
| Internal gRPC calls | 4 (across 2 services) |
| Events on RabbitMQ | 38 |
| Inbound webhooks | 1 certain (payment provider), 1 conditional (Telegram bot) |

- **Endpoints by effort:** 80 small, 37 medium, 17 hard (concurrency, money, cascades, or offline behavior).
- **The first CV slice (P1 + P2)** is **81** endpoints, of which **11** are hard.
- **Deferrable:** about **22** endpoints could be skipped in a first version (marked * in the tables).
- **Where the weight is:** `ticketing` has the most endpoints and the hardest ones; `payment` has few endpoints but the highest risk; `notification` and `discovery` are mostly small endpoints plus background work.

---

## 2. Changes since v0.1

v0.1 had 129 endpoints and 37 events. v0.2 has 134 endpoints and 38 events.

**From the section 3 review**
1. **Invitations replace direct member add.** Owners invite by email (create, list, revoke, resend, preview, accept). Member removal and leaving stay, with a last-owner rule. A second owner is added by changing a role.
2. **JWKS is internal and unversioned:** `/.well-known/jwks.json`, not routed through the gateway. QR keys (`/v1/checkin/keys`) remain separate.
3. **Organization home page:** `GET /v1/organizations/{idOrSlug}` now returns `featured_event`, `upcoming_count`, `follower_count`, and `verified`. The events list takes `when=upcoming|past`, `limit`, `cursor`, and a staff-only `status` filter. No new endpoint.
4. **Email replaces SMS** for login codes and notifications. Endpoints renamed to `/v1/auth/login-codes`. Contact lookup returns email. Manual check-in searches by name or email. Phone is optional.
5. **No per-event admin approval.** `pending_review` is gone from the event lifecycle and the event approve and reject endpoints are removed. Free events publish immediately. Admins review after publishing and can unpublish. Paid tickets require a **verified organization** (`verify` and `unverify` endpoints, new event `organization.verification_changed`).
6. **Event deletion:** drafts only. Anything ever published is cancelled, not deleted (409 `event_not_deletable`).
7. **Calendar:** `.ics` endpoint stays; the Add to Google Calendar link is built in the frontend. No Google Calendar API integration.

**From the frontend direction** (organization home page, mobile-first PWA, offline scanner, shareable links)
8. New section 4: every screen mapped to the calls it makes.
9. New frontend-driven conventions in section 3: cacheable public pages, composition in Next.js (no BFF), summary objects, image variants, availability buckets, token handling.
10. `GET /v1/me/registrations` accepts `event_id` so the event page can show my status in one call.

**Not changed in this file but now out of date elsewhere:** `PRD.md` and `AGENTS.md` still mention `pending_review`, SMS login codes, and the earlier gateway wording for some items. They should be synced (see section 15).

---

## 3. Conventions

Full rules are in `PRD-engineering.md` section 4.6. In short:
- Base path `/v1`; JSON; UUIDs; ISO-8601 UTC times (the event also carries its time zone); money as `{ "amount_minor": 15000, "currency": "ETB" }`.
- Auth: `Authorization: Bearer <JWT>`. Every service validates it with the keys from the JWKS and checks organization-scoped permissions itself.
- Errors use one shape: `{ "type", "title", "status", "detail", "correlation_id" }`.
- Lists use cursor pagination: `?limit=` and `?cursor=`, returning `{ "items": [], "next_cursor": null }`.
- `Idempotency-Key` header is required on registration (when it creates an order), order cancel, refund, and payout endpoints.
- `X-Correlation-Id` is accepted and returned on every request.
- Where one path prefix spans two services (for example `/v1/events/{id}/...`), the gateway routes by the exact path.

**Frontend-driven conventions (new in v0.2)**

- **Cacheable public pages.** Public GETs (organization page, event page, events list, ticket types) return `ETag` and a short `Cache-Control` with stale-while-revalidate, and honor `If-None-Match`. This helps slow connections and takes load off the services.
- **Composition happens in Next.js, not in a new service.** The event page makes two or three parallel server-side calls (event, ticket types, my registration). If a screen needs more than about three calls, reconsider; a backend-for-frontend is not planned.
- **Summary objects.** Lists and embedded events always use `EventSummary` (id, slug, title, dates, city, format, cover image, price summary, organization mini-profile). Detail endpoints return the full event.
- **Image objects** carry several sizes (`thumb`, `card`, `full`) so pages never load oversized images. How resizing happens (provider or service) is an open question.
- **Availability buckets** (`available`, `few_left`, `sold_out`) instead of exact seat counts. Exact counts would defeat caching and invite hammering; the purchase path checks the database anyway.
- **Stable error `type` codes.** The frontend maps `type` to localized messages. `title` is English for developers. `Accept-Language` affects server-generated emails only.
- **Generated TypeScript client** from the OpenAPI files, so the frontend never hand-writes request types.
- **Token handling (proposed).** Access token short-lived and kept in memory; refresh token in an `HttpOnly`, `Secure`, `SameSite` cookie, with CSRF protection on the refresh endpoint. Final choice depends on whether the web app and API share a site.
- **Emails that contain secrets** (login codes, invitation links) are sent by `core` through a shared mailer library. Everything else goes through `notification`. Secrets never travel through the broker.

**Event lifecycle (v0.2):** `draft` → `published` → `closed` → `completed`, or `cancelled` from published or closed. Only `draft` can be deleted.

**Auth legend**

| Code | Meaning |
|---|---|
| `public` | No login needed |
| `optional` | Works logged out; personalized when logged in |
| `user` | Any logged-in user (and, where relevant, only their own data) |
| `owner` | Organization owner |
| `staff` | Organization owner or staff |
| `checkin` | Organization owner, staff, or check-in staff |
| `admin` | Platform admin |
| `signature` | Verified by a request signature or secret, not a JWT |
| `internal` | Service-to-service only; never routed through the gateway |

**Effort legend:** S small, M medium, H hard.

---

## 4. Screens and the calls they make

This is the frontend's view of the contract. Each row is a screen, the phase it first appears in, and the endpoints behind it.

| Screen | Phase | Calls |
|---|---|---|
| Sign in | P1 | `POST /v1/auth/login-codes`, then `POST /v1/auth/login-codes/verify`; or `POST /v1/auth/google` |
| Organization home page | P1 | `GET /v1/organizations/{slug}` (profile, featured event, counts); 'See more events' calls `GET /v1/organizations/{slug}/events?when=upcoming&cursor=...`; follow with `PUT` or `DELETE .../follow`; reviews summary (P3) from `GET /v1/organizations/{id}/reviews/summary` |
| Event page | P1 | `GET /v1/events/{slug}`, `GET /v1/events/{id}/ticket-types`, `GET /v1/me/registrations?event_id=` when logged in; add to calendar via `GET /v1/events/{id}/calendar.ics` or the frontend-built Google link; sessions and reviews added in P3 |
| Register or apply | P1 | `GET .../registration-questions`, then `POST .../registrations` with an Idempotency-Key. For paid tickets, redirect to the returned payment URL, then poll `GET /v1/orders/{id}` (P2) |
| Join a team (invitation link) | P1 | `GET /v1/invitations/{token}` to preview, sign in, then `POST /v1/invitations/{token}/accept` |
| My tickets and QR | P1 | `GET /v1/me/tickets`, `GET /v1/tickets/{id}` |
| Organizer dashboard | P1 | `GET /v1/me/organizations`, `GET /v1/organizations/{id}/events?status=...` (staff see drafts) |
| Event editor | P1 | `POST` or `PATCH /v1/events`, `POST /v1/uploads/presign`, ticket types, `PUT .../registration-settings`, `PUT .../registration-questions`, `POST .../publish` |
| Applicants and selection | P1 | `GET .../registrations` (filters), `POST .../registrations/decisions`, `PATCH /v1/registrations/{id}` (P3), `GET .../registrations/export` |
| Team management | P1 | `GET .../members`, invitations create, list, revoke, resend, `DELETE .../members/{userId}` |
| Check-in scanner (PWA, offline) | P1 | While online: `GET .../checkin/manifest` and `GET /v1/checkin/keys`. At the door: verify QR locally. Later: `POST .../checkins/batch`; fallback `POST .../checkins/manual` |
| Admin | P1 | `GET /v1/admin/events` (review queue), unpublish, verify organization (P2), reports (P3) |
| Certificates and attendance | P3 | `GET /v1/me/certificates`, `GET /v1/me/attendance`, public `GET /v1/certificates/verify/{code}` |
| Notification settings | P4 | `GET` and `PUT /v1/me/notification-preferences`, `GET /v1/me/notifications` |
| Feed, search, saved events | P5 | `GET /v1/feed`, `GET /v1/search/events`, saved events and dismissals, `POST /v1/interactions` |

The app is a mobile-first PWA. Event pages must render as plain shared links (with Open Graph previews), so public endpoints need no login. A native app is deferred until the triggers in `PRD.md` section 10 are met.

---

## 5. `core` service (identity, organizations, events)

52 endpoints.

| Method | Path | What it does | Auth | Phase | Effort |
|---|---|---|---|---|---|
| POST | `/v1/auth/login-codes` | Email a 6-digit login code (same response whether or not the email exists) | public | P1 | M |
| POST | `/v1/auth/login-codes/verify` | Exchange the code for an access token (refresh token set as a secure cookie) | public | P1 | M |
| POST | `/v1/auth/google` | Sign in with a Google ID token; accounts are linked by verified email | public | P1 | M |
| POST | `/v1/auth/refresh` | Rotate the refresh token and return a new access token | public | P1 | M |
| POST | `/v1/auth/logout` | Revoke the refresh token | user | P1 | S |
| GET | `/.well-known/jwks.json` | Public signing keys for JWT verification. Internal only: not routed through the gateway, not versioned | internal | P1 | S |
| GET | `/v1/me` | Current user profile | user | P1 | S |
| PATCH | `/v1/me` | Update name, city, language, optional phone | user | P1 | S |
| GET | `/v1/me/organizations` | Organizations I belong to, with my role | user | P1 | S |
| GET | `/v1/me/following` | Organizations I follow | user | P1 | S |
| DELETE | `/v1/me` | Request account deletion | user | P3 | H |
| GET | `/v1/me/data-export` | Export my data * | user | P3 | M |
| GET | `/v1/organizations/{idOrSlug}` | Public organization page data: profile, verified flag, featured_event, upcoming_count, follower_count | public | P1 | M |
| PATCH | `/v1/organizations/{id}` | Update profile, logo, slug | owner | P1 | S |
| GET | `/v1/organizations/{id}/members` | List members and roles | owner | P1 | S |
| PATCH | `/v1/organizations/{id}/members/{userId}` | Change a member's role (this is also how a second owner is added) * | owner | P1 | S |
| DELETE | `/v1/organizations/{id}/members/{userId}` | Remove a member, or leave (userId may be 'me'). The last owner cannot be removed | owner | P1 | M |
| POST | `/v1/organizations/{id}/invitations` | Invite by email as staff or checkin (link emailed by core) | owner | P1 | M |
| GET | `/v1/organizations/{id}/invitations` | List pending invitations | owner | P1 | S |
| DELETE | `/v1/organizations/{id}/invitations/{invitationId}` | Revoke an invitation | owner | P1 | S |
| POST | `/v1/organizations/{id}/invitations/{invitationId}/resend` | Resend the invitation email * | owner | P1 | S |
| GET | `/v1/invitations/{token}` | Preview an invitation (organization name and role) | public | P1 | S |
| POST | `/v1/invitations/{token}/accept` | Accept while signed in with the invited email | user | P1 | M |
| PUT | `/v1/organizations/{id}/follow` | Follow an organization | user | P1 | S |
| DELETE | `/v1/organizations/{id}/follow` | Unfollow | user | P1 | S |
| GET | `/v1/organizations/{idOrSlug}/events` | Events list for the 'see more' view. Query: when=upcoming or past, limit, cursor. Staff may also filter by status (including drafts) | public | P1 | S |
| GET | `/v1/organizations/{idOrSlug}/calendar.ics` | Subscribable calendar feed * | public | P3 | S |
| POST | `/v1/events` | Create a draft (auto-creates the organization on the first event) | user | P1 | H |
| GET | `/v1/events/{idOrSlug}` | Event details (drafts visible to members only) | public | P1 | S |
| PATCH | `/v1/events/{id}` | Edit an event (notifies registrants on date or place change) | staff | P1 | M |
| DELETE | `/v1/events/{id}` | Delete a draft. Returns 409 event_not_deletable once the event has ever been published | owner | P1 | S |
| POST | `/v1/events/{id}/publish` | Publish immediately. Paid ticket types require a verified organization | staff | P1 | M |
| POST | `/v1/events/{id}/close` | Close registration | staff | P1 | S |
| POST | `/v1/events/{id}/cancel` | Cancel the event (starts refunds when paid) | owner | P1 | H |
| POST | `/v1/events/{id}/duplicate` | Copy a past event as a new draft * | staff | P3 | S |
| GET | `/v1/events/{id}/calendar.ics` | Add-to-calendar file (the Add to Google Calendar link is built in the frontend) | public | P1 | S |
| GET | `/v1/events/{eventId}/sessions` | List sessions of a multi-session event | public | P3 | S |
| POST | `/v1/events/{eventId}/sessions` | Add a session | staff | P3 | S |
| PATCH | `/v1/events/{eventId}/sessions/{sessionId}` | Edit a session | staff | P3 | S |
| DELETE | `/v1/events/{eventId}/sessions/{sessionId}` | Remove a session | staff | P3 | S |
| GET | `/v1/categories` | Categories and tags | public | P1 | S |
| POST | `/v1/uploads/presign` | Get a short-lived upload URL for an image | user | P1 | M |
| POST | `/v1/reports` | Report an event, organization, or review | user | P3 | S |
| GET | `/v1/admin/events` | Post-publish review queue (newest first, flagged first) | admin | P1 | S |
| POST | `/v1/admin/events/{id}/unpublish` | Take down a published event | admin | P1 | S |
| GET | `/v1/admin/users` | Search users | admin | P1 | S |
| POST | `/v1/admin/organizations/{id}/verify` | Verify an organization so it can sell paid tickets | admin | P2 | S |
| POST | `/v1/admin/organizations/{id}/unverify` | Remove verification | admin | P2 | S |
| POST | `/v1/admin/organizations/{id}/suspend` | Suspend an organization | admin | P3 | M |
| GET | `/v1/admin/reports` | Moderation queue | admin | P3 | S |
| POST | `/v1/admin/reports/{id}/resolve` | Resolve a report | admin | P3 | S |
| GET | `/v1/admin/audit-logs` | Audit log * | admin | P3 | S |

Notes: `POST /v1/events` is hard because it creates the organization on first use and emits events to other services. `publish` is now medium: no approval step, but it enforces the verified-organization rule for paid ticket types. Organization verification is only needed for paid tickets, so it first matters in P2. Removing a member emits `organization.member_changed` so other services update their local membership copy quickly. Rows marked * are deferrable.

## 6. `ticketing` service (registrations, tickets, check-in, programs, reviews)

48 endpoints.

| Method | Path | What it does | Auth | Phase | Effort |
|---|---|---|---|---|---|
| GET | `/v1/events/{eventId}/ticket-types` | Ticket types with an availability bucket (available, few_left, sold_out), not exact counts | public | P1 | S |
| POST | `/v1/events/{eventId}/ticket-types` | Create a ticket type (paid types need a verified organization: 409 organization_not_verified) | staff | P1 | M |
| PATCH | `/v1/ticket-types/{id}` | Edit a ticket type | staff | P1 | M |
| DELETE | `/v1/ticket-types/{id}` | Delete (only if nothing sold) | staff | P1 | S |
| GET | `/v1/events/{eventId}/registration-settings` | Mode (open, approval, application), capacity, waitlist | staff | P1 | S |
| PUT | `/v1/events/{eventId}/registration-settings` | Set registration settings | staff | P1 | M |
| GET | `/v1/events/{eventId}/registration-questions` | Questions shown on the form | public | P1 | S |
| PUT | `/v1/events/{eventId}/registration-questions` | Replace the question set | staff | P1 | M |
| POST | `/v1/events/{eventId}/registrations` | Register or apply (Idempotency-Key). Free: confirmed. Approval: submitted. Paid: returns order and payment URL | user | P1 | H |
| GET | `/v1/me/registrations` | My registrations. Query: event_id to get my status for one event | user | P1 | S |
| GET | `/v1/registrations/{id}` | One registration (owner or organizer) | user | P1 | S |
| DELETE | `/v1/registrations/{id}` | Cancel my registration | user | P1 | H |
| POST | `/v1/registrations/{id}/claim` | Claim a seat offered from the waitlist | user | P3 | H |
| GET | `/v1/events/{eventId}/registrations` | Applicants and attendees, with filters | staff | P1 | M |
| POST | `/v1/events/{eventId}/registrations/decisions` | Bulk approve, reject, or waitlist | staff | P1 | H |
| PATCH | `/v1/registrations/{id}` | Tag, shortlist, add notes | staff | P3 | S |
| GET | `/v1/events/{eventId}/registrations/export` | CSV export | staff | P1 | M |
| GET | `/v1/events/{eventId}/waitlist` | Waitlist in order | staff | P3 | S |
| GET | `/v1/orders/{id}` | One order and its payment status (the frontend polls this after payment) | user | P2 | S |
| GET | `/v1/me/orders` | My orders | user | P2 | S |
| POST | `/v1/orders/{id}/cancel` | Cancel an unpaid order | user | P2 | M |
| POST | `/v1/orders/{id}/refund-requests` | Ask for a refund | user | P2 | H |
| GET | `/v1/events/{eventId}/promo-codes` | List promo codes * | staff | P2 | S |
| POST | `/v1/events/{eventId}/promo-codes` | Create a promo code or early-bird tier * | staff | P2 | M |
| DELETE | `/v1/promo-codes/{id}` | Delete a promo code * | staff | P2 | S |
| GET | `/v1/me/tickets` | My tickets | user | P1 | S |
| GET | `/v1/tickets/{id}` | Ticket with signed QR token | user | P1 | M |
| GET | `/v1/tickets/{id}/pdf` | Printable ticket * | user | P3 | M |
| GET | `/v1/events/{eventId}/checkin/manifest` | Signed manifest for offline check-in | checkin | P1 | H |
| GET | `/v1/checkin/keys` | Public keys to verify QR signatures offline (separate from JWT keys) | checkin | P1 | S |
| POST | `/v1/events/{eventId}/checkins` | Check in one scanned ticket | checkin | P1 | H |
| POST | `/v1/events/{eventId}/checkins/batch` | Sync scans collected offline | checkin | P1 | H |
| POST | `/v1/events/{eventId}/checkins/manual` | Check in by name or email | checkin | P1 | M |
| GET | `/v1/events/{eventId}/checkins/stats` | Live checked-in vs registered * | checkin | P3 | S |
| GET | `/v1/events/{eventId}/checkins/conflicts` | Duplicate and conflicting scans * | staff | P3 | M |
| POST | `/v1/events/{eventId}/certificates/issue` | Issue certificates (optional minimum attendance) | owner | P3 | H |
| GET | `/v1/me/certificates` | My certificates | user | P3 | S |
| GET | `/v1/certificates/{id}/pdf` | Certificate PDF * | user | P3 | M |
| GET | `/v1/certificates/verify/{code}` | Public verification page data | public | P3 | S |
| GET | `/v1/me/attendance` | My verified attendance history | user | P3 | S |
| POST | `/v1/events/{eventId}/reviews` | Review an event (verified check-in required) | user | P3 | M |
| GET | `/v1/events/{eventId}/reviews` | List reviews | public | P3 | S |
| GET | `/v1/organizations/{id}/reviews/summary` | Review count and distribution | public | P3 | S |
| PUT | `/v1/reviews/{id}/response` | Organizer response | staff | P3 | S |
| GET | `/v1/events/{eventId}/analytics` | Registrations, attendance, completion * | staff | P3 | M |
| POST | `/v1/events/{eventId}/announcements` | Message all registrants * | staff | P4 | M |
| GET | `/v1/admin/orders` | Search orders | admin | P2 | S |
| POST | `/v1/admin/orders/{id}/refund` | Refund an order | admin | P2 | H |

Notes: `POST /v1/events/{eventId}/registrations` is the central endpoint. It behaves differently by registration mode and ticket type, and for paid tickets it starts the checkout saga and returns the payment URL. There is no separate `POST /v1/orders`; orders are created by registrations. Ticket types return availability buckets, not exact counts. Rows marked * are deferrable.

## 7. `payment` service (money and provider webhooks)

11 endpoints.

| Method | Path | What it does | Auth | Phase | Effort |
|---|---|---|---|---|---|
| POST | `/webhooks/{provider}` | Provider callback (signature verified over the raw body) | signature | P2 | H |
| GET | `/v1/organizations/{id}/payout-account` | Payout details on file (masked) | owner | P2 | S |
| PUT | `/v1/organizations/{id}/payout-account` | Set payout details | owner | P2 | M |
| GET | `/v1/organizations/{id}/payouts` | Payouts to this organization | owner | P2 | S |
| GET | `/v1/admin/payments` | Search payments | admin | P2 | S |
| GET | `/v1/admin/payments/{id}` | Payment with its state history | admin | P2 | S |
| GET | `/v1/admin/payouts` | List payouts | admin | P2 | S |
| POST | `/v1/admin/payouts` | Record a manual payout | admin | P2 | M |
| GET | `/v1/admin/reconciliation/reports` | Daily reconciliation results | admin | P2 | S |
| GET | `/v1/admin/fee-config` | Platform fee settings | admin | P2 | S |
| PUT | `/v1/admin/fee-config` | Change fee settings | admin | P2 | M |

Notes: only one endpoint is public, the provider webhook. Everything else is for organization owners or admins. Payment initiation is not a public endpoint; `ticketing` calls it over gRPC (section 11).

## 8. `notification` service

10 endpoints.

| Method | Path | What it does | Auth | Phase | Effort |
|---|---|---|---|---|---|
| GET | `/v1/me/notification-preferences` | Channels (in-app, email, optional Telegram) and frequency | user | P4 | S |
| PUT | `/v1/me/notification-preferences` | Update preferences | user | P4 | S |
| GET | `/v1/me/notifications` | In-app notifications | user | P4 | S |
| POST | `/v1/me/notifications/{id}/read` | Mark one as read | user | P4 | S |
| POST | `/v1/me/notifications/read-all` | Mark all as read | user | P4 | S |
| POST | `/v1/me/push-subscriptions` | Register a web push subscription * | user | P4 | M |
| DELETE | `/v1/me/push-subscriptions/{id}` | Remove a push subscription * | user | P4 | S |
| POST | `/v1/me/telegram/link` | Create a deep-link token to connect Telegram (optional channel) * | user | P4 | M |
| POST | `/v1/telegram/webhook` | Telegram bot updates (only if webhook mode is chosen) * | signature | P4 | M |
| GET | `/v1/unsubscribe` | One-click unsubscribe from an email link (token) | public | P4 | S |

Notes: sending notifications is event-driven and has no public endpoint. These endpoints are for preferences, the in-app inbox, and channel connection. Email is the baseline channel; Telegram is optional. Rows marked * are deferrable.

## 9. `discovery` service (feed, search, saves)

13 endpoints.

| Method | Path | What it does | Auth | Phase | Effort |
|---|---|---|---|---|---|
| GET | `/v1/feed` | Ranked or chronological feed (holdout), with reason labels | optional | P5 | H |
| GET | `/v1/search/events` | Keyword search with filters | public | P5 | H |
| GET | `/v1/me/interests` | My interests | user | P5 | S |
| PUT | `/v1/me/interests` | Set interests | user | P5 | S |
| GET | `/v1/me/saved-events` | My saved events | user | P5 | S |
| PUT | `/v1/me/saved-events/{eventId}` | Save an event | user | P5 | S |
| DELETE | `/v1/me/saved-events/{eventId}` | Unsave | user | P5 | S |
| POST | `/v1/dismissals` | Dismiss an event or category | user | P5 | S |
| DELETE | `/v1/dismissals/{id}` | Undo a dismissal | user | P5 | S |
| POST | `/v1/interactions` | Batch ingest of views, impressions, shares | optional | P5 | H |
| GET | `/v1/events/{eventId}/engagement` | Views and saves for organizers * | staff | P5 | M |
| GET | `/v1/admin/ranker/config` | Ranker weights * | admin | P5 | S |
| PUT | `/v1/admin/ranker/config` | Change ranker weights * | admin | P5 | M |

Notes: until this phase, attendees find events through shared links and organization pages (served by `core`). Interests live here because the feed is the only consumer.

---

## 10. Deferrable endpoints (marked * above)

About 22 endpoints could be cut from a first version without breaking the main flow: role changes, invitation resend, duplicate event, calendar feed, PDF downloads, analytics, announcements, ranker config, data export, push subscriptions, Telegram linking and webhook, promo codes, check-in stats and conflicts, engagement stats, and the audit-log endpoint. Event-scoped scanner passes (a link that lets a volunteer scan for one event without an account) are not in this draft and are a candidate for later.

---

## 11. Internal gRPC calls

| Service | Call | Called by | Purpose | Phase |
|---|---|---|---|---|
| `payment.v1.PaymentService` | `InitiatePayment` | `ticketing` | Start a payment for an order; returns the provider payment URL. Idempotent by key. | P2 |
| `payment.v1.PaymentService` | `GetPayment` | `ticketing` | Read a payment's current state (used by recovery jobs). | P2 |
| `payment.v1.PaymentService` | `RequestRefund` | `ticketing` | Refund an order item. Idempotent per order item. | P2 |
| `core.v1.UserDirectoryService` | `GetContacts` | `notification` | Email, language, and optional Telegram ID for a batch of user IDs (contact data is never put in events). | P4 |

Only these are synchronous. Everything else between services is an event. Internal gRPC endpoints and the JWKS endpoint are never routed through the gateway.

---

## 12. Events on RabbitMQ

38 events, all in the standard envelope (id, type, source, time, subject, schema_version, correlation_id, data). The routing key is the producer plus the event type, for example `payment.payment.succeeded`.

| Producer | Event | Consumers | Phase |
|---|---|---|---|
| `core` | `user.created` | notification | P1 |
| `core` | `user.updated` | discovery, notification | P1 |
| `core` | `user.deleted` | ticketing, discovery, notification, payment | P3 |
| `core` | `organization.created` | ticketing, discovery | P1 |
| `core` | `organization.updated` | ticketing, discovery | P1 |
| `core` | `organization.member_changed` | ticketing, payment | P1 |
| `core` | `organization.verification_changed` | ticketing, payment | P2 |
| `core` | `organization.suspended` | ticketing, discovery | P3 |
| `core` | `event.published` | ticketing, discovery, notification | P1 |
| `core` | `event.updated` | ticketing, discovery, notification | P1 |
| `core` | `event.closed` | ticketing, discovery | P1 |
| `core` | `event.completed` | ticketing, notification | P3 |
| `core` | `event.cancelled` | ticketing, discovery, notification | P1 |
| `core` | `follow.created` | discovery, notification | P1 |
| `core` | `follow.deleted` | discovery | P1 |
| `ticketing` | `registration.submitted` | notification | P1 |
| `ticketing` | `registration.decided` | notification | P1 |
| `ticketing` | `registration.confirmed` | notification, discovery | P1 |
| `ticketing` | `registration.cancelled` | notification, discovery | P1 |
| `ticketing` | `registration.promoted` | notification | P3 |
| `ticketing` | `hold.created` | metrics only | P2 |
| `ticketing` | `hold.expired` | metrics only | P2 |
| `ticketing` | `order.created` | metrics only | P2 |
| `ticketing` | `order.confirmed` | notification, discovery | P2 |
| `ticketing` | `order.expired` | notification | P2 |
| `ticketing` | `order.failed` | notification | P2 |
| `ticketing` | `ticket.issued` | notification | P1 |
| `ticketing` | `ticket.checked_in` | discovery, notification | P1 |
| `ticketing` | `refund.requested` | payment | P2 |
| `ticketing` | `certificate.issued` | notification | P3 |
| `ticketing` | `review.submitted` | discovery, notification | P3 |
| `ticketing` | `announcement.requested` | notification | P4 |
| `payment` | `payment.initiated` | metrics only | P2 |
| `payment` | `payment.succeeded` | ticketing | P2 |
| `payment` | `payment.failed` | ticketing | P2 |
| `payment` | `refund.succeeded` | ticketing, notification | P2 |
| `payment` | `refund.failed` | ticketing | P2 |
| `payment` | `payout.recorded` | notification | P2 |

Contact details and secrets (login codes, invitation tokens) are never carried in events. `notification` fetches contacts through `core.v1.UserDirectoryService.GetContacts`; `core` sends secret-bearing emails itself.

---

## 13. Example payloads

**Error**

```json
{
  "type": "sold_out",
  "title": "Ticket type sold out",
  "status": 409,
  "detail": "No seats left for ticket type 7c1b...",
  "correlation_id": "b3f2..."
}
```

**Request a login code** `POST /v1/auth/login-codes`

```json
// request
{ "email": "abebe@example.com" }

// response 202 (same whether or not the email has an account)
{ "status": "sent", "expires_in_seconds": 600 }
```

**EventSummary** (used in lists and embedded in other responses)

```json
{
  "id": "e91c...",
  "slug": "intro-to-backend-bootcamp",
  "title": "Intro to Backend Bootcamp",
  "status": "published",
  "starts_at": "2027-01-10T06:00:00Z",
  "ends_at": "2027-01-10T12:00:00Z",
  "timezone": "Africa/Addis_Ababa",
  "city": "Adama",
  "format": "in_person",
  "cover_image": { "thumb": "https://.../t.jpg", "card": "https://.../c.jpg", "full": "https://.../f.jpg" },
  "price_summary": { "is_free": true, "from": null },
  "organization": { "id": "o12a...", "slug": "csec-astu", "name": "CSEC ASTU", "logo_url": "https://...", "verified": true }
}
```

**Organization page** `GET /v1/organizations/csec-astu`

```json
{
  "id": "o12a...",
  "slug": "csec-astu",
  "name": "CSEC ASTU",
  "description": "Computer science and engineering club at ASTU",
  "logo_url": "https://...",
  "verified": true,
  "follower_count": 412,
  "upcoming_count": 3,
  "featured_event": { "...": "an EventSummary: the soonest upcoming event, or the latest past one if none is upcoming" },
  "my_follow": false
}
```

The page's **See more events** button calls `GET /v1/organizations/csec-astu/events?when=upcoming&limit=10` and follows `next_cursor`.

**Register for an event** `POST /v1/events/{eventId}/registrations` (header `Idempotency-Key: 5d2e...`)

```json
// request
{
  "ticket_type_id": "7c1b...",
  "answers": [
    { "question_id": "q1", "value": "Computer Science" },
    { "question_id": "q2", "value": "I want to learn backend development" }
  ]
}

// response 201 (approval mode)
{
  "id": "9a47...",
  "status": "submitted",
  "event_id": "e91c...",
  "order": null,
  "ticket": null
}

// response 201 (paid ticket)
{
  "id": "9a47...",
  "status": "pending_payment",
  "order": {
    "id": "0c33...",
    "total": { "amount_minor": 15000, "currency": "ETB" },
    "hold_expires_at": "2027-01-10T09:15:00Z",
    "payment_url": "https://pay.example/checkout/abc"
  },
  "ticket": null
}
```

**Ticket types** `GET /v1/events/{eventId}/ticket-types`

```json
{
  "items": [
    { "id": "7c1b...", "name": "General", "price": { "amount_minor": 0, "currency": "ETB" }, "availability": "few_left" }
  ]
}
```

**Ticket** `GET /v1/tickets/{id}`

```json
{
  "id": "a1d9...",
  "event_id": "e91c...",
  "holder_name": "Abebe K.",
  "status": "valid",
  "qr_token": "<ed25519-signed token>"
}
```

**Sync offline scans** `POST /v1/events/{eventId}/checkins/batch`

```json
// request
{
  "device_id": "scanner-04",
  "scans": [
    { "qr_token": "<token>", "scanned_at": "2027-01-10T08:02:11Z", "session_id": null }
  ]
}

// response 200
{ "accepted": 1, "duplicates": 0, "rejected": [], "conflicts": 0 }
```

**Event: `payment.payment.succeeded`**

```json
{
  "id": "6f0a...",
  "type": "payment.payment.succeeded",
  "source": "payment-service",
  "time": "2027-01-10T09:03:40Z",
  "subject": "payment:51be...",
  "schema_version": 1,
  "correlation_id": "b3f2...",
  "data": { "payment_id": "51be...", "order_id": "0c33...", "amount_minor": 15000, "currency": "ETB" }
}
```

---

## 14. Open questions

1. **Quantity per registration.** One active registration per user per event, so this draft assumes quantity is always 1. Group tickets (buying for friends) would change the paid flow.
2. **Telegram webhook vs polling.** Webhook mode adds a second inbound webhook. Long polling avoids it. Only matters if Telegram is added as a channel.
3. **Image uploads and resizing.** `POST /v1/uploads/presign` assumes S3-compatible storage, and image variants need a resizing step. Neither provider is chosen.
4. **Reviews live in `ticketing`** because they depend on verified check-ins. `AGENTS.md` does not list reviews under `ticketing` yet.
5. **Interests and saves live in `discovery`; follows live in `core`.** This matches `AGENTS.md`, but the product PRD table listed follows under discovery.
6. **Membership data in other services.** `ticketing` and `payment` learn who is staff from `organization.member_changed` events (a local copy), not from JWT claims, so removed staff lose access promptly.
7. **Token storage in the browser.** Cookie-based refresh token is proposed; confirm once the deployment domains are known.
8. **Scanner passes for volunteers.** Invitations cover staff and check-in members. An event-scoped scanner pass would avoid accounts for one-day volunteers. Add later?
9. **Frontend design.** The screens in section 4 come from what has been discussed (organization home page, PWA, offline scanner). Further design decisions may add or change endpoints.
10. **Admin roles.** One platform admin role is assumed. Separate moderator and finance roles are not designed.

---

## 15. Documents that need syncing

- `PRD.md`: remove `pending_review` and first-time event approval (EVT lifecycle, ADM-1, flow 8.1); replace phone OTP (AUTH-1) and SMS channel (NTF-1) with email codes; add invitations, organization verification for paid tickets, and the organization home page fields.
- `PRD-engineering.md`: update the notification channel notes, the secret-bearing email rule, and the new event `organization.verification_changed`.
- `AGENTS.md`: remove the fake OTP provider note and first-time organizer approval from P1; add the mailer library and the secret-in-events rule.

