-- Phase P1.2: Organizations, role-scoped memberships, email invitations, and follows (docs/schema-p1.md §2.2).

CREATE TABLE organizations (
    id          UUID        NOT NULL,
    slug        TEXT        NOT NULL,
    name        TEXT        NOT NULL,
    description TEXT        NOT NULL DEFAULT '',
    logo_url    TEXT,
    verified    BOOLEAN     NOT NULL DEFAULT FALSE, -- required for paid tickets in P2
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
