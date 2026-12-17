-- Phase P1.4: Local read models populated asynchronously from core RabbitMQ outbox events (docs/schema-p1.md §3.1).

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
