-- 0020 (Postgres): lote de broadcast sempre criado, com contadores
-- de desfecho final + usuário inalcançável + limiar próprio do
-- alerta de broadcast.
--
-- broadcast_batches ganha total/sent/failed/unreachable/discarded/
-- dispatch_discarded/status/finished_at: o lote deixa de existir
-- só para a exclusão automática e passa a fechar a conta de todo
-- broadcast (GET /api/admin/broadcasts). Lotes antigos (só com
-- exclusão automática) ficam com contadores zerados e status
-- fechado coerente (finished, sem pending fantasma): são
-- histórico e a retenção os apaga no prazo normal.
ALTER TABLE broadcast_batches ADD COLUMN IF NOT EXISTS total bigint NOT NULL DEFAULT 0;
ALTER TABLE broadcast_batches ADD COLUMN IF NOT EXISTS sent bigint NOT NULL DEFAULT 0;
ALTER TABLE broadcast_batches ADD COLUMN IF NOT EXISTS failed bigint NOT NULL DEFAULT 0;
ALTER TABLE broadcast_batches ADD COLUMN IF NOT EXISTS unreachable bigint NOT NULL DEFAULT 0;
ALTER TABLE broadcast_batches ADD COLUMN IF NOT EXISTS discarded bigint NOT NULL DEFAULT 0;
ALTER TABLE broadcast_batches ADD COLUMN IF NOT EXISTS dispatch_discarded bigint NOT NULL DEFAULT 0;
ALTER TABLE broadcast_batches ADD COLUMN IF NOT EXISTS status text NOT NULL DEFAULT 'dispatching';
ALTER TABLE broadcast_batches ADD COLUMN IF NOT EXISTS finished_at timestamptz;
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
SET total = GREATEST(enqueued, 0),
    enqueued = GREATEST(enqueued, 0),
    status = 'finished',
    finished_at = COALESCE(auto_delete_recorded_at, updated_at, created_at, now())
WHERE status = 'dispatching';
CREATE INDEX IF NOT EXISTS idx_broadcast_batches_status_created ON broadcast_batches (status, created_at);

-- Usuário que bloqueou o bot / desativou a conta / chat sumiu num
-- broadcast: sai dos próximos broadcasts em massa até interagir
-- de novo (UpsertUser limpa a marca).
ALTER TABLE users ADD COLUMN IF NOT EXISTS broadcast_unreachable_at timestamptz;

-- Limiar próprio do alerta de falhas de broadcast: falhas FINAIS
-- (failed+unreachable, sem tentativa e sem 429/flood) precisam
-- atingir o absoluto E o percentual sobre os concluídos.
ALTER TABLE admin_alert_configs ADD COLUMN IF NOT EXISTS limiar_broadcast_falhas bigint NOT NULL DEFAULT 10;
ALTER TABLE admin_alert_configs ADD COLUMN IF NOT EXISTS limiar_broadcast_percentual bigint NOT NULL DEFAULT 20;
