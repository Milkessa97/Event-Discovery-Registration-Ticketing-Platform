-- Phase P1.3: Events, categories, tags, and event lifecycle state constraints (docs/schema-p1.md §2.3).

CREATE TABLE categories (
    id         UUID        NOT NULL,
    slug       TEXT        NOT NULL,
    name       TEXT        NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    CONSTRAINT pk_categories PRIMARY KEY (id),
    CONSTRAINT uq_categories_slug UNIQUE (slug),
    CONSTRAINT ck_categories_slug CHECK (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$'),
    CONSTRAINT ck_categories_name CHECK (length(trim(name)) > 0)
);

CREATE TABLE tags (
    id         UUID        NOT NULL,
    slug       TEXT        NOT NULL,
    name       TEXT        NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    CONSTRAINT pk_tags PRIMARY KEY (id),
    CONSTRAINT uq_tags_slug UNIQUE (slug),
    CONSTRAINT ck_tags_slug CHECK (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$'),
    CONSTRAINT ck_tags_name CHECK (length(trim(name)) > 0)
);

CREATE TABLE events (
    id                      UUID        NOT NULL,
    organization_id         UUID        NOT NULL,
    slug                    TEXT        NOT NULL,
    title                   TEXT        NOT NULL,
    description             TEXT        NOT NULL DEFAULT '',
    category_id             UUID,
    status                  TEXT        NOT NULL DEFAULT 'draft',
    ever_published          BOOLEAN     NOT NULL DEFAULT FALSE,
    published_at            TIMESTAMPTZ,
    unpublished_by_admin_at TIMESTAMPTZ,
    starts_at               TIMESTAMPTZ NOT NULL,
    ends_at                 TIMESTAMPTZ NOT NULL,
    timezone                TEXT        NOT NULL DEFAULT 'Africa/Addis_Ababa',
    city                    TEXT        NOT NULL DEFAULT '',
    format                  TEXT        NOT NULL,
    venue_name              TEXT,
    venue_address           TEXT,
    online_url              TEXT,
    cover_image             JSONB,
    created_by              UUID        NOT NULL,
    created_at              TIMESTAMPTZ NOT NULL,
    updated_at              TIMESTAMPTZ NOT NULL,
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
CREATE INDEX ix_events_org_starts_desc ON events (organization_id, starts_at DESC, id DESC);
CREATE INDEX ix_events_public_city_starts ON events (city, starts_at, id) WHERE status = 'published';
CREATE INDEX ix_events_admin_review ON events (COALESCE(published_at, created_at) DESC, id DESC);

CREATE TABLE event_tags (
    event_id UUID NOT NULL,
    tag_id   UUID NOT NULL,
    CONSTRAINT pk_event_tags PRIMARY KEY (event_id, tag_id),
    CONSTRAINT fk_event_tags_event FOREIGN KEY (event_id) REFERENCES events (id) ON DELETE CASCADE,
    CONSTRAINT fk_event_tags_tag FOREIGN KEY (tag_id) REFERENCES tags (id)
);
