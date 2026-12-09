-- name: SavePostTemplate :one
INSERT INTO post_templates (id, user_id, name, payload, created_at, updated_at)
VALUES (sqlc.arg(id), sqlc.arg(user_id), sqlc.arg(name), sqlc.arg(payload)::jsonb, now(), now())
ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, payload = EXCLUDED.payload, updated_at = now()
WHERE post_templates.user_id = EXCLUDED.user_id
RETURNING id;

-- name: ListPostTemplatesByUser :many
SELECT id, name, created_at, updated_at
FROM post_templates
WHERE user_id = $1
ORDER BY updated_at DESC;

-- name: GetPostTemplate :one
SELECT id, user_id, name, payload
FROM post_templates
WHERE id = $1;

-- name: DeletePostTemplate :execrows
DELETE FROM post_templates WHERE id = $1 AND user_id = $2;
