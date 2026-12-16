# Event Discovery, Registration & Ticketing Platform: MVP PRD

**Status:** Draft v0.2 (pre-build)
**Date:** 1 December 2026
**Owner:** Miki
**Working name:** TBD
**Market assumption:** Ethiopia, starting with campus and club events in one community (beachhead to be confirmed in Phase 0)
**Companion document:** `PRD-engineering.md` (architecture, payments, concurrency, infrastructure)
**Source:** Narrowed from *Event Marketplace Product Brief v1.0*; this PRD covers Phase 1 only.

---

## 0. Changes since v0.1

1. **Positioning added (section 3)** after comparing against Luma, which ALX uses for registration and check-in. The product no longer competes on basics (pages, QR codes, waitlists in general); it focuses on what Luma likely does not serve locally: local payments, applicant selection for oversubscribed programs, portable verified attendance and certificates, and Telegram-first communication.
2. **Beachhead is explicit:** campus and club programs (bootcamps, hackathons, tech fests, contests), starting with organizations the owner can already reach.
3. **New requirements:** custom registration questions, approval and selection workflow, waitlist with auto-promotion, multi-session events with per-session attendance, certificates with public verification, attendee attendance history, add-to-calendar and subscribable organizer calendars, vanity URLs, all-in transparent pricing, promo codes and early-bird tiers.
4. **Roadmap reordered:** organizer value (registration, selection, check-in, certificates) now comes before the ranked feed and paid tickets, because the feed needs a catalog and the beachhead is dominated by free events.
5. **Phase 0 expanded** into a concierge pilot and a no-pitch research plan.
6. **Platform strategy added (section 10):** mobile-first web/PWA plus Telegram; native app only after defined triggers.
7. **Risks and open questions updated** with Luma as a free substitute and items that still need verification.

---

## 1. Summary

A mobile-first web platform where organizers run registration, selection, check-in, and attendance records for events and programs, and where attendees discover events matched to their preferences, register or buy tickets, and build a verified attendance history.

**Deliberately not in this MVP:** service-provider and venue marketplaces, sponsorship matching, event-planning workspace (budgets, tasks), social graph (groups, invitations), paid organization tiers, and machine-learning recommendations.

**Core loop being tested:**
Organizer publishes an event or program → attendees find it (link, Telegram, or feed) → organizer selects or approves registrants → attendees attend and are checked in per session → certificates and verified attendance are issued → organizer runs the next event, and attendees return.

---

## 2. Goals and non-goals

### 2.1 Goals
1. Prove organizers will run real events on the platform and come back for a second one.
2. Prove the platform solves a problem organizers still work around outside general tools (selection, attendance records, certificates, local payments, Telegram communication).
3. Collect trustworthy attendance data (verified check-ins) as the foundation for reputation and later ML.
4. Prove preference-based discovery gets attendees to save and RSVP at a better rate than a chronological list.
5. Validate that paid ticketing works end to end with one local payment provider.

### 2.2 Non-goals (Phase 1)
- Marketplace for venues, caterers, photographers, equipment, or sponsors.
- Commission on anything other than paid tickets.
- Native mobile apps.
- Learned recommendation models, collaborative filtering, vector search.
- Reputation scores that affect ranking or enforcement.
- Enterprise workspaces, approval workflows between team members, white-labeling.
- Guest CRM and segmentation, memberships, third-party integrations (Zapier, Slack), embeds, and a paid "Plus"-style tier.

---

## 3. Positioning and competitive context

### 3.1 What exists
- **Luma** (used by ALX for registration and check-in). Per its published materials, the free plan covers unlimited events and guests, check-in manager roles, and up to 5,000 invites/newsletters per week. It supports approval-required registration, waitlists, QR check-in, and a guest CRM. Paid tickets run through the organizer's own Stripe account, with a 5% platform fee on the free plan or 0% on a paid plan (USD pricing).
- **Forms plus Telegram plus spreadsheets**, the default for many campus and community organizers.
- **Local ticketing and event platforms** operating in Ethiopia; their current status and pricing must be re-verified in Phase 0.

### 3.2 Where we do not compete
Basic event pages, QR tickets, generic waitlists, and email blasts. Luma is free and polished; "slightly better registration" is not a reason to switch.

### 3.3 Where we aim to be different (hypotheses to validate)

| Wedge | Why it might matter | Status |
|---|---|---|
| **Local payments for paid events** | Luma's paid tickets depend on Stripe. Third-party sources suggest Stripe does not currently serve Ethiopian-registered businesses, and Stripe's own pages found list Ethiopia only for tax calculation. If true, paid events by local organizers are poorly served. | **Unverified.** Confirm with Stripe and test with organizers. Our own provider also needs eligibility checks. |
| **Applicant selection for oversubscribed programs** | Bootcamps and hackathons can receive several times more applicants than seats. Luma offers approval, but no applicant ranking was found. | Hypothesis; validate in interviews. |
| **Portable verified attendance and certificates** | Attendance records that follow a person across organizers; certificates with public verification. | Hypothesis. Luma's guest CRM appears organizer-centric. |
| **Telegram- and SMS-first communication** | Reminders, tickets, and digests where users actually read them. Luma invites are email-based. | Hypothesis; confirm channel in Phase 0. |
| **Local discovery by preference** | A feed tuned to a user's interests in their city. | Unverified how Luma's discovery performs for Addis; check directly. |
| **Offline check-in** | Venues often have unreliable connectivity. | Unverified whether Luma's scanner works offline; test at an event. |

### 3.4 Implication
Lead with organizer operations in programs and campus events; treat discovery as a growing benefit, not the opening pitch.

---

## 4. Problem and hypotheses

These are **hypotheses to validate in Phase 0**, not established facts.

| # | Hypothesis | How to validate |
|---|---|---|
| H1 | Attendees find events through scattered social posts and miss relevant ones. | Interviews; ask how they found their last 3 events. |
| H2 | Organizers lack a simple way to register, verify, and count real attendance. | Interviews; observe current workflow. |
| H3 | Organizers want to re-reach past attendees and currently cannot. | Ask what they do with attendee lists after an event. |
| H4 | Preference-based ranking beats chronological listing on save and RSVP rate. | In-product A/B test with a chronological holdout. |
| H5 | Organizers or attendees will pay for ticketing through the platform. | Pilot paid events; measure completion and willingness to pay the fee. |
| H6 | Paid events by local organizers are poorly served by existing tools because of payment constraints. | Ask organizers how they collect payment today; verify Stripe availability. |
| H7 | Oversubscribed programs spend significant time selecting participants manually. | Ask for the last selection process, time spent, and tools used. |
| H8 | Organizers and attendees value verified attendance records and certificates. | Ask how certificates are produced today; test a pilot. |
| H9 | Telegram or SMS reaches target users better than email. | Compare open and response rates in a pilot. |

---

## 5. Users

### 5.1 Attendee / applicant
Discovers events, saves, applies or registers, buys tickets, checks in, receives certificates, reviews, and keeps an attendance history.

### 5.2 Organizer
Anyone publishing events: a solo promoter, club committee, company team, or university department. Every organizer operates through an **organization** (section 6). A solo organizer is a single-member organization.

### 5.3 Check-in staff
A member of an organization with permission only to scan tickets and view the attendee list for assigned events.

### 5.4 Platform admin
Internal user who verifies organizations for paid events, handles post-publish event takedowns and reports, and handles refunds or disputes.

---

## 6. Account and organization model

### 6.1 Structure
- **User:** an individual person.
- **Organization:** the publishing entity for events. One user can belong to several organizations.
- **Membership roles (MVP):** `owner`, `staff`, `checkin`. Stored as a simple role field, not a full permissions system.

### 6.2 Rules
- When a user creates their first event, the system **auto-creates a single-member organization** and calls it an "organizer profile" in the UI. Users are never asked to "upgrade."
- Every organization gets a **free public profile page** and a custom URL slug.
- Authorization is organization-scoped: members of one organization never access another's private data.
- No paid organization tier in Phase 1. Revisit after real usage shows what organizations ask for (section 16).

---

## 7. Functional requirements

Priority: **P0** = required for launch, **P1** = launch if time allows, **P2** = fast follow.

### 7.1 Authentication and onboarding

| ID | Requirement | Priority |
|---|---|---|
| AUTH-1 | Sign up and log in with email 6-digit login code (`/v1/auth/login-codes`) and/or Google; optional Telegram deep-link account linking for notifications if the Telegram channel is enabled. | P0 |
| AUTH-2 | Onboarding collects city and selects interests from a fixed category list (minimum 3). | P0 |
| AUTH-3 | Users can edit interests, city, and notification channels at any time. | P0 |
| AUTH-4 | Optional preference inputs: preferred days, price range, format (in person / online). | P1 |

### 7.2 Organizations and profile pages

| ID | Requirement | Priority |
|---|---|---|
| ORG-1 | Auto-create an organization on first event creation (section 6.2). | P0 |
| ORG-2 | Organization can be renamed and given a logo, description, and a custom URL slug. Public org page shows `verified`, `featured_event`, `upcoming_count`, `follower_count`, and upcoming/past events. | P0 |
| ORG-3 | Public profile page lists upcoming and past events and a verified review summary (once reviews are added). | P0 |
| ORG-4 | Owner can invite members by email (`organization_invitations` with preview/accept/revoke) and assign `staff` or `checkin`. | P0 |
| ORG-5 | Attendees can **follow** an organization. Follows are a feed signal and enable notifications for new events. | P0 |
| ORG-6 | Subscribable organizer calendar feed (`.ics` URL) of upcoming events. | P1 |

### 7.3 Event management (organizer)

| ID | Requirement | Priority |
|---|---|---|
| EVT-1 | Create event: title, description, category and tags, date and time, duration, cover image, format (in person / online / hybrid). | P0 |
| EVT-2 | Location is a free-text address with optional map pin. Venue is **not** a marketplace entity. Online events take a link revealed only to confirmed attendees. | P0 |
| EVT-3 | Capacity with a hard limit; applies to confirmed registrations only. | P0 |
| EVT-4 | Ticket types: free and paid, multiple tiers per event, per-type quantity, sales window. | P0 (free), P0 (paid, gated on payments milestone) |
| EVT-5 | Save as draft, preview, publish. | P0 |
| EVT-6 | Edit a published event. Changes to date, time, or location notify registrants. | P0 |
| EVT-7 | Cancel event. Notifies registrants and triggers refunds for paid tickets. | P0 |
| EVT-8 | Duplicate a past event as a template. | P1 |
| EVT-9 | Refund and cancellation policy text is required for paid events. | P0 |
| EVT-10 | Announcements: organizer can message all registrants of an event. | P0 |
| EVT-11 | Attendee list view and CSV export (name, ticket type, status, check-in time, registration answers). | P0 |
| EVT-12 | Custom URL slug for each event, with a shareable link and Open Graph preview. | P0 |
| EVT-13 | "Add to calendar" links (`.ics` and Google Calendar) on event pages and confirmations. | P0 |
| EVT-14 | **Multi-session events:** one event (for example a bootcamp) contains several sessions with their own date, time, and location, under a single registration. | P1 |

### 7.4 Registration, approval, and selection

| ID | Requirement | Priority |
|---|---|---|
| REG-1 | Organizer-defined registration questions (short text, long text, single and multiple choice, number; required or optional). | P0 |
| REG-2 | Registration modes per event: **open** (instant confirmation), **approval required**, and **application with selection**. | P0 (open, approval), P1 (selection) |
| REG-3 | Approval queue: approve, reject, or waitlist individually or in bulk; applicants are notified of the outcome. | P0 |
| REG-4 | **Selection tools:** sort, filter, tag, and shortlist applications by answers, set a target number of seats, and export the shortlist. Weighted rubric scoring is a later addition. | P1 (basic), P2 (rubric) |
| REG-5 | **Waitlist with auto-promotion:** when a seat opens, the next person is promoted and notified, with a time-limited claim window. | P1 |
| REG-6 | One active registration per user per event. | P0 |
| REG-7 | Registration answers are visible only to organization members; a clear notice tells applicants what organizers can see. | P0 |
| REG-8 | Optional eligibility rule: require a minimum verified attendance on a prior program of the same organization. | P2 |

### 7.5 Event lifecycle

| State | Meaning |
|---|---|
| `draft` | Private; only organization members can see it (only `draft` events that were never published can be deleted). |
| `published` | Public immediately on publish; registration open unless closed or sold out. Reviewed post-publish by admins. |
| `closed` | Public; registration closed, event not yet over. |
| `completed` | Event has ended; reviews and certificates available. |
| `cancelled` | Cancelled; visible with a notice; refunds processed for paid tickets. |

Registration status per attendee: `applied → approved | waitlisted | rejected → confirmed → checked_in | no_show | cancelled`. A date or location change on a `published` event is an edit that triggers notifications, not a separate state.

### 7.6 Discovery and feed

| ID | Requirement | Priority |
|---|---|---|
| DSC-1 | Home feed of upcoming events ranked by the v1 ranker (section 9). | P0 |
| DSC-2 | Search by keyword with filters: category, date range, city, price, format. | P0 |
| DSC-3 | Each recommended event shows a short reason label (for example, "Matches your interest in Technology"). | P0 |
| DSC-4 | Users can dismiss ("not interested") an event or category. | P1 |
| DSC-5 | Event page: details, organizer, location, ticket types, policies, review summary, share button. | P0 |
| DSC-6 | Shareable event links render well on Telegram and social apps (Open Graph). | P0 |
| DSC-7 | Save and unsave events; "My events" with saved, registered, and past tabs. | P0 |
| DSC-8 | A holdout group (size TBD) sees a chronological feed for A/B comparison (H4). | P0 |

### 7.7 Ticketing

| ID | Requirement | Priority |
|---|---|---|
| TKT-1 | Confirmed free registration creates a ticket with a unique QR code. | P0 |
| TKT-2 | Paid purchase: select ticket type and quantity, pay through the integrated provider, receive a ticket after server-side payment confirmation. | P0 (milestone M4) |
| TKT-3 | Ticket viewable in the app and downloadable as an image or PDF; the QR is also sent through the user's chosen channel. | P0 |
| TKT-4 | Inventory held for a short, configurable window during checkout and released if payment is not completed. | P0 |
| TKT-5 | Attendee can cancel a free registration anytime. Paid refunds follow the event's refund policy. | P0 |
| TKT-6 | Redirect-only success must **never** issue a ticket. Issue tickets only after verifying payment with the provider and validating webhook authenticity. Webhook processing is idempotent. | P0 |
| TKT-7 | Duplicate-scan protection: a ticket checks in once; repeat scans show the original check-in time. | P0 |
| TKT-8 | Promo codes and time-boxed early-bird tiers. | P1 (M4) |
| TKT-9 | Pay-what-you-want or donation pricing with a suggested amount and minimum. | P2 |

### 7.8 Paid ticket readiness rules

An organization can enable paid tickets on an event only if date, time, and location (or online access plan) are confirmed; capacity and ticket types are configured; a refund and cancellation policy is written; payout details are on file; and the organization has been **verified** by a platform admin (`verified = true`, emitting `organization.verification_changed`).

### 7.9 Payments and settlement

| ID | Requirement | Priority |
|---|---|---|
| PAY-1 | Integrate **one** payment provider after verifying it supports the legal entity, settlement country, payment methods, refunds, and payouts. Candidates are evaluated in Phase 0; availability is not assumed. | P0 (M4) |
| PAY-2 | Record orders, order items, provider transactions, platform fee, and organizer payable separately. | P0 |
| PAY-3 | Initial payouts to organizers are manual and recorded in a payouts table; a full double-entry ledger is deferred. | P0 |
| PAY-4 | Platform fee is configurable per event or organization. Rate and who pays it are decided after validation. | P0 |
| PAY-5 | Refund flow for cancelled events and approved refund requests, with a reversal record. | P0 |
| PAY-6 | Free events carry no fee. | P0 |
| PAY-7 | **All-in transparent pricing:** buyers see the final amount including fees; organizers choose to absorb fees or pass them on. | P0 (M4) |

### 7.10 Check-in and attendance

| ID | Requirement | Priority |
|---|---|---|
| CHK-1 | QR scanner in the web app for `owner`, `staff`, and `checkin` roles. | P0 |
| CHK-2 | **Offline-capable check-in:** staff download the event's ticket list beforehand and scan without connectivity; scans sync on reconnect. | P0 |
| CHK-3 | Manual check-in by name or email as a fallback. | P0 |
| CHK-4 | Live count of checked-in vs. registered. | P1 |
| CHK-5 | Conflict handling when two offline devices scan the same ticket: earliest valid timestamp wins, duplicate flagged. | P1 |
| CHK-6 | **Per-session check-in** for multi-session events, with an attendance percentage per registrant. | P1 |

### 7.11 Certificates and attendance record

| ID | Requirement | Priority |
|---|---|---|
| CRT-1 | Organizer can issue certificates of attendance to checked-in attendees, optionally requiring a minimum percentage of sessions attended. PDF with a unique verification code. | P1 |
| CRT-2 | Public certificate verification page showing only name, event, organization, and date. | P1 |
| CRT-3 | "My attendance" page for each user listing verified events across organizers; private by default, with optional sharing. | P1 |
| CRT-4 | Organizers may see an applicant's verified attendance count and rate (not the list of events or organizers) as a selection signal, only with the applicant's consent. | P2 |

### 7.12 Notifications

| ID | Requirement | Priority |
|---|---|---|
| NTF-1 | Channels: in-app, **email** (baseline), and optionally a **Telegram bot** and web push. Decide Telegram scope based on reach and reliability (H9). | P0 |
| NTF-2 | Transactional: registration outcome, ticket delivery, reminders, event changes, cancellation, refund status, waitlist promotion. | P0 |
| NTF-3 | Discovery: new events from followed organizations; optional weekly digest of recommended events. Opt-in with easy unsubscribe. | P1 |
| NTF-4 | Users control channels and frequency in settings. | P0 |
| NTF-5 | If Telegram is chosen: account linking by deep link; tickets, reminders, and digests delivered by the bot. | P1 |

### 7.13 Verified reviews

| ID | Requirement | Priority |
|---|---|---|
| REV-1 | Only attendees with a **verified check-in** can review an event. | P0 |
| REV-2 | Overall rating (1–5), optional ratings for "organization" and "accuracy of advertised information," optional text. | P0 |
| REV-3 | Organizer can post one public response per review. | P0 |
| REV-4 | Report button on every review; reported reviews enter an admin queue. | P0 |
| REV-5 | Display review count and rating distribution. **No composite trust score** and no ranking effect in Phase 1. | P0 |
| REV-6 | Legitimate negative reviews are never removed because an organizer disputes them; removal only for policy violations. | P0 |

### 7.14 Admin and moderation

| ID | Requirement | Priority |
|---|---|---|
| ADM-1 | Post-publish event review queue (newest first, flagged first) with ability to unpublish. | P0 |
| ADM-2 | Review queue for reported events, organizations, and reviews; organization verification queue for paid tickets. | P0 |
| ADM-3 | Unpublish an event, suspend an organization, and refund orders, all recorded in an audit log. | P0 |
| ADM-4 | Basic search of users, events, orders. | P0 |
| ADM-5 | Dashboard of platform health metrics (section 13). | P1 |

### 7.15 Behavioral event logging (ML foundation)

| ID | Requirement | Priority |
|---|---|---|
| LOG-1 | Log impressions (with feed position), views, searches, saves, shares, follows, dismissals, applications, RSVPs, purchases, and check-ins using a common event envelope. | P0 |
| LOG-2 | Keep business state (orders, tickets, check-ins) separate from behavioral events. | P0 |
| LOG-3 | Log only what is needed for defined purposes; document retention and deletion; support user data deletion. | P0 |
| LOG-4 | Attendee behavior is never sold or shared with third parties in identifiable form. | P0 |

```json
{
  "event_id": "uuid",
  "event_type": "event_saved",
  "occurred_at": "ISO-8601 timestamp",
  "user_id": "uuid",
  "entity_type": "event",
  "entity_id": "uuid",
  "session_id": "uuid",
  "source": "home_feed",
  "metadata": { "position": 3, "ranker_version": "v1", "variant": "ranked" },
  "schema_version": 1
}
```

---

## 8. Key user flows

### 8.1 Organizer running an oversubscribed program
1. Signs up, creates the event; an organization is auto-created.
2. Sets registration mode to application with selection, adds questions, sets a target number of seats and an optional waitlist.
3. Event publishes immediately (`published`) and enters the post-publish admin review queue.
4. Shares the link on Telegram; applications arrive.
5. Filters, tags, and shortlists applicants; approves in bulk; rejected and waitlisted applicants are notified.
6. On each session day: downloads the offline list and scans tickets per session.
7. After the program: issues certificates to attendees who met the attendance threshold, reads reviews, duplicates the event for the next intake.

### 8.2 Attendee
1. Opens a shared link or the feed, signs up, picks city and interests.
2. Registers or applies; gets the outcome by the chosen channel; receives a QR ticket.
3. Adds the event to their calendar, gets reminders, attends, is scanned in.
4. Receives a certificate and sees the event in "My attendance"; is prompted to review.

---

## 9. Recommendation approach (v1: rules, not ML)

**Principle:** a transparent weighted ranker now; ML later, only if the A/B test shows ranking matters and data volume supports it.

### 9.1 Candidate selection
Published, upcoming events in the user's city (plus online events), excluding events the user dismissed or already registered for.

### 9.2 Score
Weighted sum of normalized signals (weights are config, tuned by hand at first): interest match, time fit, price fit, distance, organizer affinity (follow or past attendance), freshness, and light social proof (saves and RSVPs, normalized and capped).

### 9.3 Re-ranking
Diversity (avoid one category or organizer filling the feed) and exploration (reserve a small share of slots for new events and organizers).

### 9.4 Cold start
New users are ranked from onboarding interests only. New events receive exploration slots plus category and tag match.

### 9.5 Evaluation
A holdout group sees a chronological feed. Compare save rate, RSVP rate, and RSVP-to-check-in rate; track coverage and category diversity. Every logged impression carries `ranker_version` and `variant`.

### 9.6 Later
Learned weights, collaborative filtering, and embeddings, only when justified by data and the A/B results.

---

## 10. Platform strategy

- **Phase 1:** responsive, mobile-first web app (PWA) with email notifications as baseline (plus optional web push / Telegram bot later). Event pages must work as plain shared links, since many users will arrive from Telegram or social posts and should never be forced to install an app.
- **Offline check-in** is the one capability to test early on the low-end Android devices staff will use. If browser storage proves unreliable, a native scanner for organizers is the first native component.
- **Native attendee app** is considered only after launch triggers defined by the team (for example repeat attendance and push opt-in rate), with thresholds set before launch. If triggered, React Native with Expo reuses the existing TypeScript skills and API layer; wrapping the PWA for the Play Store is a cheaper intermediate step.

---

## 11. Non-functional requirements

- **Mobile-first, low-bandwidth friendly:** compressed images, light pages, usable on slow connections.
- **Offline check-in** (CHK-2) is a launch requirement.
- **Localization:** English at launch with a text layer ready for Amharic and Afaan Oromo; confirm launch languages in Phase 0.
- **Security:** organization-scoped authorization, input validation, rate limiting on OTP and purchase endpoints, secure webhook verification, signed and unique QR payloads, audit log for sensitive actions.
- **Privacy:** data minimization; consent for marketing notifications; registration answers visible only to organization members; no sharing of attendee data with third parties; user export and deletion. Some programs may include participants under 18 (for example high-school programs), so a minimal-data approach and a guardian-consent policy for such events must be defined, ideally with legal advice.
- **Certificates:** verification pages expose only the minimum identifying data; certificate codes are unguessable.
- **Reliability:** payment and ticket issuance paths are idempotent and recoverable; provider transactions reconciled regularly.
- **Performance targets:** set after Phase 0 from expected event sizes (not guessed here).
- **Accessibility:** accessibility information on event pages; basic contrast and keyboard standards.

---

## 12. Architecture and data model

Detailed architecture, services, queues, caches, payment handling, and concurrency controls are defined in `PRD-engineering.md`. For the product MVP:

- Start from clear module boundaries (identity and organizations, events, registration and ticketing, payments, notifications, discovery) so modules can later run as separate services as the engineering PRD describes.
- One PostgreSQL database per deployable unit; no cross-module table access.

### 12.1 Initial tables (about 25)

| Domain | Tables |
|---|---|
| Identity | `users`, `auth_identities`, `email_login_codes`, `refresh_tokens`, `organizations`, `organization_members` (role field), `organization_invitations`, `organization_follows` |
| Events | `events`, `event_sessions`, `event_categories`, `event_tags`, `event_tag_assignments` |
| Registration | `registration_questions`, `registrations`, `registration_answers`, `waitlist_entries` |
| Ticketing | `ticket_types`, `orders`, `order_items`, `payments`, `tickets`, `check_ins`, `refunds`, `payouts`, `promo_codes` |
| Discovery | `user_interests`, `organization_follows`, `event_saves`, `interaction_events` |
| Trust | `reviews`, `review_responses`, `reports`, `certificates` |
| Platform | `notifications`, `audit_logs`, `webhook_events`, `idempotency_keys` |

Deferred: granular RBAC permission tables, groups, provider and sponsorship tables, double-entry ledger accounts, reputation tables, workspaces.

### 12.2 Key constraints
- A ticket belongs to exactly one order item (or one confirmed free registration) and has at most one check-in per session.
- Inventory and seats are decremented with a transactional hold to prevent overselling.
- Webhook events are stored and processed idempotently by provider event ID.
- Financial records are append-only; corrections are made through reversal records.
- One active registration per user per event.

---

## 13. Success metrics

Thresholds are set by the team **before launch**; none are assumed here.

**Supply (organizers)**
- Events published; share of organizers who run a second event.
- Time from starting an event to publishing it.
- Time to select participants for an oversubscribed program, compared with the previous method.
- Approval turnaround for first-time events.

**Demand (attendees)**
- Feed-to-event-view and event-view-to-registration conversion.
- Repeat attendance (attending a second event).
- Share of registrations from the feed vs. direct shared links.

**Attendance and trust**
- Registration-to-check-in rate; multi-session completion rate.
- Certificates issued; certificate verification views.
- Review rate among checked-in attendees; report and refund rates.
- Waitlist fill rate.

**Ranking (H4)**
- Save rate and RSVP rate: ranked vs. chronological holdout.

**Ticketing (H5)**
- Checkout completion rate; refund rate; payout turnaround.

**Communication (H9)**
- Open and response rate by channel (Telegram, SMS, email).

---

## 14. Phase 0 and milestones

### 14.1 Phase 0: validation and concierge pilot

**Research (no pitch):** interview roughly 10 organizers and 10 attendees across other university clubs, community-run hackathon and bootcamp hosts, and hubs. Ask about their last events: how people registered, how participants were chosen, how check-in worked, what they use outside their main tool, what went wrong, and what they do with attendee lists afterwards. Do not describe the product or its features. Attend several events as a participant to observe registration and check-in directly.

**Concierge pilot:** run the next event the owner controls with a form plus a Telegram channel, manual selection, and manual preference-tagged digests. Record registrations, show-up rate, selection time, and digest open and response rates.

**Verification tasks:**
- Confirm Stripe availability for Ethiopian organizers and shortlist local payment providers with eligibility checks (entity, settlement, refunds, payouts).
- Check what Luma and local platforms do today: offline check-in, discovery for Addis, applicant ranking, and per-organizer vs. cross-organizer attendance records.
- Re-verify competitor status and pricing from current sources.
- Choose the first city or community, the first event category, the notification channel, and launch languages.

**Pass/fail thresholds:** written down before the pilot runs.

### 14.2 Milestones

Dates are TBD pending team capacity.

| Milestone | Scope | Exit criteria |
|---|---|---|
| **M0: Validation** | Section 14.1. | Beachhead chosen; committed pilot organizers; thresholds written. |
| **M1: Organizer core** | Auth (email login codes + Google), organizations, email invitations, events, slugs, calendar links, registration questions, approval queue, free RSVP and QR tickets, attendee list and export, offline check-in, post-publish moderation queue. P1 if time: waitlist with auto-promotion, basic selection tools. | A real program runs end to end from application to check-in. |
| **M2: Programs and attendance** | Multi-session events, per-session check-in, certificates with verification, "My attendance" page, announcements. | A multi-session program issues verified certificates. |
| **M3: Preferences, feed, and messaging** | Onboarding interests, follows, ranked feed with reason labels, search and filters, event logging, chronological holdout, email and optional Telegram notifications. | Feed live; interactions logged with variant. |
| **M4: Paid tickets** | Payment provider integration, orders, hold-and-release inventory, webhook verification, refunds, manual payouts, all-in pricing, promo codes and early-bird tiers. | A paid pilot event completes and settles correctly. |
| **M5: Reviews and polish** | Verified reviews, organizer responses, reporting, organizer analytics, digest tuning. | Reviews appear only for checked-in attendees. |

**Why this order:** organizers are the supply and the beachhead is dominated by free, program-style events. The differentiators most likely to matter early (selection, attendance, certificates) come first; the feed needs a catalog; paid tickets wait until payment eligibility is verified and organizers are already active.

---

## 15. Risks and open questions

| Risk or question | Mitigation or next step |
|---|---|
| Luma is a free, polished substitute for free events. | Do not compete on basics; validate wedges in section 3.3; track what organizers do outside Luma. |
| Existing local platforms already operate in Ethiopia. | Re-verify status and pricing in Phase 0; focus on organizer operations for programs plus local payments if confirmed. |
| Stripe gap for local organizers is unverified. | Confirm directly; shortlist local providers; keep paid tickets after M3. |
| Selection and certificates may not matter as much as assumed. | Test in the concierge pilot before building M2. |
| Many events are free, so ticket revenue may be small. | Treat free events as first-class; validate willingness to pay before committing to fee-based revenue. |
| Cold start: too few events for meaningful recommendations. | Narrow beachhead; recruit organizers before opening the feed publicly. |
| Applicant data sensitivity, including possible minors. | Minimal data collection, visible-to-organizers notice, consent policy for under-18 programs. |
| Offline check-in reliability in browsers; QR duplication. | Test on low-end Android devices; signed unique QR payloads; first-scan-wins rule. |
| Fake or retaliatory reviews. | Reviews gated by check-in, reporting, organizer responses, no ranking effect. |
| Moderation and support workload for a small team. | Manual approval only for first-time organizers; one-community launch. |

**Open questions**
1. Which first city or community, and which event category?
2. Who pays first: organizer or attendee, and for what?
3. Platform fee level, and who pays it?
4. Telegram bot or SMS as the messaging channel?
5. Which local payment provider, if any, meets the eligibility checks?
6. What legal, tax, and consumer-protection requirements apply to ticket sales and to events involving minors?

---

## 16. Post-MVP backlog (not committed)

In rough order, subject to what Phase 0 and the MVP reveal:
1. Rubric-based applicant scoring and eligibility rules based on prior attendance (REG-4 rubric, REG-8, CRT-4).
2. Pay-what-you-want and donation pricing (TKT-9).
3. Cross-event analytics and audience re-notification (opt-in) for organizations.
4. Team features: approval workflows, shared templates, branding.
5. Paid organization tier, priced after observing real usage.
6. Waitlist and selection refinements informed by pilot feedback.
7. Native organizer scanner or attendee app if the triggers in section 10 are met.
8. Curated list of venues or providers with a manual inquiry flow (only if organizers repeatedly ask).
9. Sponsorship opportunities (only after audience data is credible).
10. Learned recommendations (only if the A/B test shows ranking matters and data volume supports it).
11. Reputation scoring with confidence-aware aggregation.
12. Full double-entry ledger when volume or fund-holding requires it.
