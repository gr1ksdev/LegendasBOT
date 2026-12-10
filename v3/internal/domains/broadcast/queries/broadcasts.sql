-- name: InsertBroadcast :exec
INSERT INTO broadcasts (id, actor_id, audience, target_id, payload, send_at, total)
VALUES ($1, $2, $3, $4, sqlc.arg(payload)::jsonb, $5, $6);

-- name: InsertBroadcastDelivery :exec
INSERT INTO broadcast_deliveries (broadcast_id, target_type, target_id) VALUES ($1, $2, $3);

-- name: GetBroadcast :one
SELECT id, actor_id, audience, target_id, payload, send_at, status,
       total, sent, failed, skipped, last_error, created_at, started_at, finished_at, updated_at
FROM broadcasts
WHERE id = $1;

-- name: ListBroadcasts :many
SELECT id, actor_id, audience, target_id, payload, send_at, status,
       total, sent, failed, skipped, last_error, created_at, started_at, finished_at, updated_at
FROM broadcasts
ORDER BY created_at DESC
LIMIT $1 OFFSET $2;

-- name: CountBroadcasts :one
SELECT count(*) FROM broadcasts;

-- name: ListDueBroadcasts :many
SELECT id, actor_id, audience, target_id, payload, send_at, status,
       total, sent, failed, skipped, last_error, created_at, started_at, finished_at, updated_at
FROM broadcasts
WHERE (status = 'queued' AND send_at <= $1) OR status = 'sending'
ORDER BY send_at
LIMIT $2;

-- name: MarkBroadcastSending :execrows
UPDATE broadcasts SET status = 'sending', started_at = coalesce(started_at, now()), updated_at = now()
WHERE id = $1 AND status = 'queued';

-- name: CancelBroadcast :execrows
UPDATE broadcasts SET status = 'canceled', finished_at = now(), updated_at = now()
WHERE id = $1 AND status IN ('queued', 'sending');

-- name: CompleteBroadcastIfDone :execrows
UPDATE broadcasts SET status = 'done', finished_at = now(), updated_at = now()
WHERE id = $1 AND status = 'sending' AND total > 0 AND (sent + failed + skipped) >= total;

-- name: ListPendingDeliveries :many
SELECT id, broadcast_id, target_type, target_id, status, attempts, error, created_at, updated_at
FROM broadcast_deliveries
WHERE broadcast_id = $1 AND status = 'pending'
ORDER BY created_at
LIMIT $2;

-- name: ClaimDelivery :one
UPDATE broadcast_deliveries
SET status = 'processing', attempts = attempts + 1, updated_at = now()
WHERE id = sqlc.arg(id) AND status = 'pending'
RETURNING id, broadcast_id, target_type, target_id, status, attempts, error, created_at, updated_at;

-- name: MarkDeliverySent :execrows
UPDATE broadcast_deliveries SET status = 'sent', error = NULL, updated_at = now()
WHERE id = $1 AND status = 'processing';

-- name: MarkDeliveryPending :exec
UPDATE broadcast_deliveries SET status = 'pending', error = $2, updated_at = now()
WHERE id = $1 AND status = 'processing';

-- name: MarkDeliveryFailed :execrows
UPDATE broadcast_deliveries SET status = 'failed', error = $2, updated_at = now()
WHERE id = $1 AND status = 'processing';

-- name: MarkPendingDeliveriesSkipped :execrows
UPDATE broadcast_deliveries SET status = 'skipped', error = $2, updated_at = now()
WHERE broadcast_id = $1 AND status = 'pending';

-- name: IncrementBroadcastSent :exec
UPDATE broadcasts SET sent = sent + 1, updated_at = now() WHERE id = $1;

-- name: IncrementBroadcastFailed :exec
UPDATE broadcasts SET failed = failed + 1, last_error = $2, updated_at = now() WHERE id = $1;

-- name: IncrementBroadcastSkipped :exec
UPDATE broadcasts SET skipped = skipped + $2, updated_at = now() WHERE id = $1;

-- name: RetryFailedBroadcast :exec
UPDATE broadcasts
SET status = CASE WHEN send_at <= now() THEN 'sending' ELSE 'queued' END,
    finished_at = NULL, updated_at = now()
WHERE id = $1;

-- name: ResetFailedDeliveries :execrows
UPDATE broadcast_deliveries SET status = 'pending', attempts = 0, error = NULL, updated_at = now()
WHERE broadcast_id = $1 AND status = 'failed';

-- name: DecrementBroadcastFailed :exec
UPDATE broadcasts SET failed = GREATEST(failed - $2, 0), updated_at = now() WHERE id = $1;

-- name: CountRecipientUsers :one
SELECT count(*) FROM users WHERE NOT is_blacklisted;

-- name: CountRecipientChannels :one
SELECT count(*) FROM channels;

-- name: ListRecipientUsers :many
SELECT user_id, 'user'::text AS target_type FROM users WHERE NOT is_blacklisted ORDER BY user_id;

-- name: ListRecipientChannels :many
SELECT id AS target_id, 'channel'::text AS target_type FROM channels ORDER BY id;

-- name: RecoverStaleDeliveries :execrows
UPDATE broadcast_deliveries SET status = 'pending', updated_at = now()
WHERE status = 'processing' AND updated_at < $1;
