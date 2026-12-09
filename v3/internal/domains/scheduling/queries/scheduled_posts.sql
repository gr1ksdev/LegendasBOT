-- name: InsertScheduledPost :one
INSERT INTO scheduled_posts (channel_id, owner_id, payload, schedule_type, scheduled_at,
                             next_run_at, pin_message, auto_delete_min)
VALUES ($1, $2, sqlc.arg(payload)::jsonb, 'once', sqlc.arg(at), sqlc.arg(at), $3, $4)
RETURNING id;

-- name: ClaimScheduledPost :one
UPDATE scheduled_posts
SET status = 'processing', claimed_at = now(), updated_at = now()
WHERE id = sqlc.arg(id) AND status = 'pending'
RETURNING id, channel_id, owner_id, payload, schedule_type, next_run_at, repeat_until,
          repeat_days, interval_min, window_start, window_end, pin_message, auto_delete_min;

-- name: MarkScheduledPostSent :exec
UPDATE scheduled_posts SET status = 'sent', updated_at = now() WHERE id = $1;

-- name: RescheduleScheduledPost :exec
UPDATE scheduled_posts SET status = 'pending', claimed_at = NULL, next_run_at = $2, updated_at = now()
WHERE id = $1;

-- name: MarkScheduledPostFailed :exec
UPDATE scheduled_posts SET status = 'failed', last_error = $2, updated_at = now() WHERE id = $1;

-- name: RecoverStaleScheduledPosts :execrows
UPDATE scheduled_posts SET status = 'pending', claimed_at = NULL, updated_at = now()
WHERE status = 'processing' AND claimed_at < $1;

-- name: ListPendingScheduledPosts :many
SELECT id, channel_id, owner_id, payload, schedule_type, next_run_at, repeat_until,
       repeat_days, interval_min, window_start, window_end, pin_message, auto_delete_min
FROM scheduled_posts
WHERE status = 'pending' AND next_run_at IS NOT NULL;
