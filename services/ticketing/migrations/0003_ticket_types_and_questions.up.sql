-- Phase P1.4: Ticket types with atomic capacity invariant, registration settings, and questions (docs/schema-p1.md §3.2).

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

CREATE INDEX ix_ticket_types_event_id ON ticket_types (event_id, position, created_at, id);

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
