-- name: GetUser :one
SELECT user_id, first_name, last_name, username, language_code,
       is_admin, is_blacklisted, is_contributor, created_at, updated_at
FROM users
WHERE user_id = $1;

-- name: UpsertUser :one
INSERT INTO users (user_id, first_name, last_name, username, language_code)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (user_id) DO UPDATE SET
    first_name    = EXCLUDED.first_name,
    last_name     = EXCLUDED.last_name,
    username      = EXCLUDED.username,
    language_code = EXCLUDED.language_code,
    updated_at    = now()
RETURNING user_id, first_name, last_name, username, language_code,
          is_admin, is_blacklisted, is_contributor, created_at, updated_at;

-- name: SetUserAdmin :exec
UPDATE users SET is_admin = $2, updated_at = now() WHERE user_id = $1;

-- name: SetUserBlacklisted :exec
UPDATE users SET is_blacklisted = $2, updated_at = now() WHERE user_id = $1;
