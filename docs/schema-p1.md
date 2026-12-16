# P1 database schema and ERD

**Status:** Draft v0.1
**Date:** 16 December 2026
**Applies to:** Phase P1 (`core` and `ticketing` free-flow core). Builds on `0001_infrastructure` from `docs/schema-p0.md`.
**Follows:** `AGENTS.md`, `docs/PRD.md`, `docs/PRD-engineering.md`, `docs/API-CONTRACT-DRAFT.md`, `docs/schema-p0.md` (§3 conventions).

---

## 1. Boundary & ownership overview

P1 adds business tables only inside `core` and `ticketing`. Each service connects strictly as its own role (`core_svc`, `ticketing_svc`). **There are zero cross-database foreign keys or cross-database queries.**

| Service database | Migrations added in P1 | Tables created |
|---|---|---|
| `core` (`core_svc`) | `0002_auth`, `0003_organizations`, `0004_events` | `users`, `auth_identities`, `email_login_codes`, `refresh_tokens`, `organizations`, `organization_members`, `organization_invitations`, `organization_follows`, `categories`, `tags`, `events`, `event_tags` |
| `ticketing` (`ticketing_svc`) | `0002_read_models`, `0003_ticket_types_and_questions`, `0004_registrations_and_tickets`, `0005_checkins` | `organizations_rm`, `organization_members_rm`, `events_rm`, `users_rm`, `ticket_types`, `registration_settings`, `registration_questions`, `registrations`, `registration_answers`, `tickets`, `checkin_conflicts`, `qr_signing_keys` |

**Privacy & event-contract rule:** contact details (`email`, `phone`) and secrets (`email_login_codes`, raw invitation tokens) stay inside `core` and are **never** emitted into RabbitMQ events (`core` sends secret-bearing emails directly via `net/smtp`). When `ticketing` needs an attendee's email for manual check-in lookup or organizer CSV export, it resolves contact details over internal gRPC (`core.v1.UserDirectoryService`) rather than storing raw emails from broker events.

---

## 2. `core` database (`0002`–`0004`)

### 2.1 `0002_auth`

```sql
CREATE TABLE users (
    id         UUID        NOT NULL,
    email      TEXT        NOT NULL, -- normalized lowercase
    name       TEXT        NOT NULL DEFAULT '',
    city       TEXT,
    language   TEXT        NOT NULL DEFAULT 'en',
    phone      TEXT,
    is_admin   BOOLEAN     NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    CONSTRAINT pk_users PRIMARY KEY (id),
    CONSTRAINT uq_users_email UNIQUE (email),
    CONSTRAINT ck_users_email CHECK (email = lower(email) AND position('@' IN email) > 1),
    CONSTRAINT ck_users_language CHECK (length(language) BETWEEN 2 AND 10)
);

CREATE TABLE auth_identities (
    id               UUID        NOT NULL,
    user_id          UUID        NOT NULL,
    provider         TEXT        NOT NULL,
    provider_subject TEXT        NOT NULL,
    created_at       TIMESTAMPTZ NOT NULL,
    CONSTRAINT pk_auth_identities PRIMARY KEY (id),
    CONSTRAINT fk_auth_identities_user FOREIGN KEY (user_id) REFERENCES users (id),
    CONSTRAINT uq_auth_identities_provider_subject UNIQUE (provider, provider_subject),
    CONSTRAINT ck_auth_identities_provider CHECK (provider IN ('email_code', 'google'))
);

CREATE INDEX ix_auth_identities_user_id ON auth_identities (user_id);

CREATE TABLE email_login_codes (
    id           UUID        NOT NULL,
    email        TEXT        NOT NULL,
    code_hash    TEXT        NOT NULL,
    attempts     INTEGER     NOT NULL DEFAULT 0,
    max_attempts INTEGER     NOT NULL DEFAULT 5,
    expires_at   TIMESTAMPTZ NOT NULL,
    consumed_at  TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL,
    CONSTRAINT pk_email_login_codes PRIMARY KEY (id),
    CONSTRAINT ck_email_login_codes_email CHECK (email = lower(email) AND position('@' IN email) > 1),
    CONSTRAINT ck_email_login_codes_attempts CHECK (attempts >= 0 AND attempts <= max_attempts),
    CONSTRAINT ck_email_login_codes_max_attempts CHECK (max_attempts > 0)
);

CREATE INDEX ix_email_login_codes_email_active
    ON email_login_codes (email, created_at DESC)
    WHERE consumed_at IS NULL;

CREATE TABLE refresh_tokens (
    id         UUID        NOT NULL,
    user_id    UUID        NOT NULL,
    family_id  UUID        NOT NULL,
    token_hash TEXT        NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    rotated_at TIMESTAMPTZ,
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL,
    CONSTRAINT pk_refresh_tokens PRIMARY KEY (id),
    CONSTRAINT fk_refresh_tokens_user FOREIGN KEY (user_id) REFERENCES users (id),
    CONSTRAINT uq_refresh_tokens_token_hash UNIQUE (token_hash)
);

CREATE INDEX ix_refresh_tokens_user_id ON refresh_tokens (user_id);
CREATE INDEX ix_refresh_tokens_family_id ON refresh_tokens (family_id);
```

**Design notes:**
- `family_id` enables reuse detection: if an already-rotated `refresh_tokens` row is presented again, `core` revokes the entire `family_id`.
- `code_hash` and `token_hash` store keyed hashes/SHA-256 digests so raw 6-digit codes and refresh tokens are never persisted at rest.

### 2.2 `0003_organizations`

```sql
CREATE TABLE organizations (
    id          UUID        NOT NULL,
    slug        TEXT        NOT NULL,
    name        TEXT        NOT NULL,
    description TEXT        NOT NULL DEFAULT '',
    logo_url    TEXT,
    verified    BOOLEAN     NOT NULL DEFAULT FALSE, -- used for paid events in P2
    created_by  UUID        NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL,
    updated_at  TIMESTAMPTZ NOT NULL,
    CONSTRAINT pk_organizations PRIMARY KEY (id),
    CONSTRAINT uq_organizations_slug UNIQUE (slug),
    CONSTRAINT fk_organizations_created_by FOREIGN KEY (created_by) REFERENCES users (id),
    CONSTRAINT ck_organizations_slug CHECK (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$'),
    CONSTRAINT ck_organizations_name CHECK (length(trim(name)) > 0)
);

CREATE TABLE organization_members (
    organization_id UUID        NOT NULL,
    user_id         UUID        NOT NULL,
    role            TEXT        NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL,
    updated_at      TIMESTAMPTZ NOT NULL,
    CONSTRAINT pk_organization_members PRIMARY KEY (organization_id, user_id),
    CONSTRAINT fk_organization_members_org FOREIGN KEY (organization_id) REFERENCES organizations (id),
    CONSTRAINT fk_organization_members_user FOREIGN KEY (user_id) REFERENCES users (id),
    CONSTRAINT ck_organization_members_role CHECK (role IN ('owner', 'staff', 'checkin'))
);

CREATE INDEX ix_organization_members_user_id ON organization_members (user_id);

CREATE TABLE organization_invitations (
    id              UUID        NOT NULL,
    organization_id UUID        NOT NULL,
    email           TEXT        NOT NULL,
    role            TEXT        NOT NULL,
    token_hash      TEXT        NOT NULL,
    invited_by      UUID        NOT NULL,
    expires_at      TIMESTAMPTZ NOT NULL,
    accepted_at     TIMESTAMPTZ,
    revoked_at      TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL,
    CONSTRAINT pk_organization_invitations PRIMARY KEY (id),
    CONSTRAINT fk_organization_invitations_org FOREIGN KEY (organization_id) REFERENCES organizations (id),
    CONSTRAINT fk_organization_invitations_invited_by FOREIGN KEY (invited_by) REFERENCES users (id),
    CONSTRAINT uq_organization_invitations_token_hash UNIQUE (token_hash),
    CONSTRAINT ck_organization_invitations_email CHECK (email = lower(email) AND position('@' IN email) > 1),
    CONSTRAINT ck_organization_invitations_role CHECK (role IN ('staff', 'checkin')),
    CONSTRAINT ck_organization_invitations_state CHECK (NOT (accepted_at IS NOT NULL AND revoked_at IS NOT NULL))
);

CREATE UNIQUE INDEX uq_organization_invitations_pending_email
    ON organization_invitations (organization_id, email)
    WHERE accepted_at IS NULL AND revoked_at IS NULL;

CREATE TABLE organization_follows (
    user_id         UUID        NOT NULL,
    organization_id UUID        NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL,
    CONSTRAINT pk_organization_follows PRIMARY KEY (user_id, organization_id),
    CONSTRAINT fk_organization_follows_user FOREIGN KEY (user_id) REFERENCES users (id),
    CONSTRAINT fk_organization_follows_org FOREIGN KEY (organization_id) REFERENCES organizations (id)
);

CREATE INDEX ix_organization_follows_org_id ON organization_follows (organization_id);
```

**Invariants:**
- **Last-owner invariant:** `DELETE /v1/organizations/{id}/members/{userId}` locks the `organizations` row (`SELECT ... FOR UPDATE`), counts `role = 'owner'`, and rejects removing or leaving the final owner with `409`.
- Removing or changing a member writes `organization.member_changed` to `core.outbox_events` in the same transaction.

### 2.3 `0004_events`

```sql
CREATE TABLE categories (
    id         UUID        NOT NULL,
    slug       TEXT        NOT NULL,
    name       TEXT        NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    CONSTRAINT pk_categories PRIMARY KEY (id),
    CONSTRAINT uq_categories_slug UNIQUE (slug),
    CONSTRAINT ck_categories_slug CHECK (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$')
);

CREATE TABLE tags (
    id         UUID        NOT NULL,
    slug       TEXT        NOT NULL,
    name       TEXT        NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    CONSTRAINT pk_tags PRIMARY KEY (id),
    CONSTRAINT uq_tags_slug UNIQUE (slug),
    CONSTRAINT ck_tags_slug CHECK (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$')
);

CREATE TABLE events (
    id                        UUID        NOT NULL,
    organization_id           UUID        NOT NULL,
    slug                      TEXT        NOT NULL,
    title                     TEXT        NOT NULL,
    description               TEXT        NOT NULL DEFAULT '',
    category_id               UUID,
    status                    TEXT        NOT NULL DEFAULT 'draft',
    ever_published            BOOLEAN     NOT NULL DEFAULT FALSE,
    published_at              TIMESTAMPTZ,
    unpublished_by_admin_at   TIMESTAMPTZ,
    starts_at                 TIMESTAMPTZ NOT NULL,
    ends_at                   TIMESTAMPTZ NOT NULL,
    timezone                  TEXT        NOT NULL DEFAULT 'Africa/Addis_Ababa',
    city                      TEXT        NOT NULL DEFAULT '', -- normalized city name for G3/P5 filters
    format                    TEXT        NOT NULL,
    venue_name                TEXT,
    venue_address             TEXT,
    online_url                TEXT,
    cover_image               JSONB, -- {"thumb": "...", "card": "...", "full": "..."}
    created_by                UUID        NOT NULL,
    created_at                TIMESTAMPTZ NOT NULL,
    updated_at                TIMESTAMPTZ NOT NULL,
    CONSTRAINT pk_events PRIMARY KEY (id),
    CONSTRAINT fk_events_org FOREIGN KEY (organization_id) REFERENCES organizations (id),
    CONSTRAINT fk_events_category FOREIGN KEY (category_id) REFERENCES categories (id),
    CONSTRAINT fk_events_created_by FOREIGN KEY (created_by) REFERENCES users (id),
    CONSTRAINT uq_events_slug UNIQUE (slug),
    CONSTRAINT ck_events_slug CHECK (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$'),
    CONSTRAINT ck_events_title CHECK (length(trim(title)) > 0),
    CONSTRAINT ck_events_status CHECK (status IN ('draft', 'published', 'closed', 'completed', 'cancelled')),
    CONSTRAINT ck_events_format CHECK (format IN ('in_person', 'online', 'hybrid')),
    CONSTRAINT ck_events_time_order CHECK (ends_at >= starts_at),
    CONSTRAINT ck_events_published_flag CHECK (status = 'draft' OR ever_published = TRUE)
);

CREATE INDEX ix_events_org_starts ON events (organization_id, starts_at, id);
CREATE INDEX ix_events_public_city_starts ON events (city, starts_at, id) WHERE status = 'published';
CREATE INDEX ix_events_admin_review ON events (published_at DESC, id) WHERE status = 'published';

CREATE TABLE event_tags (
    event_id UUID NOT NULL,
    tag_id   UUID NOT NULL,
    CONSTRAINT pk_event_tags PRIMARY KEY (event_id, tag_id),
    CONSTRAINT fk_event_tags_event FOREIGN KEY (event_id) REFERENCES events (id) ON DELETE CASCADE,
    CONSTRAINT fk_event_tags_tag FOREIGN KEY (tag_id) REFERENCES tags (id)
);
```

**Notes:**
- `ever_published = TRUE` is set on first publish and never cleared, even if an admin later takes the event down; `DELETE /v1/events/{id}` checks `status = 'draft' AND ever_published = FALSE` and returns `409 event_not_deletable` otherwise.
- `cover_image` is nullable `JSONB` conforming to the contract's `{thumb, card, full}` variant shape.
- Structured `city` and `category_id` prepare cleanly for G3 city/category pages and P5 discovery search without schema changes.

---

## 3. `ticketing` database (`0002`–`0005`)

### 3.1 `0002_read_models`

Local read models populated asynchronously via RabbitMQ (`inbox_messages` deduplication `R10`) from `core` outbox events.

```sql
CREATE TABLE organizations_rm (
    organization_id UUID        NOT NULL, -- logical reference to core.organizations.id
    slug            TEXT        NOT NULL,
    name            TEXT        NOT NULL,
    verified        BOOLEAN     NOT NULL DEFAULT FALSE,
    updated_at      TIMESTAMPTZ NOT NULL,
    CONSTRAINT pk_organizations_rm PRIMARY KEY (organization_id)
);

CREATE TABLE organization_members_rm (
    organization_id UUID        NOT NULL, -- logical reference to core.organizations.id
    user_id         UUID        NOT NULL, -- logical reference to core.users.id
    role            TEXT        NOT NULL,
    updated_at      TIMESTAMPTZ NOT NULL,
    CONSTRAINT pk_organization_members_rm PRIMARY KEY (organization_id, user_id),
    CONSTRAINT ck_organization_members_rm_role CHECK (role IN ('owner', 'staff', 'checkin'))
);

CREATE INDEX ix_organization_members_rm_user_id ON organization_members_rm (user_id);

CREATE TABLE events_rm (
    event_id        UUID        NOT NULL, -- logical reference to core.events.id
    organization_id UUID        NOT NULL, -- logical reference to core.organizations.id
    slug            TEXT        NOT NULL,
    title           TEXT        NOT NULL,
    status          TEXT        NOT NULL,
    starts_at       TIMESTAMPTZ NOT NULL,
    ends_at         TIMESTAMPTZ NOT NULL,
    timezone        TEXT        NOT NULL,
    updated_at      TIMESTAMPTZ NOT NULL,
    CONSTRAINT pk_events_rm PRIMARY KEY (event_id),
    CONSTRAINT ck_events_rm_status CHECK (status IN ('draft', 'published', 'closed', 'completed', 'cancelled'))
);

CREATE INDEX ix_events_rm_org_id ON events_rm (organization_id);

CREATE TABLE users_rm (
    user_id      UUID        NOT NULL, -- logical reference to core.users.id
    display_name TEXT        NOT NULL DEFAULT '',
    updated_at   TIMESTAMPTZ NOT NULL,
    CONSTRAINT pk_users_rm PRIMARY KEY (user_id)
);
```

### 3.2 `0003_ticket_types_and_questions`

```sql
CREATE TABLE ticket_types (
    id                 UUID        NOT NULL,
    event_id           UUID        NOT NULL, -- logical reference to core.events.id
    name               TEXT        NOT NULL,
    description        TEXT        NOT NULL DEFAULT '',
    price_amount_minor BIGINT      NOT NULL DEFAULT 0,
    currency           CHAR(3)     NOT NULL DEFAULT 'ETB',
    capacity           INTEGER, -- NULL means unlimited within event_capacity
    sold_count         INTEGER     NOT NULL DEFAULT 0,
    held_count         INTEGER     NOT NULL DEFAULT 0,
    sales_start_at     TIMESTAMPTZ,
    sales_end_at       TIMESTAMPTZ,
    position           INTEGER     NOT NULL DEFAULT 0,
    created_at         TIMESTAMPTZ NOT NULL,
    updated_at         TIMESTAMPTZ NOT NULL,
    CONSTRAINT pk_ticket_types PRIMARY KEY (id),
    CONSTRAINT ck_ticket_types_name CHECK (length(trim(name)) > 0),
    CONSTRAINT ck_ticket_types_price CHECK (price_amount_minor >= 0),
    CONSTRAINT ck_ticket_types_currency CHECK (currency ~ '^[A-Z]{3}$'),
    CONSTRAINT ck_ticket_types_counts CHECK (sold_count >= 0 AND held_count >= 0),
    CONSTRAINT ck_ticket_types_capacity CHECK (
        capacity IS NULL OR (capacity >= 0 AND sold_count + held_count <= capacity)
    ),
    CONSTRAINT ck_ticket_types_sales_window CHECK (
        sales_start_at IS NULL OR sales_end_at IS NULL OR sales_end_at >= sales_start_at
    )
);

CREATE INDEX ix_ticket_types_event_id ON ticket_types (event_id, position);

CREATE TABLE registration_settings (
    event_id         UUID        NOT NULL, -- logical reference to core.events.id
    mode             TEXT        NOT NULL DEFAULT 'open',
    event_capacity   INTEGER,
    waitlist_enabled BOOLEAN     NOT NULL DEFAULT FALSE,
    created_at       TIMESTAMPTZ NOT NULL,
    updated_at       TIMESTAMPTZ NOT NULL,
    CONSTRAINT pk_registration_settings PRIMARY KEY (event_id),
    CONSTRAINT ck_registration_settings_mode CHECK (mode IN ('open', 'approval', 'application')),
    CONSTRAINT ck_registration_settings_capacity CHECK (event_capacity IS NULL OR event_capacity >= 0)
);

CREATE TABLE registration_questions (
    id            UUID        NOT NULL,
    event_id      UUID        NOT NULL, -- logical reference to core.events.id
    position      INTEGER     NOT NULL,
    label         TEXT        NOT NULL,
    question_type TEXT        NOT NULL,
    required      BOOLEAN     NOT NULL DEFAULT FALSE,
    options       JSONB,
    created_at    TIMESTAMPTZ NOT NULL,
    updated_at    TIMESTAMPTZ NOT NULL,
    CONSTRAINT pk_registration_questions PRIMARY KEY (id),
    CONSTRAINT uq_registration_questions_event_pos UNIQUE (event_id, position),
    CONSTRAINT ck_registration_questions_type CHECK (
        question_type IN ('short_text', 'long_text', 'single_choice', 'multiple_choice', 'number')
    ),
    CONSTRAINT ck_registration_questions_position CHECK (position >= 0),
    CONSTRAINT ck_registration_questions_label CHECK (length(trim(label)) > 0)
);
```

**Critical invariant (`R1`):**
All seat reservations/confirmations mutate `ticket_types` via conditional atomic update:
```sql
UPDATE ticket_types
SET sold_count = sold_count + 1, updated_at = $2
WHERE id = $1
  AND (capacity IS NULL OR sold_count + held_count + 1 <= capacity)
RETURNING id, sold_count, held_count, capacity;
```
Zero rows returned -> `409 sold_out`. `ck_ticket_types_capacity` acts as the final database-level safety net.

### 3.3 `0004_registrations_and_tickets`

```sql
CREATE TABLE registrations (
    id             UUID        NOT NULL,
    event_id       UUID        NOT NULL, -- logical reference to core.events.id
    ticket_type_id UUID        NOT NULL,
    user_id        UUID        NOT NULL, -- logical reference to core.users.id
    holder_name    TEXT        NOT NULL,
    status         TEXT        NOT NULL,
    decided_by     UUID, -- logical reference to core.users.id
    decided_at     TIMESTAMPTZ,
    cancelled_at   TIMESTAMPTZ,
    created_at     TIMESTAMPTZ NOT NULL,
    updated_at     TIMESTAMPTZ NOT NULL,
    CONSTRAINT pk_registrations PRIMARY KEY (id),
    CONSTRAINT fk_registrations_ticket_type FOREIGN KEY (ticket_type_id) REFERENCES ticket_types (id),
    CONSTRAINT ck_registrations_status CHECK (
        status IN ('submitted', 'confirmed', 'rejected', 'waitlisted', 'cancelled', 'pending_payment')
    )
);

-- Enforces at most one active registration per user per event at the database level.
CREATE UNIQUE INDEX uq_registrations_active_user_event
    ON registrations (event_id, user_id)
    WHERE status IN ('submitted', 'confirmed', 'waitlisted', 'pending_payment');

CREATE INDEX ix_registrations_user_event ON registrations (user_id, event_id);
CREATE INDEX ix_registrations_event_status_created ON registrations (event_id, status, created_at, id);

CREATE TABLE registration_answers (
    registration_id UUID        NOT NULL,
    question_id     UUID        NOT NULL,
    answer_value    TEXT        NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL,
    CONSTRAINT pk_registration_answers PRIMARY KEY (registration_id, question_id),
    CONSTRAINT fk_registration_answers_reg FOREIGN KEY (registration_id) REFERENCES registrations (id),
    CONSTRAINT fk_registration_answers_question FOREIGN KEY (question_id) REFERENCES registration_questions (id)
);

CREATE TABLE tickets (
    id                UUID        NOT NULL,
    registration_id   UUID        NOT NULL,
    event_id          UUID        NOT NULL, -- logical reference to core.events.id
    ticket_type_id    UUID        NOT NULL,
    user_id           UUID        NOT NULL, -- logical reference to core.users.id
    holder_name       TEXT        NOT NULL,
    status            TEXT        NOT NULL DEFAULT 'valid',
    qr_key_id         TEXT        NOT NULL,
    qr_token          TEXT        NOT NULL,
    checked_in_at     TIMESTAMPTZ,
    checked_in_by     UUID, -- logical reference to core.users.id
    checkin_device_id TEXT,
    issued_at         TIMESTAMPTZ NOT NULL,
    cancelled_at      TIMESTAMPTZ,
    created_at        TIMESTAMPTZ NOT NULL,
    updated_at        TIMESTAMPTZ NOT NULL,
    CONSTRAINT pk_tickets PRIMARY KEY (id),
    CONSTRAINT fk_tickets_registration FOREIGN KEY (registration_id) REFERENCES registrations (id),
    CONSTRAINT fk_tickets_ticket_type FOREIGN KEY (ticket_type_id) REFERENCES ticket_types (id),
    CONSTRAINT uq_tickets_registration UNIQUE (registration_id),
    CONSTRAINT ck_tickets_status CHECK (status IN ('valid', 'used', 'cancelled')),
    CONSTRAINT ck_tickets_checkin_consistent CHECK ((status = 'used') = (checked_in_at IS NOT NULL))
);

CREATE INDEX ix_tickets_user_issued ON tickets (user_id, issued_at DESC);
CREATE INDEX ix_tickets_event_valid ON tickets (event_id) WHERE status = 'valid';
```

### 3.4 `0005_checkins`

```sql
CREATE TABLE qr_signing_keys (
    key_id         TEXT        NOT NULL,
    public_key_b64 TEXT        NOT NULL,
    algorithm      TEXT        NOT NULL DEFAULT 'Ed25519',
    active         BOOLEAN     NOT NULL DEFAULT TRUE,
    created_at     TIMESTAMPTZ NOT NULL,
    retired_at     TIMESTAMPTZ,
    CONSTRAINT pk_qr_signing_keys PRIMARY KEY (key_id),
    CONSTRAINT ck_qr_signing_keys_alg CHECK (algorithm = 'Ed25519')
);

CREATE TABLE checkin_conflicts (
    id                UUID        NOT NULL,
    event_id          UUID        NOT NULL, -- logical reference to core.events.id
    ticket_id         UUID        NOT NULL,
    device_id         TEXT        NOT NULL,
    scanned_at        TIMESTAMPTZ NOT NULL,
    winner_scanned_at TIMESTAMPTZ NOT NULL,
    winner_device_id  TEXT,
    resolution        TEXT        NOT NULL,
    recorded_at       TIMESTAMPTZ NOT NULL,
    CONSTRAINT pk_checkin_conflicts PRIMARY KEY (id),
    CONSTRAINT fk_checkin_conflicts_ticket FOREIGN KEY (ticket_id) REFERENCES tickets (id),
    CONSTRAINT ck_checkin_conflicts_resolution CHECK (
        resolution IN ('kept_existing', 'replaced_with_earlier', 'duplicate_batch')
    )
);

CREATE INDEX ix_checkin_conflicts_event_recorded ON checkin_conflicts (event_id, recorded_at DESC);
```

**Critical invariants (`R6`, `R7`):**
- **Online single scan (`R6`):**
  ```sql
  UPDATE tickets
  SET status = 'used',
      checked_in_at = $3,
      checked_in_by = $4,
      checkin_device_id = $5,
      updated_at = $3
  WHERE id = $1 AND event_id = $2 AND status = 'valid' AND checked_in_at IS NULL
  RETURNING id, checked_in_at;
  ```
- **Offline batch sync (`R7`):** locks `tickets` (`SELECT ... FOR UPDATE`), treats exact `(checkin_device_id, checked_in_at)` retries as idempotent duplicates, keeps or replaces with the earliest valid `scanned_at`, and inserts an append-only row into `checkin_conflicts`.

---

## 4. Schema-level ERD (P1 core + ticketing)

```mermaid
erDiagram
    USERS ||--o{ ORGANIZATION_MEMBERS : joins
    ORGANIZATIONS ||--o{ ORGANIZATION_MEMBERS : has
    ORGANIZATIONS ||--o{ ORGANIZATION_INVITATIONS : sends
    ORGANIZATIONS ||--o{ ORGANIZATION_FOLLOWS : receives
    ORGANIZATIONS ||--o{ EVENTS : hosts
    CATEGORIES ||--o{ EVENTS : classifies
    EVENTS ||--o{ EVENT_TAGS : tagged_with
    TAGS ||--o{ EVENT_TAGS : applies

    TICKET_TYPES ||--o{ REGISTRATIONS : selected_by
    REGISTRATIONS ||--o{ REGISTRATION_ANSWERS : includes
    REGISTRATION_QUESTIONS ||--o{ REGISTRATION_ANSWERS : answered_in
    REGISTRATIONS ||--o| TICKETS : issues
    TICKETS ||--o{ CHECKIN_CONFLICTS : logs
```

*(Note: cross-service arrows between `core` and `ticketing` are RabbitMQ events, not SQL foreign keys.)*

---

## 5. Down migrations

Each `.down.sql` drops objects in reverse foreign-key dependency order:
- `core`:
  - `0004_events.down.sql`: `event_tags`, `events`, `tags`, `categories`
  - `0003_organizations.down.sql`: `organization_follows`, `organization_invitations`, `organization_members`, `organizations`
  - `0002_auth.down.sql`: `refresh_tokens`, `email_login_codes`, `auth_identities`, `users`
- `ticketing`:
  - `0005_checkins.down.sql`: `checkin_conflicts`, `qr_signing_keys`
  - `0004_registrations_and_tickets.down.sql`: `tickets`, `registration_answers`, `registrations`
  - `0003_ticket_types_and_questions.down.sql`: `registration_questions`, `registration_settings`, `ticket_types`
  - `0002_read_models.down.sql`: `users_rm`, `events_rm`, `organization_members_rm`, `organizations_rm`
