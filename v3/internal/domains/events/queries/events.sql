-- name: InsertChannelEvent :exec
INSERT INTO channel_events (channel_id, channel_title, owner_id, actor_id, source, event_type,
                            status, message_type, telegram_message_id, error_message, metadata)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, sqlc.arg(metadata)::jsonb);

-- name: DeleteChannelEventsOlderThan :exec
DELETE FROM channel_events WHERE created_at < $1;
