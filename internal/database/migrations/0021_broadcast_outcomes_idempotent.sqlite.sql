-- 0021 (SQLite): mesma mudança da variante Postgres no que o
-- SQLite permite sem rebuild de tabela: tabela nova já nasce com
-- CHECK; CHECK em tabela existente exigiria recriar a tabela (em
-- dev a validação fica na aplicação, mesmo critério da 0013).
CREATE TABLE IF NOT EXISTS broadcast_job_outcomes (
    job_id text PRIMARY KEY,
    broadcast_id text NOT NULL DEFAULT '',
    chat_id integer NOT NULL DEFAULT 0,
    outcome text NOT NULL CHECK (outcome IN ('sent','failed','unreachable','discarded')),
    created_at datetime
);
CREATE INDEX IF NOT EXISTS idx_broadcast_job_outcomes_batch ON broadcast_job_outcomes (broadcast_id);
CREATE INDEX IF NOT EXISTS idx_broadcast_job_outcomes_created ON broadcast_job_outcomes (created_at);

ALTER TABLE broadcast_batches ADD COLUMN dispatch_fingerprint text NOT NULL DEFAULT '';
ALTER TABLE broadcast_batches ADD COLUMN outcomes_tracked numeric NOT NULL DEFAULT 0;
ALTER TABLE broadcast_batches ADD COLUMN alerted_failures integer NOT NULL DEFAULT 0;
ALTER TABLE channels ADD COLUMN broadcast_unreachable_at datetime;

-- Lote legado aberto há mais de 7 dias é histórico fechado (ver
-- variante Postgres).
UPDATE broadcast_batches
SET status = 'finished',
    enqueued = MAX(enqueued, 0),
    total = MAX(total, enqueued, 0),
    finished_at = COALESCE(finished_at, auto_delete_recorded_at, updated_at, created_at, CURRENT_TIMESTAMP)
WHERE outcomes_tracked = 0
  AND status <> 'finished'
  AND created_at < datetime('now', '-7 days');
UPDATE broadcast_batches
SET finished_at = COALESCE(auto_delete_recorded_at, updated_at, created_at, CURRENT_TIMESTAMP)
WHERE status = 'finished' AND finished_at IS NULL;
UPDATE broadcast_batches SET status = 'finished'
WHERE status <> 'finished' AND finished_at IS NOT NULL;

-- Duplicatas históricas do mesmo (broadcast, chat, mensagem):
-- mantém a mais antiga e cria o índice único parcial.
DELETE FROM auto_delete_posts
WHERE broadcast_id <> ''
  AND id NOT IN (
      SELECT MIN(id) FROM auto_delete_posts
      WHERE broadcast_id <> ''
      GROUP BY broadcast_id, channel_id, message_id
  );
CREATE UNIQUE INDEX IF NOT EXISTS uq_autodel_broadcast_chat_message
    ON auto_delete_posts (broadcast_id, channel_id, message_id)
    WHERE broadcast_id <> '';

CREATE INDEX IF NOT EXISTS idx_broadcast_batches_unfinished_updated
    ON broadcast_batches (status, updated_at);
