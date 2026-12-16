-- Phase P1.1: Authentication and user identity tables for core (docs/schema-p1.md §2.1).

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
