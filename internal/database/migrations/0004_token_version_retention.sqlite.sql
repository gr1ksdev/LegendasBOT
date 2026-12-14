-- 0004 (SQLite): mesma mudança da variante Postgres.
-- O SQLite não tem ADD COLUMN IF NOT EXISTS: em banco novo a baseline
-- (AutoMigrate dos models atuais) já criou as colunas e o ADD COLUMN
-- falha com "duplicate column name", que o runner ignora de propósito
-- (ver apply em migrations.go). Em banco existente a coluna entra aqui.
ALTER TABLE users ADD COLUMN token_version integer NOT NULL DEFAULT 1;
ALTER TABLE custom_emojis ADD COLUMN last_accessed_at datetime;

CREATE INDEX IF NOT EXISTS idx_auto_delete_status_updated
    ON auto_delete_posts (status, updated_at);
CREATE INDEX IF NOT EXISTS idx_scheduled_status_updated
    ON scheduled_posts (status, updated_at);
CREATE INDEX IF NOT EXISTS idx_votes_created_at
    ON votes (created_at);
CREATE INDEX IF NOT EXISTS idx_custom_emojis_last_accessed
    ON custom_emojis (last_accessed_at);
