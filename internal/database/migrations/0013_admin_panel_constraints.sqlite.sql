-- 0013 (SQLite): mesma mudança da variante Postgres no que o
-- SQLite permite sem rebuild de tabela (CHECK novo exigiria
-- recriar a tabela; em dev o risco é baixo e a validação fica na
-- aplicação). Backfill do last_sent_at e índices de retenção.

UPDATE admin_alert_states
SET last_sent_at = COALESCE(created_at, CURRENT_TIMESTAMP)
WHERE last_sent_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_channel_events_source_created ON channel_events (source, created_at);
CREATE INDEX IF NOT EXISTS idx_votes_created ON votes (created_at);
CREATE INDEX IF NOT EXISTS idx_auto_delete_status_updated ON auto_delete_posts (status, updated_at);
CREATE INDEX IF NOT EXISTS idx_scheduled_status_updated ON scheduled_posts (status, updated_at);
CREATE INDEX IF NOT EXISTS idx_broadcast_batches_created ON broadcast_batches (created_at);
