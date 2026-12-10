-- name: ListUsersAdmin :many
SELECT user_id, first_name, username, is_admin, is_blacklisted, created_at
FROM users
ORDER BY created_at DESC
LIMIT $1 OFFSET $2;

-- name: CountUsersAdmin :one
SELECT count(*) FROM users;

-- name: GetUserAdmin :one
SELECT user_id, first_name, username, is_admin, is_blacklisted, is_contributor, created_at
FROM users
WHERE user_id = $1;

-- name: ListChannelsAdmin :many
SELECT c.id, c.title, c.owner_id, u.first_name AS owner_name, c.created_at
FROM channels c
LEFT JOIN users u ON u.user_id = c.owner_id
ORDER BY c.created_at DESC
LIMIT $1 OFFSET $2;

-- name: CountChannelsAdmin :one
SELECT count(*) FROM channels;

-- name: ListServerSettings :many
SELECT key, value, updated_at
FROM server_settings
ORDER BY key;

-- name: UpsertServerSetting :exec
INSERT INTO server_settings (key, value, updated_at)
VALUES ($1, $2::jsonb, now())
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now();

-- name: DeleteServerSetting :execrows
DELETE FROM server_settings WHERE key = $1;
