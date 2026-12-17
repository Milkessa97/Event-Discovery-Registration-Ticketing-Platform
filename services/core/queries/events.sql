-- name: ListCategories :many
SELECT id, slug, name, created_at
FROM categories
ORDER BY name ASC, id ASC;

-- name: GetCategoryByID :one
SELECT id, slug, name, created_at
FROM categories
WHERE id = $1;

-- name: GetCategoryBySlug :one
SELECT id, slug, name, created_at
FROM categories
WHERE slug = $1;

-- name: ListPopularTags :many
SELECT id, slug, name, created_at
FROM tags
ORDER BY slug ASC, id ASC
LIMIT $1;

-- name: UpsertTag :one
INSERT INTO tags (id, slug, name, created_at)
VALUES ($1, $2, $3, $4)
ON CONFLICT (slug) DO UPDATE SET name = tags.name
RETURNING id, slug, name, created_at;

-- name: DeleteEventTags :exec
DELETE FROM event_tags
WHERE event_id = $1;

-- name: InsertEventTag :exec
INSERT INTO event_tags (event_id, tag_id)
VALUES ($1, $2)
ON CONFLICT (event_id, tag_id) DO NOTHING;

-- name: ListEventTags :many
SELECT t.id, t.slug, t.name
FROM event_tags et
JOIN tags t ON t.id = et.tag_id
WHERE et.event_id = $1
ORDER BY t.slug ASC;

-- name: ListUserWritableOrganizations :many
SELECT om.organization_id
FROM organization_members om
WHERE om.user_id = $1
  AND om.role IN ('owner', 'staff')
ORDER BY om.created_at ASC, om.organization_id ASC;

-- name: InsertEvent :one
INSERT INTO events (
    id, organization_id, slug, title, description, category_id, status, ever_published,
    published_at, unpublished_by_admin_at, starts_at, ends_at, timezone, city, format,
    venue_name, venue_address, online_url, cover_image, created_by, created_at, updated_at
)
VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8,
    $9, $10, $11, $12, $13, $14, $15,
    $16, $17, $18, $19, $20, $21, $22
)
RETURNING id, organization_id, slug, title, description, category_id, status, ever_published,
          published_at, unpublished_by_admin_at, starts_at, ends_at, timezone, city, format,
          venue_name, venue_address, online_url, cover_image, created_by, created_at, updated_at;

-- name: GetEventByID :one
SELECT e.id, e.organization_id, e.slug, e.title, e.description, e.category_id, e.status,
       e.ever_published, e.published_at, e.unpublished_by_admin_at, e.starts_at, e.ends_at,
       e.timezone, e.city, e.format, e.venue_name, e.venue_address, e.online_url,
       e.cover_image, e.created_by, e.created_at, e.updated_at,
       o.slug AS org_slug, o.name AS org_name, o.logo_url AS org_logo_url, o.verified AS org_verified,
       c.slug AS category_slug, c.name AS category_name
FROM events e
JOIN organizations o ON o.id = e.organization_id
LEFT JOIN categories c ON c.id = e.category_id
WHERE e.id = $1;

-- name: GetEventBySlug :one
SELECT e.id, e.organization_id, e.slug, e.title, e.description, e.category_id, e.status,
       e.ever_published, e.published_at, e.unpublished_by_admin_at, e.starts_at, e.ends_at,
       e.timezone, e.city, e.format, e.venue_name, e.venue_address, e.online_url,
       e.cover_image, e.created_by, e.created_at, e.updated_at,
       o.slug AS org_slug, o.name AS org_name, o.logo_url AS org_logo_url, o.verified AS org_verified,
       c.slug AS category_slug, c.name AS category_name
FROM events e
JOIN organizations o ON o.id = e.organization_id
LEFT JOIN categories c ON c.id = e.category_id
WHERE e.slug = $1;

-- name: GetEventByIDForUpdate :one
SELECT id, organization_id, slug, title, description, category_id, status, ever_published,
       published_at, unpublished_by_admin_at, starts_at, ends_at, timezone, city, format,
       venue_name, venue_address, online_url, cover_image, created_by, created_at, updated_at
FROM events
WHERE id = $1
FOR UPDATE;

-- name: UpdateEvent :one
UPDATE events
SET slug = $2,
    title = $3,
    description = $4,
    category_id = $5,
    starts_at = $6,
    ends_at = $7,
    timezone = $8,
    city = $9,
    format = $10,
    venue_name = $11,
    venue_address = $12,
    online_url = $13,
    cover_image = $14,
    updated_at = $15
WHERE id = $1
RETURNING id, organization_id, slug, title, description, category_id, status, ever_published,
          published_at, unpublished_by_admin_at, starts_at, ends_at, timezone, city, format,
          venue_name, venue_address, online_url, cover_image, created_by, created_at, updated_at;

-- name: UpdateEventStatus :one
UPDATE events
SET status = $2,
    ever_published = $3,
    published_at = $4,
    unpublished_by_admin_at = $5,
    updated_at = $6
WHERE id = $1
RETURNING id, organization_id, slug, title, description, category_id, status, ever_published,
          published_at, unpublished_by_admin_at, starts_at, ends_at, timezone, city, format,
          venue_name, venue_address, online_url, cover_image, created_by, created_at, updated_at;

-- name: DeleteDraftEvent :execrows
DELETE FROM events
WHERE id = $1
  AND status = 'draft'
  AND ever_published = FALSE;

-- name: ListOrganizationUpcomingEvents :many
SELECT e.id, e.organization_id, e.slug, e.title, e.status, e.starts_at, e.ends_at,
       e.timezone, e.city, e.format, e.cover_image,
       o.slug AS org_slug, o.name AS org_name, o.logo_url AS org_logo_url, o.verified AS org_verified
FROM events e
JOIN organizations o ON o.id = e.organization_id
WHERE e.organization_id = $1
  AND e.ends_at >= $2
  AND e.status = ANY(sqlc.arg('statuses')::text[])
  AND (
      sqlc.narg('after_time')::timestamptz IS NULL
      OR (e.starts_at, e.id) > (sqlc.narg('after_time')::timestamptz, sqlc.narg('after_id')::uuid)
  )
ORDER BY e.starts_at ASC, e.id ASC
LIMIT $3;

-- name: ListOrganizationPastEvents :many
SELECT e.id, e.organization_id, e.slug, e.title, e.status, e.starts_at, e.ends_at,
       e.timezone, e.city, e.format, e.cover_image,
       o.slug AS org_slug, o.name AS org_name, o.logo_url AS org_logo_url, o.verified AS org_verified
FROM events e
JOIN organizations o ON o.id = e.organization_id
WHERE e.organization_id = $1
  AND e.ends_at < $2
  AND e.status = ANY(sqlc.arg('statuses')::text[])
  AND (
      sqlc.narg('after_time')::timestamptz IS NULL
      OR (e.starts_at, e.id) < (sqlc.narg('after_time')::timestamptz, sqlc.narg('after_id')::uuid)
  )
ORDER BY e.starts_at DESC, e.id DESC
LIMIT $3;

-- name: ListAdminEvents :many
SELECT e.id, e.organization_id, e.slug, e.title, e.status, e.ever_published,
       e.published_at, e.unpublished_by_admin_at, e.starts_at, e.ends_at,
       e.timezone, e.city, e.format, e.cover_image, e.created_at,
       o.slug AS org_slug, o.name AS org_name, o.logo_url AS org_logo_url, o.verified AS org_verified
FROM events e
JOIN organizations o ON o.id = e.organization_id
WHERE (sqlc.narg('status_filter')::text IS NULL OR e.status = sqlc.narg('status_filter')::text)
  AND (
      sqlc.narg('after_time')::timestamptz IS NULL
      OR (COALESCE(e.published_at, e.created_at), e.id) < (sqlc.narg('after_time')::timestamptz, sqlc.narg('after_id')::uuid)
  )
ORDER BY COALESCE(e.published_at, e.created_at) DESC, e.id DESC
LIMIT $1;

-- name: ListAdminUsers :many
SELECT id, email, name, city, language, is_admin, created_at, updated_at
FROM users
WHERE (
    sqlc.narg('query')::text IS NULL
    OR email ILIKE '%' || sqlc.narg('query')::text || '%' ESCAPE '\'
    OR name ILIKE '%' || sqlc.narg('query')::text || '%' ESCAPE '\'
)
  AND (sqlc.narg('after_id')::uuid IS NULL OR id < sqlc.narg('after_id')::uuid)
ORDER BY id DESC
LIMIT $1;
