-- Phase P1.5: Registrations, custom answers, and issued free tickets (docs/schema-p1.md §3.3).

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
    CONSTRAINT fk_registrations_ticket_type FOREIGN KEY (ticket_type_id) REFERENCES ticket_types (id) ON DELETE RESTRICT,
    CONSTRAINT ck_registrations_holder_name CHECK (length(trim(holder_name)) > 0),
    CONSTRAINT ck_registrations_status CHECK (
        status IN ('submitted', 'confirmed', 'rejected', 'waitlisted', 'cancelled', 'pending_payment')
    )
);

-- Enforces at most one active registration per user per event at the database level (REG-6).
CREATE UNIQUE INDEX uq_registrations_active_user_event
    ON registrations (event_id, user_id)
    WHERE status IN ('submitted', 'confirmed', 'waitlisted', 'pending_payment');

CREATE INDEX ix_registrations_user_event ON registrations (user_id, event_id, created_at DESC, id DESC);
CREATE INDEX ix_registrations_event_status_created ON registrations (event_id, status, created_at, id);

CREATE TABLE registration_answers (
    registration_id UUID        NOT NULL,
    question_id     UUID        NOT NULL,
    answer_value    TEXT        NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL,
    CONSTRAINT pk_registration_answers PRIMARY KEY (registration_id, question_id),
    CONSTRAINT fk_registration_answers_reg FOREIGN KEY (registration_id) REFERENCES registrations (id) ON DELETE CASCADE,
    CONSTRAINT fk_registration_answers_question FOREIGN KEY (question_id) REFERENCES registration_questions (id) ON DELETE RESTRICT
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
    CONSTRAINT fk_tickets_registration FOREIGN KEY (registration_id) REFERENCES registrations (id) ON DELETE RESTRICT,
    CONSTRAINT fk_tickets_ticket_type FOREIGN KEY (ticket_type_id) REFERENCES ticket_types (id) ON DELETE RESTRICT,
    CONSTRAINT uq_tickets_registration UNIQUE (registration_id),
    CONSTRAINT ck_tickets_holder_name CHECK (length(trim(holder_name)) > 0),
    CONSTRAINT ck_tickets_status CHECK (status IN ('valid', 'used', 'cancelled')),
    CONSTRAINT ck_tickets_checkin_consistent CHECK ((status = 'used') = (checked_in_at IS NOT NULL))
);

CREATE INDEX ix_tickets_user_issued ON tickets (user_id, issued_at DESC, id DESC);
CREATE INDEX ix_tickets_event_valid ON tickets (event_id) WHERE status = 'valid';
