-- name: UpsertConnectedAccount :one
INSERT INTO connected_accounts (id, user_id, telegram_user_id, username, first_name, session, status)
VALUES (sqlc.arg(id), sqlc.arg(user_id), sqlc.arg(telegram_user_id), sqlc.arg(username),
        sqlc.arg(first_name), sqlc.arg(session), 'active')
ON CONFLICT (user_id) DO UPDATE SET
    telegram_user_id = EXCLUDED.telegram_user_id,
    username         = EXCLUDED.username,
    first_name       = EXCLUDED.first_name,
    session          = EXCLUDED.session,
    status           = 'active',
    updated_at       = now()
RETURNING id, user_id, telegram_user_id, username, first_name, status, created_at, updated_at;

-- name: GetConnectedAccount :one
SELECT id, user_id, telegram_user_id, username, first_name, session, status
FROM connected_accounts
WHERE user_id = $1 AND status = 'active';

-- name: DeleteConnectedAccount :execrows
DELETE FROM connected_accounts WHERE user_id = $1;

-- name: ListAdminAccounts :many
SELECT id, telegram_user_id, username, phone, enabled, created_at, updated_at
FROM admin_mtproto_accounts
ORDER BY created_at;

-- name: GetEnabledAdminSession :one
SELECT id, session
FROM admin_mtproto_accounts
WHERE enabled = TRUE
ORDER BY updated_at DESC
LIMIT 1;

-- name: InsertAdminAccount :one
INSERT INTO admin_mtproto_accounts (id, telegram_user_id, username, phone, session)
VALUES (sqlc.arg(id), $1, $2, $3, $4)
RETURNING id;

-- name: ToggleAdminAccount :exec
UPDATE admin_mtproto_accounts SET enabled = NOT enabled, updated_at = now() WHERE id = $1;

-- name: DeleteAdminAccount :execrows
DELETE FROM admin_mtproto_accounts WHERE id = $1;
