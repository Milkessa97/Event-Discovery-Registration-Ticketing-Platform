-- name: CountPendingOutboxEvents :one
SELECT count(*)::bigint AS pending_count
FROM outbox_events
WHERE published_at IS NULL;
