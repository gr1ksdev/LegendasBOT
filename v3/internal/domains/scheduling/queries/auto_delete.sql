-- name: InsertAutoDelete :exec
INSERT INTO auto_delete_posts (channel_id, telegram_message_id, delete_at)
VALUES ($1, $2, $3);

-- name: ClaimAutoDelete :one
UPDATE auto_delete_posts
SET status = 'processing'
WHERE id = sqlc.arg(id) AND status = 'pending'
RETURNING id, channel_id, telegram_message_id, delete_at;

-- name: MarkAutoDeleteDone :exec
UPDATE auto_delete_posts SET status = 'done' WHERE id = $1;

-- name: MarkAutoDeleteFailed :exec
UPDATE auto_delete_posts SET status = 'failed' WHERE id = $1;

-- name: RecoverStaleAutoDelete :execrows
UPDATE auto_delete_posts SET status = 'pending'
WHERE status = 'processing' AND delete_at < $1;

-- name: ListPendingAutoDelete :many
SELECT id, channel_id, telegram_message_id, delete_at
FROM auto_delete_posts
WHERE status = 'pending';
