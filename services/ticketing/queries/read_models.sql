-- name: UpsertOrganizationRM :exec
INSERT INTO organizations_rm (organization_id, slug, name, verified, updated_at)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (organization_id) DO UPDATE
SET slug = EXCLUDED.slug,
    name = EXCLUDED.name,
    verified = EXCLUDED.verified,
    updated_at = EXCLUDED.updated_at
WHERE EXCLUDED.updated_at >= organizations_rm.updated_at;

-- name: GetOrganizationRMByID :one
SELECT organization_id, slug, name, verified, updated_at
FROM organizations_rm
WHERE organization_id = $1;

-- name: UpsertOrganizationMemberRM :exec
INSERT INTO organization_members_rm (organization_id, user_id, role, updated_at)
VALUES ($1, $2, $3, $4)
ON CONFLICT (organization_id, user_id) DO UPDATE
SET role = EXCLUDED.role,
    updated_at = EXCLUDED.updated_at
WHERE EXCLUDED.updated_at >= organization_members_rm.updated_at;

-- name: DeleteOrganizationMemberRM :exec
DELETE FROM organization_members_rm
WHERE organization_id = $1
  AND user_id = $2
  AND updated_at <= $3;

-- name: GetOrganizationMemberRM :one
SELECT organization_id, user_id, role, updated_at
FROM organization_members_rm
WHERE organization_id = $1 AND user_id = $2;

-- name: HasAnyCheckInRole :one
SELECT EXISTS (
    SELECT 1
    FROM organization_members_rm
    WHERE user_id = $1
      AND role IN ('owner', 'staff', 'checkin')
) AS has_role;

-- name: UpsertEventRM :exec
INSERT INTO events_rm (event_id, organization_id, slug, title, status, starts_at, ends_at, timezone, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (event_id) DO UPDATE
SET organization_id = EXCLUDED.organization_id,
    slug = EXCLUDED.slug,
    title = EXCLUDED.title,
    status = EXCLUDED.status,
    starts_at = EXCLUDED.starts_at,
    ends_at = EXCLUDED.ends_at,
    timezone = EXCLUDED.timezone,
    updated_at = EXCLUDED.updated_at
WHERE EXCLUDED.updated_at >= events_rm.updated_at;

-- name: UpsertEventRMStatus :exec
INSERT INTO events_rm (event_id, organization_id, slug, title, status, starts_at, ends_at, timezone, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $6, 'Africa/Addis_Ababa', $7)
ON CONFLICT (event_id) DO UPDATE
SET status = EXCLUDED.status,
    updated_at = EXCLUDED.updated_at
WHERE EXCLUDED.updated_at >= events_rm.updated_at;

-- name: GetEventRMByID :one
SELECT event_id, organization_id, slug, title, status, starts_at, ends_at, timezone, updated_at
FROM events_rm
WHERE event_id = $1;

-- name: UpsertUserRM :exec
INSERT INTO users_rm (user_id, display_name, updated_at)
VALUES ($1, $2, $3)
ON CONFLICT (user_id) DO UPDATE
SET display_name = EXCLUDED.display_name,
    updated_at = EXCLUDED.updated_at
WHERE EXCLUDED.updated_at >= users_rm.updated_at;
