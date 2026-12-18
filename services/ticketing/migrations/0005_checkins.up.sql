-- Phase P1.6: Dedicated Ed25519 QR public keys (separate from JWT) and offline check-in conflict log (docs/schema-p1.md §3.4).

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
    CONSTRAINT fk_checkin_conflicts_ticket FOREIGN KEY (ticket_id) REFERENCES tickets (id) ON DELETE RESTRICT,
    CONSTRAINT ck_checkin_conflicts_resolution CHECK (
        resolution IN ('kept_existing', 'replaced_with_earlier', 'duplicate_batch')
    )
);

CREATE INDEX ix_checkin_conflicts_event_recorded ON checkin_conflicts (event_id, recorded_at DESC);
