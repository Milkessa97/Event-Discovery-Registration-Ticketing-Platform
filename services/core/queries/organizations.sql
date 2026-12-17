-- name: InsertOrganization :one
INSERT INTO organizations (id, slug, name, description, logo_url, verified, created_by, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING id, slug, name, description, logo_url, verified, created_by, created_at, updated_at;

-- name: GetOrganizationByID :one
SELECT id, slug, name, description, logo_url, verified, created_by, created_at, updated_at
FROM organizations
WHERE id = $1;

-- name: GetOrganizationByIDForUpdate :one
SELECT id, slug, name, description, logo_url, verified, created_by, created_at, updated_at
FROM organizations
WHERE id = $1
FOR UPDATE;

-- name: GetOrganizationBySlug :one
SELECT id, slug, name, description, logo_url, verified, created_by, created_at, updated_at
FROM organizations
WHERE slug = $1;

-- name: UpdateOrganization :one
UPDATE organizations
SET slug = $2,
    name = $3,
    description = $4,
    logo_url = $5,
    updated_at = $6
WHERE id = $1
RETURNING id, slug, name, description, logo_url, verified, created_by, created_at, updated_at;

-- name: CountOrganizationFollowers :one
SELECT count(*)::bigint AS follower_count
FROM organization_follows
WHERE organization_id = $1;

-- name: IsUserFollowingOrganization :one
SELECT EXISTS (
    SELECT 1
    FROM organization_follows
    WHERE user_id = $1 AND organization_id = $2
) AS is_following;

-- name: InsertOrganizationMember :exec
INSERT INTO organization_members (organization_id, user_id, role, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5);

-- name: GetOrganizationMember :one
SELECT organization_id, user_id, role, created_at, updated_at
FROM organization_members
WHERE organization_id = $1 AND user_id = $2;

-- name: ListMyOrganizations :many
SELECT o.id, o.slug, o.name, o.description, o.logo_url, o.verified, o.created_at, o.updated_at, om.role
FROM organization_members om
JOIN organizations o ON o.id = om.organization_id
WHERE om.user_id = $1
  AND (sqlc.narg('after_id')::uuid IS NULL OR o.id > sqlc.narg('after_id')::uuid)
ORDER BY o.id ASC
LIMIT $2;

-- name: ListOrganizationMembers :many
SELECT om.organization_id, om.user_id, om.role, om.created_at, om.updated_at, u.email, u.name
FROM organization_members om
JOIN users u ON u.id = om.user_id
WHERE om.organization_id = $1
ORDER BY CASE om.role WHEN 'owner' THEN 0 WHEN 'staff' THEN 1 ELSE 2 END, om.created_at ASC, om.user_id ASC;

-- name: CountOrganizationOwners :one
SELECT count(*)::bigint AS owner_count
FROM organization_members
WHERE organization_id = $1 AND role = 'owner';

-- name: DeleteOrganizationMember :execrows
DELETE FROM organization_members
WHERE organization_id = $1 AND user_id = $2;

-- name: InsertOrganizationInvitation :one
INSERT INTO organization_invitations (
    id, organization_id, email, role, token_hash, invited_by, expires_at, created_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING id, organization_id, email, role, token_hash, invited_by, expires_at, accepted_at, revoked_at, created_at;

-- name: ListPendingOrganizationInvitations :many
SELECT id, organization_id, email, role, token_hash, invited_by, expires_at, accepted_at, revoked_at, created_at
FROM organization_invitations
WHERE organization_id = $1
  AND accepted_at IS NULL
  AND revoked_at IS NULL
  AND expires_at > $2
ORDER BY created_at DESC, id DESC;

-- name: RevokeOrganizationInvitation :execrows
UPDATE organization_invitations
SET revoked_at = $3
WHERE id = $1
  AND organization_id = $2
  AND accepted_at IS NULL
  AND revoked_at IS NULL;

-- name: RevokeExpiredOrganizationInvitationsForEmail :exec
UPDATE organization_invitations
SET revoked_at = $3
WHERE organization_id = $1
  AND email = $2
  AND accepted_at IS NULL
  AND revoked_at IS NULL
  AND expires_at <= $3;

-- name: GetInvitationPreviewByTokenHash :one
SELECT i.id,
       i.organization_id,
       i.role,
       i.expires_at,
       i.accepted_at,
       i.revoked_at,
       o.slug AS org_slug,
       o.name AS org_name,
       o.logo_url AS org_logo_url,
       o.verified AS org_verified
FROM organization_invitations i
JOIN organizations o ON o.id = i.organization_id
WHERE i.token_hash = $1;

-- name: LockInvitationByTokenHashForUpdate :one
SELECT id, organization_id, email, role, token_hash, invited_by, expires_at, accepted_at, revoked_at, created_at
FROM organization_invitations
WHERE token_hash = $1
FOR UPDATE;

-- name: MarkInvitationAccepted :execrows
UPDATE organization_invitations
SET accepted_at = $2
WHERE id = $1
  AND accepted_at IS NULL
  AND revoked_at IS NULL;

-- name: InsertOrganizationFollow :execrows
INSERT INTO organization_follows (user_id, organization_id, created_at)
VALUES ($1, $2, $3)
ON CONFLICT (user_id, organization_id) DO NOTHING;

-- name: DeleteOrganizationFollow :execrows
DELETE FROM organization_follows
WHERE user_id = $1 AND organization_id = $2;

-- name: ListMyFollowingOrganizations :many
SELECT o.id,
       o.slug,
       o.name,
       o.description,
       o.logo_url,
       o.verified,
       of.created_at AS followed_at,
       (SELECT count(*)::bigint FROM organization_follows f2 WHERE f2.organization_id = o.id) AS follower_count
FROM organization_follows of
JOIN organizations o ON o.id = of.organization_id
WHERE of.user_id = $1
  AND (sqlc.narg('after_id')::uuid IS NULL OR o.id > sqlc.narg('after_id')::uuid)
ORDER BY o.id ASC
LIMIT $2;

-- name: CountOrganizationUpcomingPublishedEvents :one
SELECT count(*)::bigint AS upcoming_count
FROM events
WHERE organization_id = $1
  AND status = 'published'
  AND ends_at >= $2;

-- name: GetOrganizationFeaturedEvent :one
SELECT e.id, e.organization_id, e.slug, e.title, e.status, e.starts_at, e.ends_at,
       e.timezone, e.city, e.format, e.cover_image,
       o.slug AS org_slug, o.name AS org_name, o.logo_url AS org_logo_url, o.verified AS org_verified
FROM events e
JOIN organizations o ON o.id = e.organization_id
WHERE e.organization_id = $1
  AND e.status = 'published'
ORDER BY
    CASE WHEN e.ends_at >= $2 THEN 0 ELSE 1 END ASC,
    CASE WHEN e.ends_at >= $2 THEN e.starts_at END ASC,
    CASE WHEN e.ends_at < $2 THEN e.starts_at END DESC,
    e.id ASC
LIMIT 1;
