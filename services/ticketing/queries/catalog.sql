-- name: ListTicketTypesByEvent :many
SELECT id, event_id, name, description, price_amount_minor, currency, capacity,
       sold_count, held_count, sales_start_at, sales_end_at, position, created_at, updated_at
FROM ticket_types
WHERE event_id = $1
ORDER BY position ASC, created_at ASC, id ASC;

-- name: GetTicketTypeByID :one
SELECT id, event_id, name, description, price_amount_minor, currency, capacity,
       sold_count, held_count, sales_start_at, sales_end_at, position, created_at, updated_at
FROM ticket_types
WHERE id = $1;

-- name: GetTicketTypeByIDForUpdate :one
SELECT id, event_id, name, description, price_amount_minor, currency, capacity,
       sold_count, held_count, sales_start_at, sales_end_at, position, created_at, updated_at
FROM ticket_types
WHERE id = $1
FOR UPDATE;

-- name: InsertTicketType :one
INSERT INTO ticket_types (
    id, event_id, name, description, price_amount_minor, currency, capacity,
    sold_count, held_count, sales_start_at, sales_end_at, position, created_at, updated_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, 0, 0, $8, $9, $10, $11, $12)
RETURNING id, event_id, name, description, price_amount_minor, currency, capacity,
          sold_count, held_count, sales_start_at, sales_end_at, position, created_at, updated_at;

-- name: UpdateTicketType :one
UPDATE ticket_types
SET name = $2,
    description = $3,
    price_amount_minor = $4,
    currency = $5,
    capacity = $6,
    sales_start_at = $7,
    sales_end_at = $8,
    position = $9,
    updated_at = $10
WHERE id = $1
  AND ($6::integer IS NULL OR sold_count + held_count <= $6::integer)
RETURNING id, event_id, name, description, price_amount_minor, currency, capacity,
          sold_count, held_count, sales_start_at, sales_end_at, position, created_at, updated_at;

-- name: DeleteTicketTypeIfUnused :execrows
DELETE FROM ticket_types
WHERE id = $1
  AND sold_count = 0
  AND held_count = 0;

-- name: GetRegistrationSettings :one
SELECT event_id, mode, event_capacity, waitlist_enabled, created_at, updated_at
FROM registration_settings
WHERE event_id = $1;

-- name: UpsertRegistrationSettings :one
INSERT INTO registration_settings (event_id, mode, event_capacity, waitlist_enabled, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (event_id) DO UPDATE
SET mode = EXCLUDED.mode,
    event_capacity = EXCLUDED.event_capacity,
    waitlist_enabled = EXCLUDED.waitlist_enabled,
    updated_at = EXCLUDED.updated_at
RETURNING event_id, mode, event_capacity, waitlist_enabled, created_at, updated_at;

-- name: ListRegistrationQuestions :many
SELECT id, event_id, position, label, question_type, required, options, created_at, updated_at
FROM registration_questions
WHERE event_id = $1
ORDER BY position ASC, id ASC;

-- name: DeleteRegistrationQuestionsByEvent :exec
DELETE FROM registration_questions
WHERE event_id = $1;

-- name: InsertRegistrationQuestion :one
INSERT INTO registration_questions (
    id, event_id, position, label, question_type, required, options, created_at, updated_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING id, event_id, position, label, question_type, required, options, created_at, updated_at;
