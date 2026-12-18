-- 0020 (SQLite): mesma mudança da variante Postgres. Sem
-- ADD COLUMN IF NOT EXISTS: em banco novo a baseline já criou as
-- colunas (models atuais) e o runner ignora "duplicate column name".
ALTER TABLE broadcast_batches ADD COLUMN total integer NOT NULL DEFAULT 0;
ALTER TABLE broadcast_batches ADD COLUMN sent integer NOT NULL DEFAULT 0;
ALTER TABLE broadcast_batches ADD COLUMN failed integer NOT NULL DEFAULT 0;
ALTER TABLE broadcast_batches ADD COLUMN unreachable integer NOT NULL DEFAULT 0;
ALTER TABLE broadcast_batches ADD COLUMN discarded integer NOT NULL DEFAULT 0;
ALTER TABLE broadcast_batches ADD COLUMN dispatch_discarded integer NOT NULL DEFAULT 0;
ALTER TABLE broadcast_batches ADD COLUMN status text NOT NULL DEFAULT 'dispatching';
ALTER TABLE broadcast_batches ADD COLUMN finished_at datetime;
-- Lote legado é HISTÓRICO fechado, nunca running/dispatching
-- eterno: os jobs dele já saíram da fila há muito (o fechamento
-- novo não os reabre) e pending fantasma em finished não pode
-- existir. total/enqueued preservam o tamanho histórico;
-- sent/failed/... ficam zerados porque o desfecho por job não
-- era contado — finished_at cai para auto_delete_recorded_at ou
-- o updated_at/created_at do lote. enqueued=-1 legado (dispatch
-- interrompido antes desta migração) fecha com enqueued=0: os
-- jobs que entraram já tiveram desfecho sem contagem.
UPDATE broadcast_batches
SET total = MAX(enqueued, 0),
    enqueued = MAX(enqueued, 0),
    status = 'finished',
    finished_at = COALESCE(auto_delete_recorded_at, updated_at, created_at, CURRENT_TIMESTAMP)
WHERE status = 'dispatching';
CREATE INDEX IF NOT EXISTS idx_broadcast_batches_status_created ON broadcast_batches (status, created_at);
ALTER TABLE users ADD COLUMN broadcast_unreachable_at datetime;
ALTER TABLE admin_alert_configs ADD COLUMN limiar_broadcast_falhas integer NOT NULL DEFAULT 10;
ALTER TABLE admin_alert_configs ADD COLUMN limiar_broadcast_percentual integer NOT NULL DEFAULT 20;
