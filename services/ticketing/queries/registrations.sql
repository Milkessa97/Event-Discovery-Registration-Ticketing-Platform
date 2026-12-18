-- name: LockEventRMForUpdate :one
SELECT event_id, organization_id, slug, title, status, starts_at, ends_at, timezone, updated_at
FROM events_rm
WHERE event_id = $1
FOR UPDATE;

-- name: GetUserDisplayNameRM :one
SELECT user_id, display_name, updated_at
FROM users_rm
WHERE user_id = $1;

-- name: SumEventCommittedSeats :one
SELECT COALESCE(SUM(sold_count + held_count), 0)::bigint AS committed_seats
FROM ticket_types
WHERE event_id = $1;

-- name: ReserveTicketTypeSeat :one
UPDATE ticket_types
SET sold_count = sold_count + 1,
    updated_at = $2
WHERE id = $1
  AND event_id = $3
  AND (capacity IS NULL OR sold_count + held_count + 1 <= capacity)
RETURNING id, event_id, name, description, price_amount_minor, currency, capacity,
          sold_count, held_count, sales_start_at, sales_end_at, position, created_at, updated_at;

-- name: ReleaseTicketTypeSeat :execrows
UPDATE ticket_types
SET sold_count = sold_count - 1,
    updated_at = $2
WHERE id = $1
  AND sold_count > 0;

-- name: InsertRegistration :one
INSERT INTO registrations (
    id, event_id, ticket_type_id, user_id, holder_name, status,
    decided_by, decided_at, cancelled_at, created_at, updated_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING id, event_id, ticket_type_id, user_id, holder_name, status,
          decided_by, decided_at, cancelled_at, created_at, updated_at;

-- name: GetRegistrationByID :one
SELECT r.id, r.event_id, r.ticket_type_id, r.user_id, r.holder_name, r.status,
       r.decided_by, r.decided_at, r.cancelled_at, r.created_at, r.updated_at,
       tt.name AS ticket_type_name,
       e.title AS event_title,
       e.slug AS event_slug,
       e.starts_at AS event_starts_at,
       t.id AS ticket_id
FROM registrations r
JOIN ticket_types tt ON tt.id = r.ticket_type_id
JOIN events_rm e ON e.event_id = r.event_id
LEFT JOIN tickets t ON t.registration_id = r.id
WHERE r.id = $1;

-- name: GetRegistrationByIDForUpdate :one
SELECT id, event_id, ticket_type_id, user_id, holder_name, status,
       decided_by, decided_at, cancelled_at, created_at, updated_at
FROM registrations
WHERE id = $1
FOR UPDATE;

-- name: InsertRegistrationAnswer :one
INSERT INTO registration_answers (registration_id, question_id, answer_value, created_at)
VALUES ($1, $2, $3, $4)
RETURNING registration_id, question_id, answer_value, created_at;

-- name: ListRegistrationAnswersByRegistrationID :many
SELECT registration_id, question_id, answer_value, created_at
FROM registration_answers
WHERE registration_id = $1
ORDER BY question_id ASC;

-- name: ListRegistrationAnswersByRegistrationIDs :many
SELECT registration_id, question_id, answer_value, created_at
FROM registration_answers
WHERE registration_id = ANY($1::uuid[])
ORDER BY registration_id ASC, question_id ASC;

-- name: ListMyRegistrations :many
SELECT r.id, r.event_id, r.ticket_type_id, r.user_id, r.holder_name, r.status,
       r.decided_by, r.decided_at, r.cancelled_at, r.created_at, r.updated_at,
       tt.name AS ticket_type_name,
       e.title AS event_title,
       e.slug AS event_slug,
       e.starts_at AS event_starts_at,
       t.id AS ticket_id
FROM registrations r
JOIN ticket_types tt ON tt.id = r.ticket_type_id
JOIN events_rm e ON e.event_id = r.event_id
LEFT JOIN tickets t ON t.registration_id = r.id
WHERE r.user_id = $1
  AND (sqlc.narg(event_id)::uuid IS NULL OR r.event_id = sqlc.narg(event_id)::uuid)
  AND (
    sqlc.narg(after_created_at)::timestamptz IS NULL
    OR (r.created_at, r.id) < (sqlc.narg(after_created_at)::timestamptz, sqlc.narg(after_id)::uuid)
  )
ORDER BY r.created_at DESC, r.id DESC
LIMIT $2;

-- name: ListEventRegistrations :many
SELECT r.id, r.event_id, r.ticket_type_id, r.user_id, r.holder_name, r.status,
       r.decided_by, r.decided_at, r.cancelled_at, r.created_at, r.updated_at,
       tt.name AS ticket_type_name,
       e.title AS event_title,
       e.slug AS event_slug,
       e.starts_at AS event_starts_at,
       t.id AS ticket_id
FROM registrations r
JOIN ticket_types tt ON tt.id = r.ticket_type_id
JOIN events_rm e ON e.event_id = r.event_id
LEFT JOIN tickets t ON t.registration_id = r.id
WHERE r.event_id = $1
  AND (sqlc.narg(status)::text IS NULL OR r.status = sqlc.narg(status)::text)
  AND (sqlc.narg(ticket_type_id)::uuid IS NULL OR r.ticket_type_id = sqlc.narg(ticket_type_id)::uuid)
  AND (
    sqlc.narg(after_created_at)::timestamptz IS NULL
    OR (r.created_at, r.id) > (sqlc.narg(after_created_at)::timestamptz, sqlc.narg(after_id)::uuid)
  )
ORDER BY r.created_at ASC, r.id ASC
LIMIT $2;

-- name: ListEventRegistrationsForExport :many
SELECT r.id, r.event_id, r.ticket_type_id, r.user_id, r.holder_name, r.status,
       r.created_at, r.decided_at, r.cancelled_at,
       tt.name AS ticket_type_name,
       t.id AS ticket_id,
       t.status AS ticket_status,
       t.checked_in_at
FROM registrations r
JOIN ticket_types tt ON tt.id = r.ticket_type_id
LEFT JOIN tickets t ON t.registration_id = r.id
WHERE r.event_id = $1
  AND (sqlc.narg(status)::text IS NULL OR r.status = sqlc.narg(status)::text)
  AND (sqlc.narg(ticket_type_id)::uuid IS NULL OR r.ticket_type_id = sqlc.narg(ticket_type_id)::uuid)
ORDER BY r.created_at ASC, r.id ASC;

-- name: UpdateRegistrationDecision :one
UPDATE registrations
SET status = $2,
    decided_by = $3,
    decided_at = $4,
    updated_at = $4
WHERE id = $1
  AND status IN ('submitted', 'waitlisted')
RETURNING id, event_id, ticket_type_id, user_id, holder_name, status,
          decided_by, decided_at, cancelled_at, created_at, updated_at;

-- name: CancelRegistration :one
UPDATE registrations
SET status = 'cancelled',
    cancelled_at = $2,
    updated_at = $2
WHERE id = $1
  AND status IN ('submitted', 'confirmed', 'waitlisted', 'pending_payment')
RETURNING id, event_id, ticket_type_id, user_id, holder_name, status,
          decided_by, decided_at, cancelled_at, created_at, updated_at;

-- name: InsertTicket :one
INSERT INTO tickets (
    id, registration_id, event_id, ticket_type_id, user_id, holder_name,
    status, qr_key_id, qr_token, checked_in_at, checked_in_by, checkin_device_id,
    issued_at, cancelled_at, created_at, updated_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NULL, NULL, NULL, $10, NULL, $10, $10)
RETURNING id, registration_id, event_id, ticket_type_id, user_id, holder_name,
          status, qr_key_id, qr_token, checked_in_at, checked_in_by, checkin_device_id,
          issued_at, cancelled_at, created_at, updated_at;

-- name: GetTicketByID :one
SELECT t.id, t.registration_id, t.event_id, t.ticket_type_id, t.user_id, t.holder_name,
       t.status, t.qr_key_id, t.qr_token, t.checked_in_at, t.checked_in_by, t.checkin_device_id,
       t.issued_at, t.cancelled_at, t.created_at, t.updated_at,
       tt.name AS ticket_type_name,
       e.title AS event_title,
       e.slug AS event_slug,
       e.starts_at AS event_starts_at,
       e.ends_at AS event_ends_at,
       e.timezone AS event_timezone
FROM tickets t
JOIN ticket_types tt ON tt.id = t.ticket_type_id
JOIN events_rm e ON e.event_id = t.event_id
WHERE t.id = $1;

-- name: GetTicketByRegistrationIDForUpdate :one
SELECT id, registration_id, event_id, ticket_type_id, user_id, holder_name,
       status, qr_key_id, qr_token, checked_in_at, checked_in_by, checkin_device_id,
       issued_at, cancelled_at, created_at, updated_at
FROM tickets
WHERE registration_id = $1
FOR UPDATE;

-- name: CancelTicketByRegistrationID :execrows
UPDATE tickets
SET status = 'cancelled',
    cancelled_at = $2,
    updated_at = $2
WHERE registration_id = $1
  AND status = 'valid';

-- name: ListMyTickets :many
SELECT t.id, t.registration_id, t.event_id, t.ticket_type_id, t.user_id, t.holder_name,
       t.status, t.qr_key_id, t.qr_token, t.checked_in_at, t.checked_in_by, t.checkin_device_id,
       t.issued_at, t.cancelled_at, t.created_at, t.updated_at,
       tt.name AS ticket_type_name,
       e.title AS event_title,
       e.slug AS event_slug,
       e.starts_at AS event_starts_at,
       e.ends_at AS event_ends_at,
       e.timezone AS event_timezone
FROM tickets t
JOIN ticket_types tt ON tt.id = t.ticket_type_id
JOIN events_rm e ON e.event_id = t.event_id
WHERE t.user_id = $1
  AND (
    sqlc.narg(after_issued_at)::timestamptz IS NULL
    OR (t.issued_at, t.id) < (sqlc.narg(after_issued_at)::timestamptz, sqlc.narg(after_id)::uuid)
  )
ORDER BY t.issued_at DESC, t.id DESC
LIMIT $2;

-- name: ListTicketsByRegistrationIDs :many
SELECT t.id, t.registration_id, t.event_id, t.ticket_type_id, t.user_id, t.holder_name,
       t.status, t.qr_key_id, t.qr_token, t.checked_in_at, t.checked_in_by, t.checkin_device_id,
       t.issued_at, t.cancelled_at, t.created_at, t.updated_at,
       tt.name AS ticket_type_name,
       e.title AS event_title,
       e.slug AS event_slug,
       e.starts_at AS event_starts_at,
       e.ends_at AS event_ends_at,
       e.timezone AS event_timezone
FROM tickets t
JOIN ticket_types tt ON tt.id = t.ticket_type_id
JOIN events_rm e ON e.event_id = t.event_id
WHERE t.registration_id = ANY($1::uuid[]);
