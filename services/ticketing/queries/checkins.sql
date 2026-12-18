-- name: UpsertQRSigningKey :one
INSERT INTO qr_signing_keys (key_id, public_key_b64, algorithm, active, created_at, retired_at)
VALUES ($1, $2, 'Ed25519', $3, $4, NULL)
ON CONFLICT (key_id) DO UPDATE
SET public_key_b64 = EXCLUDED.public_key_b64,
    active = EXCLUDED.active,
    retired_at = CASE WHEN EXCLUDED.active THEN NULL ELSE qr_signing_keys.retired_at END
RETURNING key_id, public_key_b64, algorithm, active, created_at, retired_at;

-- name: ListQRSigningKeys :many
SELECT key_id, public_key_b64, algorithm, active, created_at, retired_at
FROM qr_signing_keys
ORDER BY active DESC, created_at DESC, key_id ASC;

-- name: CheckInTicketOnline :one
UPDATE tickets
SET status = 'used',
    checked_in_at = $3,
    checked_in_by = $4,
    checkin_device_id = $5,
    updated_at = $3
WHERE id = $1
  AND event_id = $2
  AND status = 'valid'
  AND checked_in_at IS NULL
RETURNING id, registration_id, event_id, ticket_type_id, user_id, holder_name,
          status, qr_key_id, qr_token, checked_in_at, checked_in_by, checkin_device_id,
          issued_at, cancelled_at, created_at, updated_at;

-- name: GetTicketByIDForUpdate :one
SELECT id, registration_id, event_id, ticket_type_id, user_id, holder_name,
       status, qr_key_id, qr_token, checked_in_at, checked_in_by, checkin_device_id,
       issued_at, cancelled_at, created_at, updated_at
FROM tickets
WHERE id = $1
FOR UPDATE;

-- name: ReplaceEarlierCheckIn :one
UPDATE tickets
SET checked_in_at = $3,
    checked_in_by = $4,
    checkin_device_id = $5,
    updated_at = $6
WHERE id = $1
  AND event_id = $2
  AND status = 'used'
  AND checked_in_at IS NOT NULL
  AND checked_in_at > $3
RETURNING id, registration_id, event_id, ticket_type_id, user_id, holder_name,
          status, qr_key_id, qr_token, checked_in_at, checked_in_by, checkin_device_id,
          issued_at, cancelled_at, created_at, updated_at;

-- name: InsertCheckInConflict :one
INSERT INTO checkin_conflicts (
    id, event_id, ticket_id, device_id, scanned_at,
    winner_scanned_at, winner_device_id, resolution, recorded_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING id, event_id, ticket_id, device_id, scanned_at,
          winner_scanned_at, winner_device_id, resolution, recorded_at;

-- name: ListOfflineManifestTickets :many
SELECT t.id, t.registration_id, t.ticket_type_id, t.user_id, t.holder_name, t.status,
       t.checked_in_at, t.updated_at, tt.name AS ticket_type_name
FROM tickets t
JOIN ticket_types tt ON tt.id = t.ticket_type_id
WHERE t.event_id = $1
ORDER BY t.issued_at ASC, t.id ASC;
