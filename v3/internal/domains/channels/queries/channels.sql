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
