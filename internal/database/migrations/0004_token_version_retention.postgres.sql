-- 0004 (Postgres): revogação de JWT + retenção/eviction (auditoria Pacote 2).
-- users.token_version: claim `tv` real; logout/blacklist/toggle de admin
-- incrementam e revogam tokens emitidos antes. Default 1 casa com o `tv`
-- que os tokens já emitidos carregam (sessões atuais não caem no deploy).
-- custom_emojis.last_accessed_at: LRU da eviction do cache de emojis.
ALTER TABLE users ADD COLUMN IF NOT EXISTS token_version bigint NOT NULL DEFAULT 1;
ALTER TABLE custom_emojis ADD COLUMN IF NOT EXISTS last_accessed_at timestamptz;

-- Índices das limpezas de retenção (status + idade) e do LRU de emoji.
CREATE INDEX IF NOT EXISTS idx_auto_delete_status_updated
    ON auto_delete_posts (status, updated_at);
CREATE INDEX IF NOT EXISTS idx_scheduled_status_updated
    ON scheduled_posts (status, updated_at);
CREATE INDEX IF NOT EXISTS idx_votes_created_at
    ON votes (created_at);
CREATE INDEX IF NOT EXISTS idx_custom_emojis_last_accessed
    ON custom_emojis (last_accessed_at);
