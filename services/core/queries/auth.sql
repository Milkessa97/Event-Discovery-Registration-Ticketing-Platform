-- name: GetUserByID :one
SELECT id, email, name, city, language, phone, is_admin, created_at, updated_at
FROM users
WHERE id = $1;

-- name: GetUserByEmail :one
SELECT id, email, name, city, language, phone, is_admin, created_at, updated_at
FROM users
WHERE email = $1;

-- name: GetUserByIdentity :one
SELECT u.id, u.email, u.name, u.city, u.language, u.phone, u.is_admin, u.created_at, u.updated_at
FROM users u
JOIN auth_identities ai ON ai.user_id = u.id
WHERE ai.provider = $1 AND ai.provider_subject = $2;

-- name: InsertUser :one
INSERT INTO users (id, email, name, city, language, phone, is_admin, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING id, email, name, city, language, phone, is_admin, created_at, updated_at;

-- name: UpdateUserProfile :one
UPDATE users
SET name = $2,
    city = $3,
    language = $4,
    phone = $5,
    updated_at = $6
WHERE id = $1
RETURNING id, email, name, city, language, phone, is_admin, created_at, updated_at;

-- name: InsertAuthIdentity :exec
INSERT INTO auth_identities (id, user_id, provider, provider_subject, created_at)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (provider, provider_subject) DO NOTHING;

-- name: InvalidateActiveLoginCodesForEmail :exec
UPDATE email_login_codes
SET consumed_at = $2
WHERE email = $1 AND consumed_at IS NULL;

-- name: InsertEmailLoginCode :exec
INSERT INTO email_login_codes (id, email, code_hash, attempts, max_attempts, expires_at, created_at)
VALUES ($1, $2, $3, 0, $4, $5, $6);

-- name: LockLatestActiveLoginCodeForUpdate :one
SELECT id, email, code_hash, attempts, max_attempts, expires_at, consumed_at, created_at
FROM email_login_codes
WHERE email = $1 AND consumed_at IS NULL
ORDER BY created_at DESC
LIMIT 1
FOR UPDATE;

-- name: IncrementLoginCodeAttempts :exec
UPDATE email_login_codes
SET attempts = attempts + 1,
    consumed_at = COALESCE(consumed_at, sqlc.narg('consumed_at')::timestamptz)
WHERE id = $1;

-- name: ConsumeLoginCode :execrows
UPDATE email_login_codes
SET consumed_at = $2
WHERE id = $1 AND consumed_at IS NULL;

-- name: InsertRefreshToken :exec
INSERT INTO refresh_tokens (id, user_id, family_id, token_hash, expires_at, created_at)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: LockRefreshTokenByHashForUpdate :one
SELECT id, user_id, family_id, token_hash, expires_at, rotated_at, revoked_at, created_at
FROM refresh_tokens
WHERE token_hash = $1
FOR UPDATE;

-- name: MarkRefreshTokenRotated :execrows
UPDATE refresh_tokens
SET rotated_at = $2
WHERE id = $1 AND rotated_at IS NULL AND revoked_at IS NULL;

-- name: RevokeRefreshTokenFamily :exec
UPDATE refresh_tokens
SET revoked_at = COALESCE(revoked_at, $2)
WHERE family_id = $1;

-- name: RevokeRefreshTokenByHash :exec
UPDATE refresh_tokens
SET revoked_at = COALESCE(revoked_at, $3)
WHERE token_hash = $1 AND user_id = $2;
