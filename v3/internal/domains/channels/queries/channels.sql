-- name: GetChannel :one
SELECT id, title, invite_url, owner_id, token_version
FROM channels
WHERE id = $1;

-- name: GetChannelSettings :one
SELECT channel_id, new_pack_caption, new_pack_buttons, new_pack_sticker_buttons,
       new_pack_position, new_pack_reply_sticker, reactions_mode, reaction_position,
       dynamic_links, dl_bot_buttons, dl_bot_captions, dl_bot_reactions,
       native_reactions_enabled, native_reactions, native_reaction_mode,
       bot_reactions, bot_reactions_position
FROM channel_settings
WHERE channel_id = $1;

-- name: GetDefaultCaption :one
SELECT id, channel_id, text, entities, use_entities, link_preview
FROM captions
WHERE channel_id = $1 AND kind = 'default';

-- name: ListCustomCaptions :many
SELECT id, channel_id, code, text, entities, use_entities, link_preview
FROM captions
WHERE channel_id = $1 AND kind = 'custom'
ORDER BY created_at;

-- name: ListCaptionButtons :many
SELECT id, caption_id, label, url, style, row, col
FROM caption_buttons
WHERE caption_id = ANY(sqlc.slice('caption_ids')::uuid[])
ORDER BY row, col;

-- name: GetMessagePermissions :one
SELECT caption_id, link_preview, message, audio, video, photo, document, sticker, gif, reactions
FROM message_permissions
WHERE caption_id = $1;

-- name: GetButtonPermissions :one
SELECT caption_id, message, audio, video, photo, document, sticker, gif
FROM button_permissions
WHERE caption_id = $1;

-- name: GetSeparator :one
SELECT channel_id, type, sticker_file_id, sticker_url, emoji_text, emoji_id, emoji_entities
FROM separators
WHERE channel_id = $1;

-- name: IsUserBlacklisted :one
SELECT is_blacklisted FROM users WHERE user_id = $1;

-- name: GetChannelOwner :one
SELECT owner_id FROM channels WHERE id = $1;

-- name: CountChannelsByOwner :one
SELECT count(*) FROM channels WHERE owner_id = $1;

-- name: ListChannelsByOwner :many
SELECT id, title FROM channels WHERE owner_id = $1 ORDER BY title;

-- name: ListChannelSummariesByOwner :many
SELECT id, title, username, invite_url, owner_id, created_at, updated_at
FROM channels
WHERE owner_id = $1
ORDER BY title;

-- name: UpdateDefaultCaption :execrows
UPDATE captions
SET text = $2, link_preview = $3, use_entities = FALSE, entities = NULL, updated_at = now()
WHERE channel_id = $1 AND kind = 'default';

-- name: InsertChannel :exec
INSERT INTO channels (id, title, username, invite_url, owner_id)
VALUES ($1, $2, $3, $4, $5);

-- name: InsertChannelSettings :exec
INSERT INTO channel_settings (channel_id, new_pack_caption)
VALUES ($1, $2)
ON CONFLICT (channel_id) DO NOTHING;

-- name: InsertDefaultCaption :one
INSERT INTO captions (channel_id, kind, text)
VALUES ($1, 'default', $2)
RETURNING id;

-- name: InsertMessagePermissions :exec
INSERT INTO message_permissions (caption_id) VALUES ($1)
ON CONFLICT (caption_id) DO NOTHING;

-- name: InsertButtonPermissions :exec
INSERT INTO button_permissions (caption_id) VALUES ($1)
ON CONFLICT (caption_id) DO NOTHING;

-- name: InsertCaptionButton :exec
INSERT INTO caption_buttons (caption_id, label, url, style, row, col)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: UpdateCaptionButton :execrows
UPDATE caption_buttons
SET label = sqlc.arg(label), url = sqlc.arg(url), style = sqlc.arg(style),
    row = sqlc.arg(row), col = sqlc.arg(col), updated_at = now()
WHERE caption_buttons.id = sqlc.arg(id)
  AND caption_buttons.caption_id IN (SELECT captions.id FROM captions WHERE captions.channel_id = sqlc.arg(channel_id) AND captions.kind = 'default');

-- name: DeleteCaptionButton :execrows
DELETE FROM caption_buttons
WHERE caption_buttons.id = sqlc.arg(id)
  AND caption_buttons.caption_id IN (SELECT captions.id FROM captions WHERE captions.channel_id = sqlc.arg(channel_id) AND captions.kind = 'default');

-- name: UpdateCaptionButtonPosition :execrows
UPDATE caption_buttons
SET row = sqlc.arg(row), col = sqlc.arg(col), updated_at = now()
WHERE caption_buttons.id = sqlc.arg(id)
  AND caption_buttons.caption_id IN (SELECT captions.id FROM captions WHERE captions.channel_id = sqlc.arg(channel_id) AND captions.kind = 'default');

-- name: UpsertMessagePermissions :exec
INSERT INTO message_permissions (caption_id, link_preview, message, audio, video, photo, document, sticker, gif, reactions)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
ON CONFLICT (caption_id) DO UPDATE SET
    link_preview = EXCLUDED.link_preview, message = EXCLUDED.message, audio = EXCLUDED.audio,
    video = EXCLUDED.video, photo = EXCLUDED.photo, document = EXCLUDED.document,
    sticker = EXCLUDED.sticker, gif = EXCLUDED.gif, reactions = EXCLUDED.reactions;

-- name: UpsertButtonPermissions :exec
INSERT INTO button_permissions (caption_id, message, audio, video, photo, document, sticker, gif)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (caption_id) DO UPDATE SET
    message = EXCLUDED.message, audio = EXCLUDED.audio, video = EXCLUDED.video,
    photo = EXCLUDED.photo, document = EXCLUDED.document, sticker = EXCLUDED.sticker, gif = EXCLUDED.gif;

-- name: UpdateChannelOwner :execrows
UPDATE channels SET owner_id = sqlc.arg(new_owner_id), updated_at = now()
WHERE id = sqlc.arg(channel_id) AND owner_id = sqlc.arg(expected_owner_id);

-- name: DeleteChannel :execrows
DELETE FROM channels
WHERE id = sqlc.arg(channel_id) AND owner_id = sqlc.arg(expected_owner_id);
