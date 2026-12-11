CREATE TABLE inbox_messages (
    consumer    TEXT        NOT NULL,
    message_id  UUID        NOT NULL,
    event_type  TEXT        NOT NULL,
    received_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT pk_inbox_messages PRIMARY KEY (consumer, message_id),
    CONSTRAINT ck_inbox_messages_consumer CHECK (length(consumer) > 0)
);

CREATE INDEX ix_inbox_messages_received_at
    ON inbox_messages (received_at);
