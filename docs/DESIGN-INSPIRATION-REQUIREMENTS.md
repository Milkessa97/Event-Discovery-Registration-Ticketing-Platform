# DESIGN-INSPIRATION-REQUIREMENTS.md

**Status:** Specification v1.0 (Pre-Frontend Implementation)  
**Target Repository:** `event-platform` (`web/` Next.js App Router PWA)  
**Primary Visual Reference:** [Wollo — Landing page design for a social media management platform by Outcrowd](https://dribbble.com/shots/26366091-Landing-page-design-for-a-social-media-management-platform) + 5 supplied high-resolution design screenshots  
**Source Product & Engineering Specs:** `AGENTS.md`, `docs/PRD.md`, `docs/PRD-engineering.md`, `docs/API-CONTRACT-DRAFT.md`, `docs/GROWTH_RETENTION_ROADMAP.md`, `docs/P1-build-guide.md`, `docs/schema-p1.md`, `docs/dependencies.md`, `docs/adr/0014`–`0017`, and `contracts/openapi/core/v1.yaml`

> **Reading Guide — Provenance Labels Used Throughout This Document**
> Every major decision is explicitly tagged so future engineers or AI agents never confuse observed inspiration with locked backend scope:
> - **[PRD / Contract Requirement]**: Locked by existing PRDs, ADRs, or OpenAPI contracts (cited by filename).
> - **[Observed Reference]**: Directly observed in the 5 supplied Dribbble screenshots (no unobserved motion claimed).
> - **[Proposed Design Decision]**: Translated visual, structural, or theme choice adapted for the Ethiopian campus/community event platform.
> - **[Proposed Motion Behavior]**: Designed scroll choreography, theme transition, or micro-interaction (since live Dribbble animation could not be inspected).
> - **[Unresolved / Conflict]**: Documented discrepancy between repository documents or open product decisions awaiting owner sign-off.

---

## 1. Design Vision and Creative Direction

### 1.1 Strategic Product Identity
Our platform is **not** a generic North American corporate SaaS scheduler or a social-media vanity suite. Per `docs/PRD.md` (§1, §3, §5) and `docs/GROWTH_RETENTION_ROADMAP.md`, it is a **mobile-first Ethiopian event discovery, registration, applicant selection, and verified-attendance platform** built initially for campus clubs, technical bootcamps, hackathons, and community hubs (for example CSEC ASTU, ALX cohorts, local hubs in Adama and Addis Ababa), where:
- Links shared in **Telegram channels** are the primary top-of-funnel acquisition surface (`G1`, `DSC-6`).
- Bandwidth can be slow and cellular signal at venue gates unreliable (`PRD.md` §10–11, `ADR-0016`).
- Organizers run serious workflows (multi-tier capacity, oversubscribed program applications, offline Ed25519 QR door check-in, post-event certificates), yet attendees expect consumer-grade clarity and warmth rather than spreadsheet UX.

### 1.2 Aesthetic Translation: "Editorial Tactile Clarity"
Translating Outcrowd's *"Wollo"* design language into our domain yields a clear creative principle: **calm editorial whitespace frames high-energy community moments.**
- **[Observed Reference]**: Crisp pure-white canvas, huge typographic breathing room, centered floating pill navigation, restrained `#F7F7FA` neutral cards paired with unapologetically saturated color-blocked surfaces (orange, hot pink, violet, amber yellow, periwinkle), grainy tactile 3D objects breaking container corners, thin tabular display numerals (`01`, `02`, `03`), and zero heavy drop shadows.
- **[Proposed Design Decision]**:
  1. **Calm Canvas vs. Event Signal:** Keep 80% of the viewport quiet matte paper (warm architectural white `#FFFFFF` in Light Mode; deep obsidian charcoal `#0C0D12` in Dark Mode) so real event photography (`cover_image`), category color pills, ticket availability badges, and organizer charts command instant focus without visual fatigue.
  2. **Geometric Numbering & Expressive Color:** Adopt bold color-blocked modules and oversized light numerals (`01`–`03`) for onboarding storytelling, milestone/stat callouts, organizer KPI highlights, and verification status banners—never for decorative clutter on high-stakes operational forms (checkout or door scanning).
  3. **Tactile Paper-Grain & Depth:** Replace sterile flat vector clipart with custom **grain-textured 2.5D/3D vector illustrations** (tickets, QR scanners, campus stage badges, orbital calendar rings, celebration ribbons) that bridge the tactile feel of the reference while staying tiny SVG/WebP assets (< 25 KB each) suitable for Ethiopian 3G/4G connections (`PRD.md` §11).
  4. **Continuous Living Choreography:** Rather than disjointed static blocks, every scroll boundary, route card, KPI counter, and theme transition moves purposefully along continuous physical curves (`PRD` data -> kinetic clarity -> action).

---

## 2. Reference Design Analysis

### 2.1 Reference Access & Inspection Limitation Notice
- **Dribbble Metadata Verified (`search_web`):** Shot `26366091` titled *"Landing page design for a social media management platform"* authored by **Outcrowd** (`https://dribbble.com/shots/26366091-Landing-page-design-for-a-social-media-management-platform`).
- **Live Browser Inspection Limitation:** During this task, `chrome_devtools` browser tools were unavailable in the execution environment, so the live interactive Dribbble page could not be rendered or scrubbed to verify whether the author uploaded static carousel slides, an MP4/GIF micro-interaction demo, or hover prototypes.
- **Strict Honesty Rule:** Every visual observation below comes **exclusively from direct inspection of the five supplied screenshots** (`media_1797514662050_fb6b5a31.jpg`, `6d6567fc.jpg`, `3ca8a938.jpg`, `0ce61027.jpg`, `1bbcadd3.jpg`). All scroll transitions, parallax depths, and interactive states in Sections 11–14 are explicitly proposed design architecture rather than claims about original Dribbble motion.

### 2.2 Breakdown of the Five Supplied Screenshots

| Ref # | Supplied Screenshot | Observed Composition & Layout | Typography & Hierarchy | Color, Surface & Illustration Cues | Translation to Event Platform |
|---|---|---|---|---|---|
| **Ref-1** | `fb6b5a31.jpg` | Centered floating nav bar (`Features · Integrations · Pricing · About us · Contact`) inside a pale `#F8F8FA` pill; left bold geometric wordmark (`wollo`); right `Log in` + solid `#111114` `Start Free Trial` CTA. Below: **3-column stepped bento arch** where Card `02` is elevated ~`64px` higher than Cards `01` and `03`. | Card headers sit top-left inside light shells (2–3 tight lines, Regular/Medium weight `#111114`). Lower colored zones hold crisp white small labels (`13–14px`) over huge light numerals (`01`, `02`, `03`, `~72–88px`, tight tracking). | Outer card: `#F8F8FB`, `24px` radius, borderless/no heavy shadow. Inner colored blocks (`18–20px` radius): **#1 Orange** (`#FF7828`) w/ tilted 3D cup + blue straw; **#2 Pink** (`#FF5EA8`) w/ layered pink/orange/navy 3D heart; **#3 Violet** (`#6929FF`) w/ navy envelope + yellow wax seal. Tiny circular white right-arrow pill (`->`) in bottom right. | **How It Works / Organizer & Attendee Loop (`01` Discover/Apply → `02` Issue Verified QR → `03` Check In & Certify)**; stepped arch reinforces momentum without heavy borders. |
| **Ref-2** | `6d6567fc.jpg` | Centered multi-line H2 heading (`Frequently Asked Questions`) above a spacious single-column stack (`max-width` ~`860px`) of hairline-separated FAQ rows. | Crisp centered geometric sans H2 (`~44–48px`, Regular/400–500, line-height `1.15`). Left-aligned row questions (`16–17px`, `#242429`) with tiny `v` chevron on far right. | Zero boxed card chrome—questions float directly on `#FFFFFF` separated by `1px solid #EBEBEF` rules with generous ~`28px` vertical padding. | Organizer & attendee **FAQ accordion** on landing page, event policy drawers, and verification help disclosures (`EVT-9` refund/cancellation policies, offline check-in FAQs). |
| **Ref-3** | `3ca8a938.jpg` | Centered display heading (`Advanced Analytics and Reporting`) over a **2-column asymmetric showcase** (~`42%` / `58%` width split) rendered on `#F7F7FA` outer panels (`28px` radius). | Left H3 `Audience Demographics`; right H3 `Optimizing Performance`. Big thin KPI percentages (`+44%`, `+57%`) sit left-aligned inside bright rounded tiles (`20px` radius). | Left panel nests a pure white `#FFFFFF` list container with soft rounded pink pill bars (`#FCAAD0` track, `#FC62A7` fill, percentage inside fill end, category label outside right) plus a **3-color horizontal progress bar** below (`purple / pink / cream`). Right panel pairs **Amber Yellow (`#FFD13B`)** & **Pink (`#FC65A8`)** stat blocks beside an outlined timeframe pill switcher (`3 days` .. `1 year`, active `#111114` pill) and minimalist `#FC62A7` line chart with dotted horizontal gridlines, vertical dashed node stems, and floating black `+33%` / `+53%` pill tooltips. | **Organizer Event Analytics (`G1`, `P3` `/analytics`, `CHK-4`)** & **Admin Platform Health (`ADM-5`)** & **"My Attendance" summary**: clean high-contrast progress bars, session attendance percentages, source breakdown pills, and registration conversion curves. |
| **Ref-4** | `0ce61027.jpg` | Classic minimalist SaaS **Hero**: huge centered 2-line H1, dual inline CTAs (`8–12px` radius, **not** full pills), followed below by **tilted, overlapping stacked color cards** rising from the bottom edge of the fold. | H1 (`~56–68px`, Regular/400–500 geometric sans, `-0.03em` tracking, `#111114`). Dual CTA buttons side-by-side (`12px` gap): solid `#6528F7` primary white text + bordered white `#FFFFFF` (`1px solid #E4E4EC`) secondary charcoal text. | Three stacked slightly rotated planes (`-2deg` to `+1deg`): rear **Amber Yellow (`#FFD13B`)**, mid **Hot Pink (`#FC62A7`)**, foreground **Deep Violet (`#6222FF`)**. Foreground card showcases grainy textured orbital rings around a 3D sphere + layered 3D heart breaking the upper frame. | **Public Landing Hero**: bold value proposition (`Campus & Community Events, Verified.`), dual actions (`Explore Events` / `Host an Event`), opening into stacked interactive preview cards of live Ethiopian bootcamps, hackathons, and verified QR passes. |
| **Ref-5** | `1bbcadd3.jpg` | Wide full-bleed-within-container **rounded promotional banner** (`32px` radius, `#6975E8` periwinkle-indigo), paired cleanly with a **single-row minimal footer** directly beneath on `#FFFFFF`. | Left-aligned crisp white display copy (`~40–44px`, Regular/400, 3 lines) + subtle translucent white-bordered ghost CTA (`Start Free Trial`, `1px solid rgba(255,255,255,0.45)`). | Right-hand grainy 3D isometric notebook/slate wrapped by an orbital dark-violet ribbon, yellow dot accent, and angled pencil breaking upward past the banner top silhouette! Footer sits completely unboxed: 5 clean nav text links left-to-center + 4 rounded/circular black social marks (`f`, `X`, `Instagram`, `in`) flush right. | **Bottom Organizer Conversion Banner** (*"Publish your next campus bootcamp in minutes."*) paired with a quiet single-row footer housing public directory links, verification check link, Telegram/social links, and language/theme controls cleanly anchored. |

### 2.3 Reusable Visual Grammar Extracted
1. **Structural Dualism:** Neutral `#F7F7FA` outer card shells hold vivid saturated inner focal tiles (`18–28px` nested corner radii—outer radius strictly larger than inner radius so curves stay concentric).
2. **Low-Ink Borders Over Shadows:** Elevation in Light Mode uses crisp tonal stepping (`#FFFFFF` -> `#F7F7FA` -> `#FFFFFF` nested) and `1px` hairlines rather than muddy gray drop shadows.
3. **Typography Leads With Restraint:** Notice the reference never resorts to ExtraBold 800 screaming fonts—it uses **Light/Regular (`400`) to Medium (`500`) geometric sans with tight letter-spacing** (`-0.025em` to `-0.035em`) at large scales (`48px`–`72px`), giving an unmistakably editorial, architectural posture.
4. **Asymmetric Overlapping Accents:** 3D illustrations deliberately cross top-right corners or stack cards at slight rotations (`-3deg` to `+2deg`), breaking grid rigidity without hurting form readability.

---

## 3. Product Context and Design Implications

### 3.1 Core Product Summary & Phase Boundaries
Derived strictly from `docs/PRD.md`, `docs/PRD-engineering.md`, `docs/API-CONTRACT-DRAFT.md`, `docs/P1-build-guide.md`, and `docs/GROWTH_RETENTION_ROADMAP.md`:

| Phase | Scope in `web/` | Key Screens & Capabilities | Design System Implication |
|---|---|---|---|
| **P1 (Current Build Target — Free Flow)** | Minimal 4-screen core pilot + auth + org profiles + admin moderation (`P1.8`, `AGENTS.md` §6) | Auth (email 6-digit `/v1/auth/login-codes` + Google), Invite accept (`/v1/invitations/{token}`), Org home (`/orgs/[slug]`), Event SSR page (`/events/[slug]` + `.ics`), Register/Apply (`open` vs `approval`), My Tickets & signed Ed25519 QR (`/me/tickets`, `/tickets/[id]`), Organizer Event Editor + Presigned Cover Upload + Approval Queue + CSV Export, Offline Check-In Scanner PWA (`IndexedDB` manifest + `/v1/checkin/keys`), Admin queue (`/admin`). | **Speed & clarity win:** SSR Open Graph tags on `/events/[slug]` and `/orgs/[slug]`; instant load under slow bandwidth; offline IndexedDB banner & clear sync indicators on low-end Android phones; clean design-token foundation without bloats blocking pilot speed. |
| **P2 (Paid Ticketing)** | Checkout flow, order status polling, promo codes, verified org badges, organizer payouts & refunds (`API-CONTRACT-DRAFT.md` §6–7) | `EventSummary.price_summary` (`{ is_free, from, currency: "ETB" }`), checkout hold countdown timer, redirect to payment provider + safe `/orders/[id]` verification polling (never trusting redirect query params alone!), verified organization blue/emerald badge, payout setup, fee transparency breakdown (`PAY-7`). | Must establish dedicated high-trust **Transactional & Money Surface** styling (tabular numerals `tabular-nums`, unambiguous countdown warnings, clear fee line items, never playful chaos around payment states). |
| **P3 (Programs, Attendance & Trust)** | Multi-session events, waitlists, applicant selection tools, certificates & verified reviews (`PRD.md` §7.4, §7.11, §7.13) | Per-session schedule + attendance percentage progress bars, applicant table sorting/shortlisting/tagging (`REG-4`), waitlist claim window UI, `/me/attendance` private passport, `/certificates/verify/[code]` public verification badge, verified-attendee 1–5 star reviews + organizer replies. | **Ref-3 Demographics bars & KPI cards map directly here:** session attendance progress bars, rating distributions (`REV-5`), and organizer completion metrics. |
| **P4 (Notifications)** | In-app notification inbox, preferences & Telegram deep-link (`API-CONTRACT-DRAFT.md` §8) | Notification bell/drawer with unread badges, `/settings/notifications` matrix (in-app, email, optional Telegram), one-click `/unsubscribe` landing view. | Clean semantic toast/inbox state machine and non-intrusive opt-in banners. |
| **P5 & G1–G4 (Discovery, Growth & Polish)** | Editorial landing showcase, ranked feed (`/v1/feed`), full-text search (`/v1/search/events`), saved events, share kit (`G1`), referral rewards (`G2`), city/category SEO pages (`G3`), Friends Going & Event Passport (`G4`) | Full reference-inspired landing showcase (`Hero`, stepped `01`/`02`/`03` storytelling, analytics preview, FAQ), personalized `"For You"` feed with transparent reason labels (`DSC-3`), `"I'm going"` share prompt + downloadable QR poster (`G1`), conditional empty-hiding rule (`GROWTH_RETENTION_ROADMAP.md` §2). | Full visual polish, 3D editorial artwork, and multi-section scroll choreography unlock cleanly on landing/discovery surfaces without ever slowing critical ticket or check-in tasks. |

### 3.2 User Personas & Role-Scoped UI Constraints
From `docs/PRD.md` (§5, §6) and `docs/API-CONTRACT-DRAFT.md` (§3):
1. **Attendee / Applicant:** Arrives most often cold via Telegram links to `/events/[slug]`. Never forced to install an app (`PRD.md` §10). Must understand free vs paid (`ETB`), open vs approval-required, `available` / `few_left` / `sold_out` bucket status (`API-CONTRACT-DRAFT.md` §3 — **never** show fake exact remaining seat counts), and clear privacy notices on custom questions (`REG-7`).
2. **Organizer (`owner`, `staff`):** Auto-receives an "organizer profile" (`organizations`) silently on their first `POST /v1/events` (`PRD.md` §6.2 — never hit with "upgrade account" paywalls!). Needs fluid transitions between public preview (`/events/[slug]`), editing (`PATCH`), publishing (`POST /publish`—instant for free events), managing team invites (`owner` only for invite/revoke/cancel/delete), and reviewing applicants.
3. **Check-in Staff (`checkin`):** Mobile-first door operator often holding a budget Android device in dim or bright outdoor sunlight (`P1-build-guide.md`). Needs massive touch targets (`>= 48px`), zero distracting animations on camera viewports, instant audio/haptic/color-coded scan feedback (`Accepted` emerald, `Already Checked In` amber, `Invalid / Wrong Event` crimson), and a persistent Offline Sync status pill showing queued local scans in IndexedDB.
4. **Platform Admin (`users.is_admin = true`):** Post-publish review queue (`GET /v1/admin/events` newest-first), immediate unpublish takedown (keeping `ever_published = true` so the organizer cannot delete evidence, mapped clearly in UI copy), user search, P2 org verification, P3 moderation reports.

### 3.3 Documented Cross-Document Conflicts & Unresolved Product Decisions
Per Section 2 of this task, conflicts across repository files are explicitly surfaced rather than smoothed over:

| # | Conflict / Gap | Conflicting Sources | Concrete Frontend Design Impact | Status |
|---|---|---|---|---|
| **C1** | **Minimal `P1` UI vs. Full Design Polish** | `AGENTS.md` §6 (*"Minimal web UI for exactly four things... No design polish until after the pilot"*) vs. this Master Design Spec covering full theme, 3D visuals, and scroll motion. | Implement tokens + SSR/PWA core screens first (`P1.8`), cleanly layering full marketing/editorial sections and heavier motion choreography post-pilot or opt-in on landing/discovery routes. | Documented (see Sec. 19) |
| **C2** | **OpenAPI Path Parameter Names (`{id}` vs `{idOrSlug}`)** | `docs/API-CONTRACT-DRAFT.md` / `docs/P1-build-guide.md` specify `/v1/events/{idOrSlug}` & `/v1/organizations/{idOrSlug}/events`, whereas implemented `contracts/openapi/core/v1.yaml` uses `/v1/events/{id}` & `/v1/organizations/{id}/events` (supporting UUID or slug inside `{id}`) due to Gin router wildcard rules. | Frontend OpenAPI client (`openapi-typescript`) MUST generate from `contracts/openapi/*.yaml`, passing either slug or UUID to `{id}` cleanly. | Resolved in `contracts/openapi/core/v1.yaml`; docs need sync |
| **C3** | **Cover Image Variant Resizing** | `docs/API-CONTRACT-DRAFT.md` §14 #3 & `CoverImage` expect `{ thumb, card, full }` resized assets; `docs/adr/0017` uses a single bounded local image (`max 5 MiB`) mirrored across all 3 keys in local dev. | Image components must consume `cover_image.thumb`, `.card`, and `.full` per context (`next/image` `sizes` + blur/skeleton fallback) so when CDN resizing swaps in later, UI needs zero edits. | Open provider decision (P1 uses ADR-0017 local disk) |
| **C4** | **`PRD.md` Stale Lifecycle & Auth Copy** | `docs/PRD.md` still references `pending_review` / manual first-time organizer approval & SMS OTP in some tables, whereas `docs/API-CONTRACT-DRAFT.md` §15, `docs/PRD-engineering.md`, and `contracts/openapi/core/v1.yaml` establish email 6-digit login codes (`POST /v1/auth/login-codes`) and immediate publish + post-publish admin takedown. | Frontend auth screens use Email Code + Google only (with optional P4 Telegram link); Event Publish button publishes immediately with zero "pending approval" state. | Documented in `API-CONTRACT-DRAFT.md` §15 |
| **C5** | **`price_summary.from` Format** | `docs/API-CONTRACT-DRAFT.md` line 414 shows `{ "is_free": true, "from": null }` without currency, whereas `AGENTS.md` & `contracts/openapi/core/v1.yaml` pair `from` (`int64` minor units) with `currency` (`"ETB"`). | Frontend price formatter handles `{ is_free: true }` -> `"Free"` pill and formats `{ from, currency }` from minor units (`from / 100` formatted with `Intl.NumberFormat('en-ET', { style: 'currency', currency })` + `tabular-nums`). | Aligned in `contracts/openapi/core/v1.yaml` |
| **C6** | **Online Join Link Visibility** | `docs/PRD.md` (`EVT-2`) & `contracts/openapi/core/v1.yaml`: `core` `GET /v1/events/{id}` returns `online_url: null` to public/attendees, while organizer members (`checkin+`) see it and confirmed attendees receive it via `ticketing`. | Public event page must **never** show a broken placeholder when `online_url` is `null`; instead display `"Link revealed upon confirmation"` badge for `online`/`hybrid` events, and show the actual join button inside confirmed `/me/tickets` & registration confirmation state (`G4` "hide what is empty"). | Implemented in `core`; `ticketing` P1.5 pending |
| **C7** | **Session Token Transport (`HttpOnly` Cookie vs Subdomain)** | `docs/API-CONTRACT-DRAFT.md` §14 #7 leaves final browser origin/cookie domain pairing conditional on deploy topology (`CORE` refresh cookie + Origin CSRF check). | Frontend client stores short-lived JWT access token **strictly in React memory** (never `localStorage`) and calls `POST /v1/auth/refresh` with `credentials: 'include'`. | Pending deployment domain confirmation |

---

## 4. Visual Design System

### 4.1 Spatial Architecture & Layout Grid
- **[Observed Reference]**: Desktop sections breathe inside generous top/bottom vertical padding (`96px`–`144px` on marketing sections) on an uncluttered white backdrop, using a centered single container (`~1160px–1240px` max width) for bento cards and a narrower editorial measure (`~820px–880px`) for centered hero copy and FAQ dividers.
- **[Proposed Design Decision]**:
  - **Marketing & Public Showcase Container:** `max-width: 1200px` (`75rem`), horizontal gutter `16px` mobile / `24px` tablet / `32px` desktop.
  - **Public Event & Org Detail Measure:** Two-column asymmetric split on desktop (`1.45fr` main editorial story + `1fr` sticky ticket/RSVP card, max `1120px`), collapsing into single-column with a sticky bottom action bar on mobile.
  - **Organizer Workspace Shell:** Clean `248px` left rail navigation (collapsible to `72px` icon rail or mobile drawer) + fluid workspace canvas (`max-width: 1280px`) with `24px` grid gutters.
  - **Door Check-in Scanner Shell:** Distraction-free `100dvh` focused viewport capped at `560px` centered width even on tablets, prioritizing camera viewfinder + tactile manual lookup toggle.

### 4.2 Spacing System (`4px` / `0.25rem` Base Rhythm)
| Token | Value | Primary Usage |
|---|---|---|
| `--space-1` | `4px` (`0.25rem`) | Micro badge icon gap, hairline stroke offsets |
| `--space-2` | `8px` (`0.5rem`) | Tight control groups, inline pill chip gaps, helper text offset |
| `--space-3` | `12px` (`0.75rem`) | Button group gap (observed Hero dual CTAs), compact table cell padding |
| `--space-4` | `16px` (`1rem`) | Form field vertical spacing, mobile container side padding |
| `--space-5` | `20px` (`1.25rem`) | Compact card internal padding, dropdown item padding |
| `--space-6` | `24px` (`1.5rem`) | Standard Bento card padding, grid column gap (`Ref-1`, `Ref-3`) |
| `--space-8` | `32px` (`2rem`) | Major showcase card padding (`Ref-3`, `Ref-5`), FAQ row vertical hit area (`Ref-2`) |
| `--space-12` | `48px` (`3rem`) | Heading-to-bento gap, subsection breaks |
| `--space-16` | `64px` (`4rem`) | Stepped card vertical offset (`Ref-1` center vs side cards) |
| `--space-24` | `96px` (`6rem`) | Standard section-to-section rhythm (tablet / app marketing) |
| `--space-32` | `128px` (`8rem`) | Editorial desktop section vertical breathing room (`Ref-2`, `Ref-4`) |

### 4.3 Concentric Border Radius System
**[Observed Reference]**: Large outer containers (`28px`–`32px`) nest crisp inner cards (`18px`–`20px`) while action buttons prefer soft geometric rectangles (`10px`–`12px`)—contrastingly paired with pill shapes (`9999px`) reserved specifically for navigation capsules, filter tabs, trend badges, and horizontal progress bars (`Ref-1`, `Ref-3`, `Ref-4`).
- `--radius-xs`: `6px` — small status tags, inline code/slug chips
- `--radius-sm`: `10px` — primary & secondary buttons (`Ref-4` Hero buttons), form inputs, dropdown items
- `--radius-md`: `16px` — nested white surfaces inside light panels, KPI stat tiles (`Ref-3`)
- `--radius-lg`: `24px` — outer bento cards (`Ref-1`), event summary cards, modal sheets
- `--radius-xl`: `32px` — hero stacked media stage (`Ref-4`), large analytics containers (`Ref-3`), bottom promo banners (`Ref-5`)
- `--radius-pill`: `9999px` — centered header nav shell, timeframe segment pills, progress bars, notification badges, verification chips

### 4.4 Surface & Elevation Philosophy (Tonal Layering Over Heavy Shadows)
- **Light Mode:** Elevation is communicated cleanly through surface brightness steps and crisp `1px` structural borders rather than blurred black shadows. Subtle diffused shadows appear **only** on floating popovers/menus, sticky headers on scroll, and stacked 3D hero planes (`Ref-4`).
  - `--shadow-sm`: `0 1px 2px rgba(17, 17, 20, 0.04)` (input focus-inactive crispness, sticky pill bar)
  - `--shadow-md`: `0 8px 24px -6px rgba(17, 17, 20, 0.08)` (hover lift on interactive event cards, floating nav on scroll)
  - `--shadow-lg`: `0 20px 48px -12px rgba(17, 17, 20, 0.14)` (stacked angled hero cards, modals, toast stack)
- **Dark Mode:** Avoid black-on-black drop shadows. Lift elevated surfaces by stepping luminance upward (`#0C0D12` -> `#14161F` -> `#1C1F2B`) plus `1px solid rgba(255, 255, 255, 0.08)` top-edge rim highlights (`inset 0 1px 0 rgba(255, 255, 255, 0.06)`).

---

## 5. Typography and Color Specifications

### 5.1 Font Stack Recommendation & Rationale
- **Primary Display & UI Sans:** **`Plus Jakarta Sans`** (Google Fonts / `next/font/google`, weights `400`, `500`, `600`, `700`).
  - **Why:** Closely echoes the clean open counters, geometric circular bowls, and approachable modern proportion seen across `"Maximize Your Social Media Presence"`, `"Frequently Asked Questions"`, and `"Advanced Analytics"` in `Ref-2`–`Ref-4`, while bundling cleanly via Next.js font optimization (`zero CLS`, automatic self-hosting — vital for low-bandwidth users).
  - **Localization Hook (`PRD.md` §11):** Pair CSS fallback font stack with **`Noto Sans Ethiopic`** (`font-ethiopic` loaded lazily when `locale` switches to Amharic `am` or Tigrigna/related scripts) so future Amharic & Afaan Oromo launches render seamlessly without broken glyph boxes (`tofu`).
- **Numeric / Slug / QR Code Monospace:** **`JetBrains Mono`** (`400`, `500`) for short event URLs/slugs, verification certificate codes (`CRT-2`), ETB money amounts where alignment helps, correlation IDs in error details, and developer webhook/QR diagnostics.

### 5.2 Fluid Type Scale & Weight Hierarchy
**[Observed Reference]**: Notably light-to-regular (`400`–`500`) display weights with tight tracking (`-0.025em` to `-0.035em`), creating high-fashion clarity rather than heavy `800` SaaS fatness.

| Role | Mobile Size | Desktop Size (`clamp`) | Weight | Line Height | Tracking | Usage |
|---|---|---|---|---|---|---|
| `display-hero` | `36px` | `clamp(2.25rem, 4.5vw, 4rem)` (`64px`) | `500` (Medium) | `1.08` | `-0.032em` | Landing Hero H1 (`Ref-4` ratio) |
| `display-section` | `28px` | `clamp(1.75rem, 3.2vw, 2.875rem)` (`46px`) | `400`–`500` | `1.14` | `-0.026em` | Marketing H2 (`Ref-2`, `Ref-3`, `Ref-5`), Event Page H1 (`28–40px`) |
| `display-stat` | `36px` | `clamp(2.25rem, 3vw, 3.5rem)` (`56px`) | `400` (Regular) | `1.00` | `-0.03em` | Giant step numerals (`01`, `02`, `03`), KPI percentages (`+44%`, `tabular-nums`) |
| `heading-lg` | `22px` | `26px` (`1.625rem`) | `600` | `1.22` | `-0.02em` | Org profile H1, Organizer workspace titles |
| `heading-md` | `18px` | `20px` (`1.25rem`) | `500`–`600` | `1.30` | `-0.015em` | Bento card headlines (`Ref-1`), modal headers |
| `heading-sm` | `16px` | `17px` (`1.0625rem`) | `600` | `1.35` | `-0.01em` | Event card titles, FAQ questions (`Ref-2`), section subheaders |
| `body-lg` | `16px` | `18px` (`1.125rem`) | `400` | `1.55` | `0em` | Hero lead copy, event editorial description lead |
| `body-md` | `15px` | `15px` (`0.9375rem`) | `400` | `1.55` | `0em` | Standard body copy, form descriptions, FAQ answers |
| `label-md` | `13px` | `13px` (`0.8125rem`) | `500` | `1.30` | `0em` | Nav items, pill tabs, button labels, card category eyebrows |
| `caption-sm` | `12px` | `12px` (`0.75rem`) | `500` | `1.25` | `+0.01em` | Metadata timestamps, `"Matches your interest in Tech"` reason badges, ETB minor hints |

### 5.3 Product Brand & Semantic Color Palette
Translated from the 5 reference accents (`Violet`, `Pink`, `Orange`, `Yellow`, `Periwinkle`) and balanced for high accessibility + authentic community energy:

| Palette Family | Swatch Role | Base Hex (Light Accent) | Meaning in Event Platform |
|---|---|---|---|
| **Electric Violet** *(Primary Brand)* | Core CTA, active brand identity, QR frame accent | `#6528F7` (`hover: #531CE0`) | Primary actions (`Publish Event`, `Register Now`, `Sign In`), `Ref-4` Hero primary button & foreground card |
| **Vibrant Coral-Orange** *(Accent 1)* | Highlight card `01`, energy / hackathon / deadline cue | `#FF7324` | Discovery highlights, `"Few Left"` subtle warmth (`amber/orange`), `Ref-1` Card `01` |
| **Blossom Pink** *(Accent 2)* | Highlight card `02`, chart progression, community signal | `#FB5CA4` | Demographics/attendance bars (`Ref-3`), saved hearts, category accents (`Arts & Culture`) |
| **Periwinkle Indigo** *(Accent 3)* | Promo CTA container backdrop, secondary highlight | `#6873EB` | Organizer conversion banner (`Ref-5`), Telegram community prompts (`G1`/`G4`) |
| **Sunlit Amber** *(Accent 4)* | Stat tile accent, highlights, featured stars | `#FFCF33` | Engagement / attendance rate KPI tile (`Ref-3`), rear hero card layer (`Ref-4`) — paired strictly with `#111114` ink! |
| **Verified Emerald** *(Semantic Success)* | Valid ticket scan, confirmed RSVP, org verified | `#10B981` | Door check-in success, verified organizer badge (`verified = true`), certificate valid |
| **Alert Amber** *(Semantic Warning)* | Approval pending, duplicate scan, hold countdown | `#D97706` | Duplicate QR scan (`CHK` warning), waitlist pending, offline queue indicator |
| **Signal Crimson** *(Semantic Danger)* | Sold out, cancelled event, forged QR, error | `#EF4444` | Cancelled event banner, forged/revoked ticket door alert, destructive modal actions |

---

## 6. Light Mode and Dark Mode Design System

**[Requirement §4]**: Light Mode, Dark Mode, and System Preference are **equal first-class experiences**—Dark Mode is **never** CSS `filter: invert()` and never uses neon-on-pure-black (`#000000`) halation. Dark surfaces step intentionally across cool obsidian tones, while vibrant accents step down ~`10%` saturation/luminance or pair with dark translucent tints so white/dark text stays cleanly above **WCAG AA (`>= 4.5:1` body, `>= 3:1` large display/UI)**.

### 6.1 Complete Dual-Theme Token Table

| CSS Variable | Category | Light Mode Value | Dark Mode Value | Contrast / Design Rationale |
|---|---|---|---|---|
| `--bg-canvas` | Page background | `#FFFFFF` | `#0B0C11` | Crisp editorial paper vs. low-eye-strain cool obsidian |
| `--bg-surface-subtle` | Outer bento cards, subtle strips (`Ref-1`, `Ref-3`) | `#F7F7FA` | `#13151F` | Soft tonal step without harsh shadow noise |
| `--bg-surface-elevated` | Modals, nested chart inset panels, popovers | `#FFFFFF` | `#1A1D29` | Distinct step above `--bg-surface-subtle` in Dark Mode |
| `--bg-surface-hover` | Interactive row / dropdown hover background | `#F0F1F6` | `#232738` | Crisp tactile hover shift |
| `--bg-nav-pill` | Centered nav capsule (`Ref-1`–`Ref-5`) | `rgba(247, 247, 250, 0.88)` | `rgba(22, 24, 34, 0.86)` | Glass backdrop blur (`14px`) keeps sticky nav legible over scrolling cards |
| `--text-primary` | Headlines, titles, primary labels | `#111114` | `#F4F5F8` | Deep ink black vs. soft crisp off-white (prevents harsh `#FFF` glare) |
| `--text-secondary` | Descriptions, body text, nav links | `#4A4D58` | `#B2B6C4` | Readable body contrast (`> 7:1` Light, `> 7.5:1` Dark) |
| `--text-muted` | Helper text, timestamps, metadata | `#6E7280` | `#7E8496` | Clean `>= 4.6:1` WCAG AA legibility |
| `--text-on-brand` | Text on Violet CTA / Ink CTA | `#FFFFFF` | `#FFFFFF` | High contrast on `#6528F7` / `#7C4DFF` |
| `--border-subtle` | Dividers, FAQ hairlines (`Ref-2`), card strokes | `#E8E9F0` | `rgba(255, 255, 255, 0.08)` | Hairline clarity without grid heaviness |
| `--border-strong` | Active inputs, secondary CTA outline | `#D0D3DF` | `rgba(255, 255, 255, 0.18)` | Accessible non-text UI border (`>= 3:1`) |
| `--brand-primary` | Primary Violet buttons, focus accent | `#6528F7` | `#7C4DFF` | Slightly lifted indigo-violet in Dark Mode so it stays legible against `#0B0C11` |
| `--brand-primary-hover` | Primary Violet hover | `#531CE0` | `#9168FF` | Distinct hover state feedback |
| `--brand-ink-cta` | Header right solid CTA (`Ref-1` `Start Free Trial`) | `#111114` (`text: #FFF`) | `#F4F5F8` (`text: #0B0C11`) | Preserves the editorial high-contrast pill button anchor in both themes |
| `--accent-orange` | Feature Card `01`, energy callout | `#FF7324` | `#E86820` | Tamed slightly in Dark Mode + white text remains legible |
| `--accent-pink` | Feature Card `02`, chart stroke & bars | `#FB5CA4` | `#EC4F95` | Rich saturation without neon bleed |
| `--accent-pink-track` | Progress bar unfilled track (`Ref-3`) | `#FCD3E6` | `rgba(251, 92, 164, 0.18)` | Keeps pink percentage bars clear in Dark Mode (`Ref-3` white nested box -> dark inset `#1A1D29`) |
| `--accent-yellow` | KPI tile (`Ref-3`), rear card (`Ref-4`) | `#FFCF33` (`text: #111114`) | `#E8BA24` (`text: #111114`) | Yellow tiles ALWAYS pair with `#111114` ink in BOTH themes! |
| `--accent-periwinkle` | Promotional banner container (`Ref-5`) | `#6873EB` (`text: #FFF`) | `#4B55C4` (`text: #F4F5F8`) | Comfortable saturation for large Dark Mode surface area |
| `--semantic-success-bg` | Confirmed badge / door scan pass | `#ECFDF5` (`text: #065F46`) | `rgba(16, 185, 129, 0.16)` (`text: #6EE7B7`) | Preserves semantic scan recognition in dark venues |
| `--semantic-warning-bg` | Duplicate scan / approval pending | `#FFFBEB` (`text: #92400E`) | `rgba(245, 158, 11, 0.16)` (`text: #FCD34D`) | High visibility on dark scanner screens |
| `--semantic-danger-bg` | Invalid QR / cancelled / sold out | `#FEF2F2` (`text: #991B1B`) | `rgba(239, 68, 68, 0.16)` (`text: #FCA5A5`) | Crisp alarm legibility without eye-searing flash |

### 6.2 Theme Illustration, Chart & Asset Adaptation Rules
- **3D Editorial Illustrations (`Ref-1`, `Ref-4`, `Ref-5`):** Illustrations sit inside CSS-themed colored containers (`Orange`, `Pink`, `Violet`, `Periwinkle`) and use multi-layer SVGs referencing CSS custom properties for highlights/shadows + a subtle CSS soft radial glow (`opacity: 0.25` in Light Mode -> `0.4` ambient backlight in Dark Mode) so dark objects (e.g., deep navy envelope `#181442` on Violet `#6929FF`) never vanish into dark cards.
- **Photography (`cover_image`):** In Dark Mode, apply a subtle inner edge border (`ring-1 ring-white/10`) around event cover thumbnails so dark-toned event posters don't bleed seamlessly into `#13151F` card backgrounds.
- **Data Visualizations (`Ref-3` Charts):** Dotted gridlines shift from `#E4E5EC` (Light) to `rgba(255, 255, 255, 0.10)` (Dark); floating value callout badges (`+33%`, `+53%`) invert cleanly from `#111114` (`text: #FFF`) in Light Mode to `#F4F5F8` (`text: #0B0C11`) in Dark Mode so data callouts always pop off the chart line!

---

## 7. Theme Switching and Transition Specifications

### 7.1 User Control & Persistence (`Light`, `Dark`, `System`)
- **Segmented Appearance Control:**
  - **Public / Marketing Header:** Compact single-icon sun/moon/system cycle button (with accessible tooltip & `aria-label="Theme: System (click to switch)"`) beside `Log in` / user avatar so top nav pill density (`Ref-1`) remains pristine.
  - **Profile / Account Menu & `/settings`:** Explicit 3-way segmented control (`Light` | `Dark` | `System`) matching `Ref-3`'s pill switcher aesthetic.
- **Storage & Sync:**
  - Persist explicit choice (`"light" | "dark" | "system"`) in `localStorage` (`ep_theme`) AND set a lightweight non-sensitive cookie (`ep_theme`) if SSR customization is desired. Default when unset = `"system"`.
  - Listen to `window.matchMedia('(prefers-color-scheme: dark)')` `change` events live whenever active preference is `"system"` so OS sunset/sunrise switches update the UI immediately.

### 7.2 Zero-Flash Initial Application (SSR + Next.js App Router)
1. Inject a tiny blocking inline `<script>` inside `<head>` of `app/layout.tsx` before paint that reads `localStorage.getItem('ep_theme')` (falling back to `matchMedia('(prefers-color-scheme: dark)')`), applies `.dark` class + `color-scheme: dark | light` on `document.documentElement`, and sets a temporary `data-theme-init` attribute so initial hydration incurs **zero FOUC (Flash of Unstyled/Wrong Theme)** and zero CSS transition lag on first load.
2. Wrap the React tree with `ThemeProvider` reading `document.documentElement` cleanly (`suppressHydrationWarning` on `<html>` only).

### 7.3 Theme Transition Choreography
**[Proposed Motion Behavior]** — Switching themes should feel like dimming/brightening architectural lighting rather than harsh snapping or sluggish browser painting:
- **Scoped Transition Strategy:** Apply a short-lived `.theme-transitioning` class on `<html>` during manual toggle clicks (removed automatically after `280ms`), transitioning **only**: `background-color`, `color`, `border-color`, `fill`, `stroke` (`240ms cubic-bezier(0.22, 1, 0.36, 1)`).
- **Never Transition Globally on `*` permanently:** Permanent `* { transition: ... }` causes layout/drag/resize sluggishness and chart jitter. Scoping transitions during the `240ms` switch avoids flicker and layout shifts completely!
- **Toggle Icon Micro-Interaction:** Sun/Moon SVG morph rotates `-25deg -> 0deg` with `scale(0.85 -> 1)` over `280ms` (`cubic-bezier(0.34, 1.56, 0.64, 1)` crisp spring).
- **`prefers-reduced-motion: reduce`:** Drops `.theme-transitioning` duration and icon rotation to `0ms` (instant semantic theme switch).
- **Checklist Anchor (verified pre-release across every route):** Verify hero, stepped cards, event cards, cover photo frames, form validation borders, modal backdrops, charts, toast notifications, and the offline QR scanner screen in **Light**, **Dark**, and **Mid-Toggle** states.

---

## 8. Information Architecture

Derived directly from `docs/API-CONTRACT-DRAFT.md` §4, `docs/PRD.md` (§7–8), `docs/P1-build-guide.md`, and `docs/GROWTH_RETENTION_ROADMAP.md`, avoiding unrequested enterprise SaaS clutter.

```mermaid
flowchart TD
  Public["Public Shell (Minimal Floating Nav)"] --> Home["/ Editorial Landing Showcase"]
  Public --> Explore["/explore Feed & Search (P5) / Org Directory"]
  Public --> EventPage["/events/[id] SSR Event Page & Registration Drawer"]
  Public --> OrgPage["/orgs/[id] SSR Organization Home & Event List"]
  Public --> Invite["/invitations/[token] Team Invite Preview & Accept"]
  Public --> CertVerify["/certificates/verify/[code] Public Certificate Check (P3)"]
  Public --> Auth["/login Email 6-Digit Code & Google Sign-In"]

  Auth --> Attendee["Attendee Hub"]
  Attendee --> Tickets["/me/tickets & /tickets/[id] Ed25519 QR Pass"]
  Attendee --> Attendance["/me/attendance Private Attendance & Certificates (P3)"]
  Attendee --> Orders["/me/orders Paid Checkout & Refunds (P2)"]
  Attendee --> Settings["/settings Profile, Interests, Notifications (P4) & Theme"]

  Auth --> Organizer["Organizer Workspace (org role: owner / staff / checkin)"]
  Organizer --> OrgDash["/dashboard My Orgs & Events Overview"]
  Organizer --> Editor["/dashboard/events/new & [id]/edit Editor + Cover Upload"]
  Organizer --> Applicants["/dashboard/events/[id]/registrations Approval Queue & CSV"]
  Organizer --> Team["/dashboard/orgs/[id]/team Members & Email Invites (owner)"]
  Organizer --> Scanner["/checkin/[eventId] Offline-Capable PWA QR Scanner"]
  Organizer --> Payouts["/dashboard/orgs/[id]/payouts Payouts (P2) & Analytics (P3/G1)"]

  Auth --> Admin["Platform Admin Console (users.is_admin)"]
  Admin --> AdminQueue["/admin/events Post-Publish Review & Unpublish"]
  Admin --> AdminUsers["/admin/users User Search & Org Verify (P2)"]
```

### Navigation Principles Across Contexts
1. **Public & Discovery Context:** Floating centered 3-to-5 link capsule nav matching `Ref-1` (`Events`, `For Organizers`, `Verify Certificate`, plus `Sign in` + primary `Host Event` button + compact Theme toggle). Never clutters event/ticket pages with heavy sidebars.
2. **Attendee Context:** Same clean top bar when browsing, shifting seamlessly into compact route tabs (`Upcoming Tickets`, `Saved`, `Attendance`, `Settings`) under `/me/*`.
3. **Organizer Workspace Context:** Focused left rail on desktop (bottom tab bar or slide-over drawer on mobile) scoped explicitly to the currently active Organization switcher (`GET /v1/me/organizations`). Organization-scoped role badges (`owner`, `staff`, `checkin`) control visible navigation items cleanly on client AND are always enforced server-side (`AGENTS.md` §3).
4. **Offline Check-in Mode:** Standalone full-bleed dark-friendly high-contrast shell (`100dvh`) with zero sidebar chrome so volunteer scanners cannot accidentally tap out mid-queue.

---

## 9. Page-by-Page Design Requirements

Every required screen below traces directly to `docs/PRD.md`, `docs/API-CONTRACT-DRAFT.md` §4, `docs/P1-build-guide.md`, and `docs/GROWTH_RETENTION_ROADMAP.md`.

### 9.1 Landing & Platform Showcase (`/`) — *[P5/G1 Full Polish; Thin Launch Entry in P1]*
1. **Purpose:** Introduce the platform to Ethiopian campus clubs, hubs, and attendees, preview live upcoming/featured events, explain the 3-step organizer + verified attendance workflow, and drive event creation or exploration.
2. **Target User & Role:** Anonymous visitor arriving via word-of-mouth or root URL; logged-in organizers/attendees returning to start an event or browse.
3. **Layout Composition:**
   - Top floating pill navbar (`Ref-1`).
   - Section 1 (`Ref-4`): Centered Hero display H1 + 2-line subtitle + dual inline CTAs (`Browse Events`, `Host Your Event`) over stacked, angled 3D preview cards showing live event pass/bootcamp previews.
   - Section 2 (`Ref-1`): Stepped 3-card asymmetric arch (`01 Publish & Select` Orange `#FF7324`, `02 Offline QR Door Scan` Pink `#FB5CA4` elevated, `03 Verified Attendance & Certs` Violet `#6528F7`).
   - Section 3 (`Ref-3`): Asymmetric 2-card interactive analytics showcase (`Attendance Breakdown` horizontal pill bars + `Conversion & Check-In Velocity` yellow/pink KPIs + sample sparkline).
   - Section 4: Upcoming Featured Campus Events grid (`EventSummary` cards, `P1–P5` real data or hidden section per `G4` "hide what is empty" rule if catalog empty).
   - Section 5 (`Ref-2`): Centered FAQ accordion (4–6 crisp hairline rows addressing free vs paid ETB tickets, offline check-in, and student privacy).
   - Section 6 (`Ref-5`): Full-width rounded Periwinkle (`#6873EB`) promotional organizer CTA banner + minimal 1-row footer.
4. **Main Components:** `FloatingPillNav`, `HeroCardStack`, `SteppedStoryCard`, `AnalyticsPreviewBento`, `EventSummaryCard`, `HairlineAccordion`, `PromoBanner`, `MinimalFooter`.
5. **Information Hierarchy:** Value Proposition H1 -> Primary Action -> Interactive Proof (Stacked Cards / Live Events) -> Workflow Clarity (`01-03`) -> Analytics Depth -> Objections (FAQ) -> Conversion Banner.
6. **Primary / Secondary Actions:** Primary: `Host an Event` (`POST /v1/events` flow after auth) & `Explore Events`; Secondary: click preview cards, expand FAQ items, jump to `/certificates/verify`.
7. **Navigation Relationships:** Links cleanly into `/events/[id]`, `/orgs/[id]`, `/login`, `/dashboard`, and `/explore`.
8. **Interactive Behavior:** Stacked cards spread on scroll; timeframe pills switch preview chart dataset; FAQ rows expand height smoothly; event cards prefetch route on hover.
9. **Loading States:** Hero + stepped editorial blocks render immediately SSR with zero skeleton wait; live event strip shows concentric rounded card skeletons (`shimmer` off in reduced motion).
10. **Empty States:** Per `GROWTH_RETENTION_ROADMAP.md` §2 ("Hide what is empty"), if zero public events are seeded yet, omit the Featured Events strip cleanly rather than rendering awkward empty cards.
11. **Error States:** If live featured events fetch fails during SSR/client hydration, fail gracefully by hiding the dynamic carousel while keeping static editorial value proposition interactive with zero crash.
12. **Success States:** Direct seamless transition into `/login` or `/dashboard/events/new` (auto-creating organizer profile on first event per `ORG-1`).
13. **Responsive Behavior:** 3-column stepped arch becomes vertical stacked rhythm on mobile (`max-width: 767px`) with `0px` stagger offset; angled hero cards tuck cleanly with reduced rotation (`-1.5deg`/`+1.5deg`) and centered aspect ratios.
14. **Light Mode Appearance:** Crisp `#FFFFFF` canvas, `#F7F7FA` outer cards, saturated Orange/Pink/Violet/Yellow/Periwinkle blocks, deep `#111114` typography.
15. **Dark Mode Appearance:** `#0B0C11` canvas, `#13151F` outer shells, `#1A1D29` inset demo windows, calibrated dark-mode accents with `rgba(255,255,255,0.08)` hairlines.
16. **Relevant Motion Specifications:** Scroll-linked Hero card fan (`M-HERO-01` & `M-HERO-02`), stepped arch staggered entrance (`M-STEP-01`), chart bar fill (`M-DATA-01`), periwinkle banner horizon rise (`M-CTA-01`).

### 9.2 Public Event Detail & Registration Drawer (`/events/[id]`) — *[P1 Mandatory Core]*
1. **Purpose:** Convert Telegram/social shared traffic into confirmed RSVPs, applications, or paid ticket purchases while rendering rich Open Graph metadata (`EVT-12`, `DSC-6`, `G1`).
2. **Target User & Role:** Public attendees (logged out or logged in), plus org staff checking preview status.
3. **Layout Composition:** Full-bleed max-`1120px` centered 2-column split on desktop:
   - **Left Column (`~60%`):** Rounded `24px` hero `cover_image.full` (`16:9`), category & format pills (`In Person` / `Online` / `Hybrid`), geometric H1 title, host organization mini-card (`OrganizationMiniProfile` + verified emerald checkmark + `Follow` pill), date/time/timezone (`Africa/Addis_Ababa`), venue address or `"Join link revealed upon confirmation"` notice (`C6`), editorial description, P3 multi-session timeline, P3 verified reviews distribution & organizer responses (`REV-2`–`REV-5`).
   - **Right Sticky Action Card (`~40%`, sticky `top: 96px`):** `#F7F7FA` (Light) / `#13151F` (Dark) `24px` container showing ticket tier selector (`available` / `few_left` / `sold_out` buckets, **never** exact remaining integers!), ETB price or `Free`, my active registration status badge (`GET /v1/me/registrations?event_id=`), primary action CTA (`Register`, `Apply Now`, `Buy Ticket`), secondary `Add to Calendar` dropdown (`.ics` file via `GET /v1/events/{id}/calendar.ics` + Google Calendar deep-link), and `Share` button.
4. **Main Components:** `EventHeroMedia`, `OrganizerMiniCard`, `FollowToggle`, `TicketTierRadioList`, `AvailabilityBadge`, `RegistrationModalDrawer` (renders `registration_questions` + clear `REG-7` organizer-visibility notice), `CalendarExportMenu`, `G1PostRSVPSuccessPrompt` (`G1`).
5. **Information Hierarchy:** Cover + Title + Date/Time + Location -> Registration CTA -> Host Trust (`verified` badge, follow count) -> Details / Schedule -> Policies (`EVT-9` paid refund text) -> Verified Reviews (`P3`).
6. **Primary / Secondary Actions:** Primary: Select tier + Submit registration (generating client UUID `Idempotency-Key` before calling `POST /v1/events/{eventId}/registrations`); Secondary: Save (`P5`), Follow organizer, Export `.ics`, Share link.
7. **Navigation Relationships:** Breadcrumb/link to `/orgs/[id]`; successful registration links directly to `/tickets/[id]` (or polls `/orders/[id]` in `P2`). Unauthenticated submit saves pending intent across `/login` and returns seamlessly!
8. **Interactive Behavior:** Tier radio switches update sticky CTA copy (`Register Free` vs `Apply — Approval Required` vs `Pay 150.00 ETB`); modal drawer opens inline on desktop or bottom sheet on mobile (`60vh`–`90dvh`) to answer `registration_questions` (short/long text, single/multi choice, numeric); P1 draft banners notify org staff (`draft` event visible to staff only with `"Publish Now"` inline bar).
9. **Loading States:** Server-rendered event data loads immediately without spinner (`SSR` + `ETag`); client registration status (`my_registration`) hydrates subtly inside the sticky box with a 1-row pill skeleton.
10. **Empty States:** Cancelled events display a clear top crimson banner (`cancelled` notice, registration disabled); past/closed events replace registration CTA with `"Registration Closed"` / `"Event Completed"` state + calendar link disabled cleanly. Optional sections (`Sessions`, `Reviews`, `Friends Going`) follow `G4` **"Hide what is empty"**.
11. **Error States:** `404 not_found` editorial page with `"Explore upcoming events"` fallback; `409 sold_out` triggers an inline shake micro-interaction + refreshes availability bucket; `429 rate_limited` shows calm countdown timer using `Retry-After`; duplicate registration `409` displays link to existing ticket/application.
12. **Success States:** Instant transition inside drawer from form -> Celebratory ticket card (`Violet`/`Emerald` check animation, inline QR preview link, `.ics` button, and in `G1` `"I'm going"` share card prompt).
13. **Responsive Behavior:** Sticky right card becomes a fixed `bottom: 0` glassmorphic mobile dock (`height: 76px`, displaying price/bucket + primary CTA) tapping open the full registration drawer above keyboard-safe area.
14. **Light & Dark Mode:** Crisp `1px` inset ring on dark poster photos (`Dark`), subtle `#F7F7FA` vs `#13151F` sticky registration column.
15. **Motion Specifications:** Cover image gentle parallax/scale settle (`M-EVT-01`), sticky drawer slide-up/morph (`M-MODAL-01`), post-registration confirmation burst (`M-TICKET-CONFIRM`).

### 9.3 Public Organization Home Page (`/orgs/[id]`) — *[P1 Mandatory Core]*
1. **Purpose:** Canonical club/community storefront showing verified status, follower count, upcoming event count, `featured_event`, paginated upcoming/past events, and follow CTA (`ORG-2`, `ORG-3`, `G2`).
2. **Target User & Role:** Prospective attendees discovering a club's calendar; org staff inspecting their public profile.
3. **Layout Composition:**
   - Editorial Header Band: Circular/squircle `80px` logo, organization H1 + emerald verified seal (if `verified: true`), bio paragraph, `Follow` toggle (`PUT`/`DELETE /v1/organizations/{id}/follow`) paired with live `follower_count` + `upcoming_count` KPI pills (`Ref-3` aesthetic).
   - **Featured Event Spotlight Card:** Rounded `28px` asymmetric hero card highlighting `featured_event` (soonest upcoming, or latest past per `API-CONTRACT-DRAFT.md`).
   - **Tabbed Events List:** Clean pill tabs (`Upcoming` | `Past`, plus `Drafts & All` visible strictly to `staff+`) rendering responsive 2-or-3 column `EventSummary` grid + keyset cursor `"Load More"` pagination (`GET /v1/organizations/{id}/events?when=...&cursor=...`).
   - **Verified Review Summary (`P3`):** Aggregate rating histogram bar (inspired by `Ref-3` pink percentage bars!) hidden if zero reviews exist.
4. **Loading / Empty / Error / States:** SSR initial payload (`ETag` + `Vary: Authorization`); `"Load More"` appends rows smoothly with staggered enter animation; zero upcoming events hides `Featured` card cleanly or displays minimal editorial empty card with CTA to `"Follow for upcoming event alerts"`.

### 9.4 Sign In & Team Invitation Accept (`/login`, `/invitations/[token]`) — *[P1 Mandatory Core]*
1. **Purpose:** Passwordless 6-digit email verification (`POST /v1/auth/login-codes` -> `/verify`), Google One-Tap/ID token login (`POST /v1/auth/google`), and seamless organization team onboarding via emailed invite link (`GET /v1/invitations/{token}` + `POST /accept`).
2. **Target User & Role:** Every new or returning user (`AUTH-1`); invited staff/checkin volunteers (`ORG-4`).
3. **Layout Composition:** Centered focused minimal card (`max-width: 440px`) on pure matte canvas with floating grainy 3D decorative badge (`03` envelope/key motif inspired by `Ref-1` Card 03) softly anchored behind top-right card edge on desktop.
4. **Interactive Behavior:**
   - Step 1 (`/login`): Email input + `"Continue with Email"` + divider + `"Continue with Google"`.
   - Step 2 (Code Verify): Animated 6-box segmented OTP input (`autocomplete="one-time-code"`, numeric mobile keypad `inputMode="numeric"`, auto-advance + full paste handling + cooldown timer on resend). Uniform server message copy respects anti-enumeration (`LoginCodeSentResponse` never reveals if account existed).
   - Invite Preview (`/invitations/[token]`): Displays **only** `OrganizationMiniProfile`, invited role pill (`staff` or `checkin`), and status (`pending`/`expired`/`revoked`/`accepted` — **never** exposes invitee email publicly!). If signed out, prompts `/login?redirect=/invitations/...`; if wrong email returns `403`, guides caller cleanly to switch accounts.
5. **Loading / Empty / Error / Success:** Rate-limit `429` triggers inline disabled cooldown; wrong code shows clear remaining-attempt micro-shake (`LoginCodeMaxAttempts = 5`); verified OTP morphs smoothly to onboarding interests (if new user in `P5`) or deep-links straight back to original event/invite!

### 9.5 My Tickets, Signed QR Pass & Attendance History (`/me/tickets`, `/tickets/[id]`, `/me/attendance`, `/certificates/verify/[code]`) — *[P1 Core + P3 Trust]*
1. **Purpose:** Reliable door-entry pass (`QR` cached in PWA storage/IndexedDB for offline venue arrival, `P1-build-guide` §3 #3), registration management, portable attendance passport (`CRT-3`), and public certificate trust check (`CRT-2`).
2. **Target User & Role:** Attendee at event door (often poor 3G); certificate verifier (employer/university).
3. **Layout Composition:**
   - `/me/tickets`: Segmented filter (`Upcoming` | `Past & Cancelled`), high-contrast tactile ticket cards shaped with subtle subtle perforated notch divider (`aspect-[16/10]` or stacked pass card).
   - `/tickets/[id]`: **Full-focus Pass View**: Always forces a high-contrast pure white `#FFFFFF` QR module container (`quiet zone >= 16px`, even in Dark Mode!) so budget optical scanners never fail to invert dark-mode QR matrices! Displays `holder_name`, `ticket_type`, `status` badge (`valid` emerald, `used` slate, `cancelled` crimson), `online_url` join button (if confirmed virtual/hybrid), download PNG/PDF (`P3`), and cancel registration confirmation modal.
   - `/me/attendance` (`P3`): Summary KPI pair matching `Ref-3` Yellow + Pink rounded tiles (`Verified Check-ins`, `Completion Rate`), timeline list of checked-in sessions, privacy toggle (`Private by default` switch), and downloadable certificates.
   - `/certificates/verify/[code]` (`P3`): Ultra-focused trust card displaying **strictly** Attendee Name, Event Title, Organization, and Issue Date (`CRT-2` privacy limit) + emerald Verified seal animation.

### 9.6 Organizer Dashboard, Event Editor, Approval Queue & Team (`/dashboard/*`) — *[P1 Mandatory Core + P2/P3 Ops]*
1. **Purpose:** End-to-end organizer command center for managing organizations, drafting/publishing events, presigning cover photos, customizing ticket types & questions, triaging oversubscribed applicants, exporting CSV, inviting team members, and monitoring P2 payouts / P3 analytics.
2. **Target User & Role:** `owner` and `staff` (`checkin` restricted to check-in & attendee views).
3. **Layout Composition:**
   - `/dashboard`: Organization switcher header + event list table/cards filtered by lifecycle tabs (`Draft`, `Published`, `Closed`, `Completed`, `Cancelled`). First-time organizer with `0` orgs sees clean `"Create Your First Event"` empty state explaining their organizer profile auto-creates automatically (`ORG-1`).
   - `/dashboard/events/[id]/edit`: Clean 2-column form builder (`Details & Schedule` + `Live Card Preview`) with drag-and-drop cover uploader calling `POST /v1/uploads/presign` -> direct binary `PUT` progress bar -> sets `{thumb, card, full}`, tabbed step bar linking to `Tickets & Pricing` (`P1` enforces free until P2 `verified: true`), `Questions & Mode` (`open` vs `approval`), and one-click `Publish Event` button (instant publish with post-publish moderation notice).
   - `/dashboard/events/[id]/registrations`: Data table + sticky multi-select action toolbar (`Approve`, `Reject`, `Waitlist` calling `POST .../decisions`), custom question answer inspection drawer, keyword/tag filters (`REG-4`), and `"Export CSV"` download (`GET .../export`, formula-sanitized backend).
   - `/dashboard/orgs/[id]/team`: Members list (`owner`/`staff`/`checkin` badges, Leave/Remove with clear `"Last owner cannot leave"` disabled tooltip guard) + Email Invite form (`staff` or `checkin`) + pending invites table (`Revoke`).
   - `/dashboard/events/[id]/analytics` (`P3`/`G1`): Direct implementation of `Ref-3` visual showcase—asymmetric bento with Traffic Source horizontal bars, Conversion KPI Yellow/Pink tiles, Session Attendance rates, and time-window sparkline!

### 9.7 Offline-Capable Door Check-In Scanner (`/checkin/[eventId]`) — *[P1 Mandatory Core]*
1. **Purpose:** Fast, error-proof, zero-network-required QR ticket validation on budget Android phones (`CHK-1`–`CHK-6`, `ADR-0016`, `P1-build-guide` §4 P1.8).
2. **Target User & Role:** `owner`, `staff`, and `checkin` personnel standing at venue entrances.
3. **Layout Composition:**
   - Top status header: Event name, **Offline Readiness Pill** (`Ready Offline · 312 tickets cached` emerald vs `Downloading manifest...` / `Pending Sync: 14 scans` amber + manual `"Sync Now"` button).
   - Center `75%` screen height: Camera QR viewfinder frame with subtle glowing `#6528F7` / `#7C4DFF` corner brackets and minimal single toggle (`Camera Scan` | `Manual Lookup`).
   - Bottom drawer / full-screen flash banner on scan:
     - **Valid First Scan:** Vivid Emerald banner (`#10B981`), attendee name, ticket tier, chime/vibration, auto-clears ready for next attendee in `1.8s` (or tap).
     - **Already Checked In / Conflict:** Vivid Amber banner showing exact prior timestamp/device (`CHK-5` / `R7`).
     - **Invalid / Tampered / Wrong Event / Cancelled:** Vivid Crimson banner with explicit reason.
   - **Performance Constraint:** Zero continuous CSS blurs/parallax/particle animations active alongside camera feed (`getUserMedia` + `BarcodeDetector` / lightweight WASM decoder) so low-end Android CPUs do not overheat or drop frames.

### 9.8 Platform Admin Console (`/admin/*`) — *[P1 Moderation + P2 Verify + P3 Reports]*
1. **Purpose:** Post-publish moderation queue (`GET /v1/admin/events`), immediate event takedown (`POST /unpublish`), user search (`GET /v1/admin/users`), P2 org payout verification, P3 review/report queues (`ADM-1`–`ADM-4`).
2. **Target User & Role:** Internal admins (`users.is_admin = true`; `403` guard + clear visual `"Admin Mode"` amber top border).
3. **Layout & Behavior:** High-density scannable moderation table ordered newest-published first (`ix_events_admin_review`), quick drawer previewing event details/cover image, `"Unpublish Event"` confirmation modal with mandatory awareness that `ever_published = true` remains locked on the record, and cursor pagination.

### 9.9 Feed, Search, Saved Events & Notifications (`/explore`, `/me/saved`, `/settings/notifications`, `/unsubscribe`) — *[P4–P5 & G2–G4]*
- **`/explore` (`P5`):** Clean search bar (`GET /v1/search/events`) + filter pills (`Category`, `City`, `This Week`, `Free`, `Online/In Person`) + ranked `"For You"` strip with subtle `ReasonBadge` (`"Matches your interest in Tech"` — `DSC-3`) and dismiss `"x"` (`POST /v1/dismissals`), silently switching to chronological variant cleanly when A/B holdout assigns `variant: "chronological"` (`DSC-8`) without visible layout breakage.
- **`/settings/notifications` & `/unsubscribe` (`P4`):** Channel matrix (`In-app`, `Email`, optional `Telegram deep-link`), granular toggles (`New events from followed orgs`, `Reminders`, `Weekly digest` `G3`), and single-click token-verified unsubscribe confirmation card.

---

## 10. Component Design System

| Component | Variants | Interactive & Async States | Light vs. Dark Visual Specs | Responsive & A11y Behavior | Motion Behavior |
|---|---|---|---|---|---|
| **Floating Pill Navbar** (`TopNav`) | Public editorial bar (`Ref-1`), Minimal check-in header (`no pills`), App utility bar | Scroll-condensed height (`76px -> 64px`), active route underline dot, unread bell badge (`P4`) | Light: `rgba(247,247,250,0.88)` pill + `#111114` ink CTA; Dark: `rgba(22,24,34,0.86)` pill + `#F4F5F8` ink CTA | `>= 1024px`: centered pill; `< 1024px`: logo + CTA + `44px` menu drawer button; `aria-current="page"` | Subtle glass blur reveal + sliding pill focus/active indicator (`layoutId`) |
| **Buttons** (`Button`) | `primary` (Violet `#6528F7`), `ink` (Black `#111114` / White `#F4F5F8`), `secondary` (`1px` border), `ghost`, `danger`, `banner-outline` (`Ref-5` translucent white) | `default`, `hover`, `active` (`scale(0.97)`), `focus-visible` (`2px` Violet ring + `2px` offset), `loading` (inline spinner keeping fixed button width!), `disabled` (`45%` opacity) | Respects contrast (`#FFF` on `#6528F7` = `5.6:1`; `#111` on `#FFCF33` = `14.1:1`) | Minimum height `44px` (`48px` on scanner & mobile sticky CTA); `min-width` preserved while loading | `140ms ease-out` color shift + tactile `scale(0.97)` press spring |
| **Editorial Event Card** (`EventSummaryCard`) | `compact-list` (horizontal mobile), `grid-card` (3:2 / 16:9), `featured-spotlight` (`Org` hero), `stacked-preview` (`Ref-4` Hero) | Default, hover lift (`-4px`), saved bookmark active (`P5`), sold-out/cancelled muted veil | Light `#F7F7FA` outer / `#FFFFFF` media frame; Dark `#13151F` outer / `ring-white/10` poster edge | Horizontal media+meta on mobile lists to maximize screen efficiency; vertical grid on `md+` | Hover `-4px` translateY + image subtle `scale(1.03)` inside `overflow-hidden` clip (`240ms`) |
| **Stepped Feature Card** (`SteppedBentoCard`) | Palette accents: `orange`, `pink`, `violet`, `periwinkle` (`Ref-1`) | Static narrative OR clickable route link (`->` bottom-right circle expands) | Light `#F8F8FB` outer shell; Dark `#13151F` outer shell + slightly desaturated vivid inner block | Desktop: 3-col arch (`02` offset `-64px`); Tablet/Mobile: vertical stack, unified inset | Viewport staggered upward glide; arrow pill slides `+4px` right inside circle on hover |
| **Analytics Bento & Charts** (`DemoBars`, `KPITile`, `TrendLine`) | Horizontal rounded pink bars (`Ref-3`), Yellow/Pink KPI square tiles, Smooth SVG line chart with dashed stems | Hover point tooltip scrub (`Ref-3` black/white pill), timeframe pill switch (`3d` .. `1y`), loading bar pulse | Light nested white `#FFFFFF` panel + `#FCD3E6` tracks; Dark nested `#1A1D29` panel + translucent pink tracks | Chart horizontally scrollable or compact 4-tick label density on `< 640px` screens; screen-reader `<table>` summary fallback | Bar width fill `0 -> pct`, KPI integer roll-up, line `pathLength` draw `0 -> 1` |
| **Form Inputs, Selects & Questions** (`Field`) | Text, textarea, search (`P5`), 6-digit segmented OTP, custom registration fields (radio/checkbox/number), slug preview prefix (`events/.../`) | `default`, `focus` (`border-strong` + `3px` violet glow), `error` (`crimson` border + inline hint), `disabled`/`readonly` | Light `#FFFFFF` w/ `#D0D3DF` stroke; Dark `#14161F` w/ `rgba(255,255,255,0.16)` stroke | `16px` font size minimum on mobile inputs so iOS Safari never auto-zooms; `aria-describedby` linked errors | Focus ring expand (`150ms`); validation error horizontal micro-shake (`+-4px`, `220ms`) |
| **Data Table & Applicant Queue** (`DataTable`) | Organizer Registration Table (`REG-3`/`REG-4`), Admin Moderation Table (`ADM-1`), Team Members Table | Sticky bulk checkbox selection bar, column sort indicators, empty filter state, pagination footer | Subtle `1px` row dividers (`Ref-2` cleanliness), selected rows tinted `8%` Violet | `< 768px` transforms multi-column applicant rows cleanly into stacked scannable cards with inline `Approve/Reject` buttons! | Bulk selection action bar slides cleanly up from bottom viewport edge (`200ms`) |
| **Modals & Bottom Sheets** (`Dialog`) | Center dialog (`max-w-lg`) desktop; bottom sheet (`rounded-t-3xl`) mobile; destructive confirm (`Cancel Event`, `Unpublish`) | Opening, open (focus trapped), closing (`Esc` / backdrop tap) | Elevated surface (`#FFFFFF` / `#1A1D29`) over `rgba(11,12,17,0.52)` blurred scrim | Mobile uses native-feeling swipe/tap bottom drawer (`env(safe-area-inset-bottom)`); desktop centers cleanly | Desktop: `scale(0.96 -> 1) + opacity`; Mobile: `translateY(100% -> 0)` (`260ms ease-out`) |
| **Hairline Accordion** (`Accordion`) | FAQ style (`Ref-2`), Event Session details (`EVT-14`), Refund policy disclosure (`EVT-9`) | Closed (`chevron 0deg`), Open (`chevron 180deg`, panel height auto-expanded), keyboard `Enter/Space` | Zero background card chrome—direct hairline dividers (`--border-subtle`) | Full-width hit area (`>= 52px` height), crisp focus indicator | Smooth `grid-template-rows: 0fr -> 1fr` + `opacity` + chevron `180deg` rotate (`220ms`) |
| **Toast & Banner Alerts** (`Toast`, `Banner`) | `success`, `warning`, `danger`, `info` (always pairs icon + label + optional `correlation_id` copy on server errors) | Entering stack (max 3 visible), auto-dismiss progress hairline (`5s`), persistent offline sync banner | Uses `--semantic-*-bg` translucent surface + crisp semantic border | Mobile renders bottom-top safe above sticky bar; screen-reader `role="status"` / `role="alert"` | Slide-in `translateY(12px) -> 0` + spring settle |
| **Tabs & Timeframe Pills** (`PillTabs`) | Outlined timeframe bar (`Ref-3` `3 days..1 year`), Org events filter (`Upcoming` \| `Past`), `My Tickets` | Default, active (`--brand-ink-cta` inverse pill), keyboard ArrowLeft/Right navigation | Light `#111114` active pill + `#FFFFFF` text; Dark `#F4F5F8` active pill + `#0B0C11` text | Horizontal touch scroll (`no-scrollbar`) if > 4 pills on narrow phones | Framer `layoutId` shared sliding background pill (`240ms cubic-bezier(0.22,1,0.36,1)`) |
| **Theme Toggle & QR Pass Frame** | `ThemeToggle` (compact icon / 3-way segmented pill), `TicketQRCard` (always high-contrast white QR bed) | `light`, `dark`, `system` + QR zoom fullscreen brightness boost | QR module background is **locked `#FFFFFF` w/ `#111114` modules** in BOTH Light & Dark Modes for scanner reliability! | Minimum `200x200px` QR box, centered with clear border | Sun/Moon icon spring rotate (`280ms`); QR tap expands gently to brightness overlay |

---

## 11. Motion Design Philosophy

### 11.1 Core Thesis: Kinetic Rhythm Over Repetition
**[Proposed Motion Behavior]** — Because the Dribbble reference's live animation was not inspectable (`Section 2.1`), this specification builds a cohesive motion language directly from the five static compositions:
1. **Physics Rooted in Editorial Paper & Tactile Cards:** Elements feel like lightweight matte card stock and smooth ink—crisp exponential deceleration (`cubic-bezier(0.22, 1, 0.36, 1)`) for arrivals and gentle damped springs (`stiffness: 320, damping: 28`) for interactive layout changes. Zero cartoonish rubber bouncing on enterprise forms or ticket passes.
2. **Never Use the Same Reveal Everywhere:** Repeating `fade-up 20px` on every block flattens hierarchy. Instead, alternate **motion signatures across sections** matching `Ref-1`–`Ref-5`:
   - *Hero (`Ref-4`):* Tight typographic mount cadence + **scroll-linked card fan expansion** (`useScroll` + `useTransform`).
   - *Stepped Trio (`Ref-1`):* Alternating **convergent arch stagger** (center card rises first, flanking cards enter slightly after from subtle left/right offsets).
   - *Analytics (`Ref-3`):* **Directional data drawing** (bars grow left-to-right, KPI numerals count up monotonically, line SVG strokes draw along `pathLength`).
   - *FAQ (`Ref-2`):* **Quiet structural stillness**—dividers wipe across cleanly, rows settle without bounce, letting open-close accordions own all motion inside the block.
   - *Promo CTA (`Ref-5`):* **Scale-up canvas containment** with foreground 3D illustration floating `12px` asynchronously above the container plane.
3. **Functional Restraint on Operational Screens:** Checkout, Registration drawers, CSV exports, and the Offline QR Scanner prioritize **instantaneous clarity** (`120ms–200ms` state transitions, **zero** decorative scroll parallax) so low-end Android phones at crowded campus entrances remain responsive and cool.

---

## 12. Scroll Transition Specifications

These specifications orchestrate how adjacent sections visually hand off continuity to one another during continuous scrolling on Desktop (`>= 1024px`) and gracefully simplify on Touch/Mobile (`Section 15`).

### 12.1 Macro Section-to-Section Choreography Map
1. **Hero -> Stacked Cards -> Stepped Feature Arch (`Ref-4` -> `Ref-1`):**
   - **Transition Technique:** *Shared Continuous Depth Stage.* At `y = 0`, the three stacked colored Hero cards (`Yellow`, `Pink`, `Violet`) sit compactly tilted (`-2.5deg`, `+1.8deg`, `-0.8deg`) peeking above the fold. As the user scrolls through the first `45vh`, scroll-linked transforms gently flatten their tilt toward `0deg`, separate their Y layers (`parallax delta`), and reveal the upper whitespace leading directly into the Stepped Feature Cards (`01`, `02`, `03`) whose exact colors (`Orange`, `Pink`, `Violet`) echo the hero stack—creating immediate chromatic continuity without any pinning!
2. **Stepped Feature Arch -> Analytics Showcase (`Ref-1` -> `Ref-3`):**
   - **Transition Technique:** *Chromatic Bridge via Section Spacing + Data Wakeup.* Leaving the stepped `01`/`02`/`03` cards, only subtle canvas background luminosity shifts (or clean `128px` editorial whitespace release) reset the eye before the wide `2-column` analytics showcase scales smoothly from `0.97 -> 1.0`. Once its threshold crosses `25%` viewport visibility, bars fill, KPIs count up, and the trend path draws—giving a distinct *"live engine running inside"* contrast after the static conceptual steps.
3. **Analytics Showcase -> Live Upcoming Events Grid / Org Proof:**
   - **Transition Technique:** *Horizon Sweep.* Horizontal cards cascade cleanly at tight `55ms` column stagger (`max 6 cards` staggered), inheriting the `24px` outer radius established above.
4. **Events Grid -> Editorial FAQ (`Ref-2`) -> Periwinkle Promo Banner (`Ref-5`) + Footer:**
   - **Transition Technique:** *De-escalation into Stillness -> High-Contrast Finale.* The FAQ intentionally strips away colored boxes into quiet hairline typography (`subtle 1px rule width 0% -> 100%`), creating visual calm that makes the final full-width Periwinkle banner (`scale 0.95 -> 1.0` + 3D ribbon/pencil floating upward) feel celebratory and unmistakable rather than noisy.

### 12.2 Concrete 9-Property Motion Specification Table (Major Scroll & Transition Beats)

| ID / Beat | Trigger | Initial State | Final State | Duration | Easing | Stagger | Scroll Behavior | Reversibility | Performance Approach |
|---|---|---|---|---|---|---|---|---|---|
| **`M-HERO-01`** Hero Headline & Dual CTAs | Mount (`> 0ms` ready, SSR text visible to prevent LCP block!) | Headline lines `translateY(14px)`, `opacity: 0.01`; CTAs `translateY(10px)`, `opacity: 0` | `translateY(0)`, `opacity: 1` | `480ms` headline / `380ms` CTAs | `cubic-bezier(0.22, 1, 0.36, 1)` | `90ms` (Line 1 -> Line 2 -> Buttons) | Mount entrance (no scroll delay above fold) | No (stays visible) | GPU `transform` + `opacity` only; SSR keeps text indexable & avoids blank LCP |
| **`M-HERO-02`** Stacked Color Hero Cards (`Ref-4`) | Continuous scroll (`0px` -> `420px` from top) | Back Yellow `-3deg, translateY(28px)`, Mid Pink `+2deg, translateY(14px)`, Front Violet `-1deg, scale(0.98)` | Spread vertically (`-18px`, `0px`, `+16px`), tilt settles toward `0deg`, front `scale(1)` | Continuous (linked to scroll progress `0..1`) | Linear mapped scroll progress (optional lightweight `useSpring` damping `mass: 0.2`) | Spatial layer multiplier (`0.6x / 0.85x / 1.15x`) | **Scroll-linked** (`useScroll` target container + `useTransform`) | **Yes** (fluidly tracks bidirectional scroll) | Single `ResizeObserver`/scroll container; `transform: translate3d(...) rotate(...)` + `will-change: transform` during visible range |
| **`M-HERO-03`** Hero 3D Orbital Ring & Floating Heart (`Ref-4`) | Mount float + subtle scroll offset | Ring `rotate(0deg)`, Heart `translateY(6px)` | Ambient idle drift (`+-6px` Y over `7s`), subtle `rotate(6deg)` on scroll | `7000ms` ambient loop; scroll-linked micro-tilt | `ease-in-out` ambient; linear scroll map | `400ms` phase offset | Ambient + **Scroll-linked** subtle Y drift (`+-16px`) | **Yes** | Composited SVG/image wrapper on GPU layer; paused when `document.hidden` or off-screen! |
| **`M-STEP-01`** Stepped `01/02/03` Cards Arch (`Ref-1`) | Intersection (`viewport amount: 0.2`, `once: true`) | Center Card `02`: `translateY(40px), scale(0.96), opacity: 0`; Card `01`: `translate(-16px, 32px), opacity: 0`; Card `03`: `translate(16px, 32px), opacity: 0` | Rests cleanly at `02` (`y: -64px` desktop arch), `01/03` (`y: 0`), `scale(1), opacity: 1` | `540ms` | `cubic-bezier(0.22, 1, 0.36, 1)` | `110ms` (`02` first -> `01` & `03` pair) | **Scroll-triggered** (`useInView` / IntersectionObserver) | No (`once: true` preserves calm backward reading) | Transform + opacity only; zero layout reflow on `y: -64px` (offset applied via padding/transform) |
| **`M-STEP-02`** Stepped Card 3D Illustration Pop | Hover on desktop card (or scroll focus settle) | `translate3d(0, 0, 0) rotate(0deg) scale(1)` | `translate3d(4px, -6px, 0) rotate(-3deg) scale(1.06)` | `260ms` | `cubic-bezier(0.34, 1.56, 0.64, 1)` | `0ms` | Triggered on card hover | **Yes** (returns on blur/leave) | Nested SVG wrapper inside outer card; overflow allowed cleanly |
| **`M-DATA-01`** Analytics Inset Container (`Ref-3`) | Intersection (`amount: 0.25`, `once: true`) | Outer pair `translateY(28px), scale(0.975), opacity: 0` | `translateY(0), scale(1), opacity: 1` | `500ms` | `cubic-bezier(0.22, 1, 0.36, 1)` | `120ms` (Left card -> Right card) | **Scroll-triggered** | No | GPU `transform` + `opacity` |
| **`M-DATA-02`** Demographics Pink Progress Bars (`Ref-3`) | Intersection inside `M-DATA-01` (`+180ms` cascade) | Inner pink bar `scaleX(0)` anchored `transform-origin: left`; `%` label `opacity: 0` | `scaleX(targetPct)` (`0.71`, `0.54`, etc.); label `opacity: 1` | `680ms` bar; `240ms` label fade-in near finish | `cubic-bezier(0.16, 1, 0.3, 1)` | `65ms` per bar top-to-bottom | **Scroll-triggered** (`once: true`) | No | Animate `transform: scaleX()` instead of `width` so **zero** browser layout recalculation occurs! |
| **`M-DATA-03`** KPI Metric Counter & Trend Line (`Ref-3`) | Intersection (`amount: 0.3`, `once: true`) | Yellow/Pink KPI count `0`; SVG line `stroke-dashoffset: length`; `+33%`/`+53%` node badges `scale(0.6), opacity: 0` | Count reaches `+44%`/`+57%`; `dashoffset: 0`; badges pop `scale(1), opacity: 1` | `850ms` line & counter; `280ms` badges (`+600ms` delay) | `cubic-bezier(0.22, 1, 0.36, 1)` | `140ms` between nodes | **Scroll-triggered** | No | SVG `pathLength` GPU stroke animation + `requestAnimationFrame` integer interpolation updating single `textContent` node |
| **`M-FAQ-01`** FAQ Hairline Rules & Rows (`Ref-2`) | Intersection (`amount: 0.2`, `once: true`) | Divider rule `scaleX(0)` left-origin; text `translateY(10px), opacity: 0` | Rule `scaleX(1)`; text `translateY(0), opacity: 1` | `420ms` | `cubic-bezier(0.22, 1, 0.36, 1)` | `60ms` per FAQ item | **Scroll-triggered** | No | `transform: scaleX()` for 1px dividers + `opacity`/`translateY` |
| **`M-CTA-01`** Periwinkle Promo Banner (`Ref-5`) | Scroll approaching bottom (`useScroll` on container `["start end", "center center"]`) | Outer container `scale(0.94), translateY(32px), opacity: 0.7`; 3D pencil/slate `translateY(28px)` | Outer `scale(1), translateY(0), opacity: 1`; foreground artwork settles `+0px` (`12px` differential) | Continuous across `35%` viewport travel (clamped at center) | Linear scroll curve mapped over `[0, 0.65]` | Artwork leads container slightly | **Scroll-linked** (subtle) | **Yes** (`0.94 -> 1` feels crisp scrolling down or back up) | `transform` & `opacity` only on bounded banner wrapper |

---

## 13. Page and Component Animation Specifications

This section defines route- and component-level choreography inside the authenticated & public application flows (`P1`–`P5`, `G1`–`G4`), avoiding heavy gimmicks while keeping the experience unmistakably alive.

| Flow / Component | Trigger | Initial -> Final State | Duration & Easing | Implementation Notes & Constraints |
|---|---|---|---|---|
| **Event Summary Grid (`Org Page` / `Explore`)** | Scroll intersection per row batch (`limit=10/20`) | `translateY(18px), scale(0.985), opacity: 0` -> `0, 1, 1` | `360ms`, `cubic-bezier(0.22, 1, 0.36, 1)`, `45ms` stagger capped at `4` items | Reset stagger index per paginated fetch (`Load More`) so newly appended cards don't wait `20 * 45ms`. |
| **Event Hero -> Sticky Registration Dock (`Event Detail`)** | Scroll past hero cover image (`> 260px`) | Subtle sticky top mini-bar (`title` + `Register` CTA on tablet/mobile or highlighted ring on desktop right card) | `220ms`, `ease-out` | Keep desktop right card CSS `position: sticky; top: 88px` (native zero-JS compositor pinning!). |
| **Registration Questions Drawer & Modal** | User clicks `Register / Apply / Buy Ticket` | Mobile bottom sheet: `translateY(100%)` -> `0%` over `rgba(11,12,17,0.5)` backdrop; Desktop dialog: `scale(0.96), opacity: 0` -> `scale(1), opacity: 1` | `260ms` open / `200ms` exit, `cubic-bezier(0.22, 1, 0.36, 1)` | Uses `AnimatePresence` + `role="dialog"` focus trap + clean exit before unmount. |
| **Free RSVP Ticket Confirmed Reveal (`G1` hook)** | `POST /v1/events/{id}/registrations` `201 confirmed` | Modal content cross-fades cleanly -> Emerald Checkmark SVG `pathLength 0 -> 1` (`320ms`) + QR Ticket Card `scale(0.94 -> 1)` + `"I'm going"` Share Prompt slide (`G1`) | `380ms` total sequence | Zero blocking redirect; confetti avoided in favor of crisp geometric ring pulse (`1` cycle) for fast mobile rendering. |
| **Paid Hold Countdown (`P2` Checkout)** | Order `pending_payment` mounts | Segmented progress bar ticks smoothly while remaining `<= 60s` pulses gently (`opacity 0.65 <-> 1`) | `1000ms` interval, `1s` transition | Tabular numerals (`tabular-nums`) prevent digit width jitter every second! |
| **Bulk Applicant Decisions (`REG-3`)** | Staff checks `>= 1` rows in registrations table | Floating bulk action bar (`Approve`, `Reject`, `Waitlist`) enters bottom center: `translateY(24px), opacity: 0` -> `0, 1` | `200ms`, `cubic-bezier(0.22, 1, 0.36, 1)` | Rows transitioning status crossfade their pill badge cleanly without jumping scroll position. |
| **Door Check-In Result Banner (`CHK-1`)** | QR decoded or manual check-in response | Instant high-contrast top/bottom sheet flash (`scale(0.96) -> 1`, border highlight pulse) | `140ms` crisp ease-out | **Strictly no camera-view blurring or slow exits** so rapid queue scanning stays effortless on low-end Android phones. |
| **Theme Switch (`Light <-> Dark`)** | Toggle click or OS change (when `System`) | `.theme-transitioning` active for `280ms`: colors morph smoothly; toggle sun/moon icon rotates `-25deg -> 0deg` | `240ms`, `cubic-bezier(0.22, 1, 0.36, 1)` | Guarded by `@media (prefers-reduced-motion: reduce)` -> instant `0ms`. |

---

## 14. Interaction and Micro-interaction Requirements

**[Proposed Motion Behavior]** — Micro-interactions keep UI responsiveness sub-`150ms` while echoing the clean tactile personality of the reference screenshots.

| Surface / Control | Feedback Behavior & Physics | Duration & Curve |
|---|---|---|
| **Navigation Links & Pill Items (`Ref-1`)** | Hover shifts text `#4A4D58 -> #111114` (Light) / `#B2B6C4 -> #F4F5F8` (Dark) with soft translucent pill tint behind hovered link; active page renders a shared sliding capsule/dot (`layoutId`). | `150ms ease-out` color; `240ms cubic-bezier(0.22, 1, 0.36, 1)` active indicator |
| **Primary & Secondary Buttons** | Hover deepens fill (`#6528F7 -> #531CE0`) or strengthens border; press scales cleanly `0.97` (desktop & touch `:active`); async submit swaps label cleanly into fixed-width inline spinner (`preserve-width` avoids layout jump). | `140ms ease-out` color; `100ms ease-in-out` press |
| **Event & Feature Cards (`Ref-1`, `Explore`)** | Desktop pointer hover lifts card `translateY(-4px)` with subtle `--shadow-md` glow; cover thumbnail inside clipped frame scales `1.03`; bottom-right circular arrow button slides `+4px` right. Touch devices use subtle `:active` opacity/scale press (`0.985`) with zero sticky hover traps! | `220ms cubic-bezier(0.22, 1, 0.36, 1)` |
| **Dropdowns & Select Popovers** | Trigger button flips chevron `180deg`; menu opens from anchor direction (`transform-origin: top center`) shifting `scale(0.95) translateY(-4px) -> scale(1) translateY(0)` + `opacity 0 -> 1`. | `160ms cubic-bezier(0.22, 1, 0.36, 1)` open; `110ms` exit |
| **Hairline FAQ & Session Accordions (`Ref-2`)** | Trigger rotates minimal chevron `180deg`; panel uses CSS Grid height transition (`grid-template-rows: 0fr -> 1fr`) + subtle inner text fade (`translateY(-4px) -> 0`) so page below pushes smoothly without hard snapping. | `220ms cubic-bezier(0.22, 1, 0.36, 1)` |
| **Forms, 6-Digit OTP & Validation** | Focus highlights `2px` Violet ring; 6-digit login code boxes scale briefly `1 -> 1.05 -> 1` upon digit fill; invalid submit runs subtle `3`-pulse horizontal shake (`0 -> -4 -> 4 -> -2 -> 0`, `220ms`) paired with explicit crimson error text (color never alone). | `150ms` focus; `220ms` validation error shake |
| **Tabs & Timeframe Pills (`Ref-3`)** | Active dark pill (`#111114` Light / `#F4F5F8` Dark) glides horizontally between selected periods (`3 days` -> `1 week` -> `1 month`) via shared layout projection while chart path morphs cleanly to new dataset! | `240ms cubic-bezier(0.22, 1, 0.36, 1)` |
| **Charts & Floating Node Tooltips (`Ref-3`)** | Hovering/tapping any point on the pink trend line shows a vertical dashed drop line + crisp pill badge (`+53%`) sliding smoothly (`transform`) between data points with instant `aria-live="polite"` value readout. | `120ms ease-out` point snap |
| **Interactive 3D Editorial Accents (`Ref-1`, `Ref-5`)** | Inside marketing cards only: pointer movement across card softly shifts the 3D SVG ornament max `+-5px` X/Y (`desktop fine pointer` only, disabled on touch & `prefers-reduced-motion`). | Linear damped spring (`stiffness: 180, damping: 22`) |
| **Theme Toggle** | Sun/moon glyph rotates & scales cleanly on click while scoped `.theme-transitioning` crossfades background/ink/borders for `240ms` (`Section 7.3`). | `240ms` transition + `280ms` icon spring |

---

## 15. Responsive Design Requirements

Per `docs/PRD.md` §10–11, Ethiopian attendees and campus door staff overwhelmingly experience the app on **Android mobile phones** over mixed mobile data, while organizers also edit events, review CSVs, and verify layouts on laptops/tablets. Mobile is a first-class composed experience—never a shrunk desktop screen.

### 15.1 Breakpoint Architecture
| Tier | Width | Typical Device | Layout Composition Changes |
|---|---|---|---|
| **Mobile** | `< 768px` (`default`) | Budget Android (`360px` wide) to large phones | Single-column flow; `16px` gutters; Event Lists switch to **compact horizontal row cards** (`88x88px` left thumbnail + crisp metadata) to show 3+ events per screen; Event Detail moves registration CTA to a fixed **bottom glassmorphic action dock** (`76px`); Applicant Tables become stacked scannable mobile cards; Stepped `01–03` Feature cards stack vertically with `0px` arch stagger. |
| **Tablet** | `768px – 1023px` (`md`) | iPad / small tablets | `24px` gutters; 2-column event summary grid; Stepped feature showcase shows `2+1` or balanced 3-col compressed (`-24px` center offset); Organizer rail switches to slide-over drawer. |
| **Standard Desktop** | `1024px – 1439px` (`lg`, `xl`) | 13"–14" organizer laptops | `32px` gutters; Centered `TopNav` pill capsule appears (`Ref-1`); Event Detail reveals sticky right registration panel (`40%` width); Organizer left sidebar (`248px`) permanently visible; Full Hero card stack & `-64px` stepped arch; Full asymmetric `Ref-3` 2-col analytics bento. |
| **Large Desktop** | `>= 1440px` (`2xl`) | External monitors | Container stays strictly capped at `1200px` marketing / `1280px` workspace (whitespace expands evenly on flanks so line lengths never exceed readable measure `68ch`!). |

### 15.2 Touch & Low-End Device Motion Adaptation Rules
1. **No Scroll-Pinned Sequences Anywhere:** In alignment with strict execution constraints and mobile usability, avoid ScrollTrigger pinning on both mobile and desktop (`position: sticky` only for useful functional sidebars/docks).
2. **Simplify Continuous Parallax on Touch (`pointer: coarse` or `< 768px`):** Disable multi-layer scroll-linked Hero rotation/parallax (`M-HERO-02`, `M-HERO-03`) on mobile screens to prevent iOS/Android address-bar resize jitter and save GPU/battery; instead render a crisp clean single tilt angle statically with fast `280ms` reveal.
3. **Typography Clamp Protection:** Hero H1 drops cleanly from `64px` desktop to `36px` mobile (`line-height: 1.1`), keeping the primary Headline + both Hero CTAs comfortably visible above the fold even on compact `360x640` viewports!

---

## 16. Accessibility Requirements

Derived from `docs/PRD.md` §11 (`"accessibility information on event pages; basic contrast and keyboard standards"`):

1. **Contrast Guarantees (Both Themes):**
   - Body copy (`<= 17px`): minimum **4.5:1** (`#4A4D58` on `#FFFFFF` = `8.3:1`; `#B2B6C4` on `#0B0C11` = `9.6:1`).
   - Display text / large UI borders / icons: minimum **3.0:1**.
   - Amber Yellow accent tiles (`#FFCF33` Light / `#E8BA24` Dark) **never** carry white text—paired strictly with `#111114` charcoal ink (`> 12:1`).
   - Ticket QR canvases (`/tickets/[id]`) lock to **pure black modules (`#111114`) on pure white (`#FFFFFF`)** in both themes so camera sensors scan cleanly.
2. **Reduced Motion (`prefers-reduced-motion: reduce`):**
   - Wrap the app root with `<MotionConfig reducedMotion="user">` (if using `motion`) AND declare global CSS fallback:
     `@media (prefers-reduced-motion: reduce) { *, *::before, *::after { animation-duration: 0.01ms !important; transition-duration: 0.01ms !important; scroll-behavior: auto !important; } }`
   - Disable ambient Hero floats (`M-HERO-03`), disable scroll-linked transforms (`M-HERO-02`), convert counters/bars (`M-DATA-02/03`) to instant final values, and make theme switches instant.
3. **Keyboard, Focus & Semantic HTML:**
   - Visible `2px solid var(--brand-primary)` with `2px` offset `:focus-visible` outlines on every interactive element (never `outline: none`).
   - Skip-to-content link at top of `layout.tsx`.
   - Every Dialog / Bottom Drawer uses native focus trapping, returns focus to trigger on close, and closes on `Escape`.
   - Custom registration forms link labels via `<label for>`, errors via `aria-describedby` + `aria-invalid="true"`, and OTP errors/timer updates via `aria-live="polite"` (urgent door-scan failures use `aria-live="assertive"`).
   - Analytics charts (`Ref-3`) render accessible visually-hidden `<table className="sr-only">` mirrors of demographic percentages and conversion series.
4. **Localization & Touch Geometry (`PRD.md` §11):**
   - Interactive controls obey `>= 44x44px` minimum target size (`48x48px` on door check-in scanner).
   - All text renders through a thin i18n dictionary layer (`messages/en.json`, future `am.json`, `om.json`), never hardcoding date formats or error strings—specifically mapping `contracts/` `ProblemError.type` codes (e.g., `sold_out`, `event_not_deletable`, `rate_limited`) to localized UI strings (`API-CONTRACT-DRAFT.md` §3).

---

## 17. Frontend Technical Guidelines

### 17.1 Existing Stack Audit (`web/`)
- **Current State (`web/.gitkeep`):** The `web/` directory is currently an empty placeholder.
- **Locked Foundation (`docs/dependencies.md` & `docs/adr/0017-uploads-and-web-stack.md`):**
  - Framework: **Next.js (App Router)** + **React** + **TypeScript**
  - Styling: **Tailwind CSS** (explicitly **no heavy UI component libraries** such as MUI or Chakra)
  - API Contract Integration: **`openapi-typescript`** generating TypeScript schemas/paths directly from `contracts/openapi/core/v1.yaml` and future `contracts/openapi/ticketing/v1.yaml`, strictly honoring OpenAPI `{id}` parameter naming (`C2`) and RFC 7807 `ProblemError` envelopes (`docs/PRD-engineering.md` §4.6).
  - Architecture Rule (`AGENTS.md` §8 & `API-CONTRACT-DRAFT.md` §3): Thin, mobile-first PWA client; Server Components compose public SSR pages (`/` showcase, `/events/[id]`, `/orgs/[id]`) cleanly in `<= 3` parallel fetches without a custom BFF; Offline Scanner persists manifests, public `/v1/checkin/keys`, and pending scan batches in **IndexedDB**.

### 17.2 Recommended Directory Architecture (`web/src/`)
```text
web/
├── public/                        # PWA manifest.json, sw.js (offline scanner shell), icons
└── src/
    ├── app/                       # Next.js App Router segments (SSR public + client workspaces)
    │   ├── layout.tsx             # Anti-flash theme script, next/font (Plus Jakarta Sans), ThemeProvider
    │   ├── (public)/              # /, /explore, /events/[id], /orgs/[id], /invitations/[token], /certificates/verify/[code]
    │   ├── (auth)/login/          # 6-digit email code & Google sign-in
    │   ├── me/                    # /me/tickets, /tickets/[id], /me/attendance, /settings/*
    │   ├── dashboard/             # Organizer workspace (/events/new, /edit, /registrations, /team, /analytics)
    │   ├── checkin/[eventId]/     # Standalone high-contrast offline QR scanner
    │   └── admin/                 # Platform moderation & verification queues
    ├── components/
    │   ├── ui/                    # Tokenized primitives: Button, Card, Dialog, Input, Accordion, PillTabs, Toast
    │   ├── motion/                # RevealBlock, StaggerGroup, HeroCardStack, CountUpMetric, DrawPath (respects reducedMotion)
    │   ├── charts/                # Accessible SVG HorizontalProgressBars & TrendSparkline (Ref-3)
    │   └── illustrations/         # Theme-aware grainy 2.5D/3D inline SVG assets
    ├── lib/
    │   ├── api/                   # Generated OpenAPI types + typed fetch wrapper (X-Correlation-Id, Idempotency-Key, auto refresh retry)
    │   ├── auth/                  # In-memory access token store + POST /v1/auth/refresh coordinator
    │   ├── offline/               # IndexedDB scanner manifest cache, WebCrypto Ed25519 QR verifier, batch sync queue
    │   └── theme/                 # ThemeContext + system media listener
    └── styles/
        └── tokens.css             # CSS variables for Light & Dark palettes mapped into Tailwind @theme
```

### 17.3 Motion Implementation Evaluation & Decision
Evaluating compatibility with `docs/dependencies.md` and low-bandwidth performance:

| Candidate Stack | Assessment | Recommendation |
|---|---|---|
| **CSS Transitions + `IntersectionObserver`** | Zero KB JS overhead; ideal for all hover/focus states, hairline accordions (`grid-template-rows`), color theme crossfades, and `P1.8` minimal pilot launch. | **Baseline default for P1.8 pilot** (`AGENTS.md` *"No design polish until after the pilot"*). |
| **`motion` (`motion/react`, `LazyMotion` `domMax`)** *(previously Framer Motion)* | Native React declarative API covering `useScroll`, `useTransform`, `useInView`, `AnimatePresence`, and shared `layoutId` pill indicators in **one** tree-shakeable package (`~18 KB` gzipped via `LazyMotion`). Avoids mixing separate libraries. **Requires formal owner approval under `docs/dependencies.md` before `npm install`.** | **Recommended single motion engine** once visual polish/landing choreography ships (`P5`/`G1` or earlier if approved). |
| **GSAP + ScrollTrigger** | Powerful for complex timeline scrubbing, **but** imperatively fights React hydration, adds ~`30 KB+` JS alongside React state, and runs against this project's constraint (*"avoid pinning every section"*, *"select the smallest appropriate combination"*). | **Do NOT use.** Avoid competing imperative + declarative animation systems. |

**Architecture Decision Summary:** Use **100% native CSS** for micro-interactions, theme crossfades, and sticky docks, paired with **one approved declarative React motion library (`motion` via `LazyMotion`)** when scroll choreography, shared `layoutId` pill tabs, and `AnimatePresence` drawers turn on—keeping initial JS payloads tiny for slow mobile connections.

### 17.4 Token Architecture (Zero Component Duplication Across Themes)
Define semantic variables in `styles/tokens.css` under `:root` (Light) and `.dark` (Dark), and expose them cleanly to Tailwind utilities (e.g., `bg-canvas`, `bg-surface`, `text-ink`, `border-hairline`, `bg-brand`). Components write `bg-surface text-ink border-hairline` once and never scatter fragile `dark:bg-...` overrides across dozens of business screens—reserving `dark:` overrides strictly for exceptional cases (like locking white QR beds or adding subtle dark poster borders).

---

## 18. Asset and Illustration Requirements

1. **Illustration Style Direction (`Ref-1`, `Ref-4`, `Ref-5`):**
   - **Recommended Format:** Custom **2.5D layered SVG illustrations with subtle SVG `<feTurbulence>` stippled noise masks** (or tiny crisp WebP fallbacks `< 25 KB`), **not** heavy 3D WebGL/Spline scenes (`Three.js` would add ~150+ KB JS and crush budget Android battery/bandwidth!).
   - **Domain Motif Translation:**
     - `01` Discovery / Reach (`Orange #FF7324`): Tilted campus ticket pass & megaphone badge breaking corner.
     - `02` Instant QR / Door Flow (`Pink #FB5CA4`): Tactile layered heart-and-QR geometric pass.
     - `03` Certificates / Verified Attendance (`Violet #6528F7`): Deep navy wax-sealed certificate envelope (directly echoing `Ref-1` Card `03`!).
     - Hero Orbital Artwork (`Ref-4`): Luminous globe/calendar rings intersecting a foreground pass card.
     - Promo Banner Artwork (`Ref-5`): Tilted organizer notebook/QR scanner tablet wrapped by an orbiting violet ribbon and angled stylus/pencil.
   - **Dark Mode Adaptation:** SVG fills bind to CSS theme accent tokens and sit over soft ambient backlight gradients inside dark cards so deep navy foreground objects retain silhouette contrast (`Section 6.2`).
2. **Cover Image Pipeline (`EVT-1`, `C3`):**
   - Organizer uploads go through `POST /v1/uploads/presign` (`image/jpeg`, `image/png`, `image/webp`, `<= 5 MiB`).
   - Display `cover_image.thumb` (`1:1` or `16:10` tiny list cards), `cover_image.card` (`16:9` grid cards), and `cover_image.full` (`16:9` event hero + Open Graph `og:image`). Always specify explicit `width`/`height` or Tailwind `aspect-video` / `aspect-[4/3]` containers to guarantee `0.00 CLS`.
3. **Avoid Stock Clipart:** Never drop generic Unsplash handshake photos onto marketing sections—use expressive geometric artwork paired strictly with real Ethiopian campus/hub event photography.

---

## 19. Implementation Priorities

Sequenced cleanly to honor both `AGENTS.md` / `P1-build-guide.md` pilot speed **and** clean readiness for full visual + motion polish:

| Stage | Scope | Dependencies | Deliverables |
|---|---|---|---|
| **Stage 0: Tokens & Theme Engine** | `tokens.css`, Tailwind theme map, SSR anti-flash script, `ThemeProvider`, `Plus Jakarta Sans` + `JetBrains Mono` setup, i18n message dictionary (`en`) + `openapi-typescript` codegen | None (ready in `P1.8`) | Working Light / Dark / System switching, accessible `ProblemError` mapping, `0` FOUC |
| **Stage 1: Core Shells & Minimal P1.8 Pilot Flows** | Public floating navbar, clean mobile bottom docks, Auth (`/login` + `/invitations/[token]`), SSR Event Page (`/events/[id]`) + `.ics` + Register Drawer, Org Page (`/orgs/[id]`), Organizer Event Editor + Presigned Cover Upload + Approval Queue + CSV, My Tickets & Locked-White QR (`/tickets/[id]`), **Offline IndexedDB Check-In Scanner** | Stage 0 + `core` (`P1.1–P1.3`) + `ticketing` (`P1.4–P1.6`) + Gateway (`P1.7`) | Functional 4+ screen P1 pilot verified on low-end Android; crisp CSS-only transitions |
| **Stage 2: Paid Checkout & Trust Surfaces (`P2` / `P3`)** | Payment redirect & safe server-confirmed `/orders/[id]` polling UI, verified org checkmark badges, ETB minor-unit price formatting, refund disclosures, multi-session timelines, `/me/attendance`, public `/certificates/verify/[code]` | Stage 1 + `payment` (`P2`) / `P3` endpoints | Complete high-trust transactional & verification UX in Light & Dark modes |
| **Stage 3: Data Visualizations & Notification Center (`P3` / `P4` / `G1`)** | `Ref-3` horizontal demographic/attendance bars, Yellow/Pink KPI stat tiles, trend sparkline chart (`Path` draw + floating node tooltips), notification drawer + `/settings/notifications` + Telegram deep-link | Stage 2 + `P3` analytics & `notification` (`P4`) | Accessible animated analytics charts with `sr-only` table mirrors |
| **Stage 4: Editorial Showcase, Illustrations & Full Scroll Choreography (`P5` / `G1`–`G4`)** | Approved `motion` (`LazyMotion`) layer, Hero stacked angled cards + scroll-linked `M-HERO-02`, Stepped `01/02/03` arch showcase + grainy SVG illustrations, FAQ hairline reveal, Periwinkle CTA banner (`Ref-5`), `/explore` ranked feed (`ReasonBadge` + A/B holdout support), `"I'm going"` share prompt + G1 poster download | Stage 3 + `discovery` (`P5`) + owner approval for `motion` in `docs/dependencies.md` | Signature continuous scroll-choreographed showcase + discovery product |

---

## 20. Open Questions and Unresolved Decisions

| # | Topic | Decision / Clarification Needed | Impacted Sections |
|---|---|---|---|
| **OQ-1** | **Approval of `motion` (`motion/react`) in `docs/dependencies.md`** | `docs/dependencies.md` currently lists only Next.js, React, TypeScript, `openapi-typescript`, and Tailwind CSS (`AGENTS.md` requires proposing any additional dependency before install). Should `motion` (`LazyMotion` bundle) be added to `docs/dependencies.md` for `Stage 4` (or earlier in `Stage 1`)? | Sec. 11–14, 17.3, 19 |
| **OQ-2** | **Dribbble Live Animation Confirmation** | Since live browser tools (`chrome_devtools`) were unavailable to inspect `dribbble.com/shots/26366091`, confirm whether any specific reference slide/video had particular timing cues beyond the 5 static screenshots analyzed here. | Sec. 2.1, 12 |
| **OQ-3** | **Early `P1` Root Route (`/`) Behavior** | Before `P5` `discovery` (`/v1/feed`) exists, should `/` render the lightweight editorial showcase + featured clubs/events preview, or redirect directly to a public event/club directory? | Sec. 8, 9.1 |
| **OQ-4** | **Production Image CDN & Resizing Provider (`C3`)** | Confirm S3 vs Cloudflare R2 + image resize strategy (`thumb`, `card`, `full`) when graduating past `ADR-0017`'s local disk adapter. | Sec. 3.3, 18.2 |
| **OQ-5** | **Launch Languages & Telegram Channel (`AGENTS.md` §10)** | Confirm initial launch locale(s) (`en` only vs `en` + Amharic `am` / Afaan Oromo `om`) and whether Telegram bot account linking enters before `P4`. | Sec. 5.1, 9.9, 16.4 |
| **OQ-6** | **Minor / Under-18 Program Consent UX (`PRD.md` §11)** | Legal/policy wording for high-school bootcamp registration forms requiring guardian consent without adding unnecessary PII fields. | Sec. 9.2 |
| **OQ-7** | **Cookie Domain Pairing for Refresh Token (`C7`)** | Confirm final staging/prod web & API origins (`SameSite=Lax` vs `SameSite=None; Secure` + CSRF origin header checks). | Sec. 3.3, 17.2 |

---

### Dual-Theme & Design Pre-Flight Verification Checklist
Before marking any frontend page (`Stage 1`–`Stage 4`) complete, verify:
- [ ] Light, Dark, and System modes render with zero initial flash (`FOUC`) on hard refresh.
- [ ] Both themes maintain `>= 4.5:1` text contrast and `>= 3:1` UI/border contrast across cards, charts, modals, and errors.
- [ ] Yellow `#FFCF33`/`#E8BA24` tiles strictly pair with dark `#111114` ink; `/tickets/[id]` QR beds stay `#FFFFFF` in Dark Mode.
- [ ] `prefers-reduced-motion: reduce` disables continuous scroll transforms, floats, and theme-switch animations cleanly.
- [ ] `cover_image` posters keep `ring-white/10` separation in Dark Mode and exact `aspect-*` boxes (`CLS = 0`).
- [ ] Mobile (`360px` width) has zero horizontal scrollbars, `>= 44px` tap targets, bottom-sheet dialogs, and functional offline QR scanning.
