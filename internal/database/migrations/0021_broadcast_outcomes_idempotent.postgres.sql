-- 0021 (Postgres): desfecho de broadcast idempotente por job +
-- fingerprint do dispatch + canal inalcançável + CHECKs/índices.
--
-- broadcast_job_outcomes é o claim único do desfecho final de cada
-- job (PK job_id): ack falho/reprocessamento não conta o mesmo job
-- duas vezes no lote. Insert + incremento do contador vão na mesma
-- transação no repositório.
CREATE TABLE IF NOT EXISTS broadcast_job_outcomes (
    job_id text PRIMARY KEY,
    broadcast_id text NOT NULL DEFAULT '',
    chat_id bigint NOT NULL DEFAULT 0,
    outcome text NOT NULL,
    created_at timestamptz,
    CONSTRAINT chk_broadcast_job_outcomes_outcome
        CHECK (outcome IN ('sent','failed','unreachable','discarded'))
);
CREATE INDEX IF NOT EXISTS idx_broadcast_job_outcomes_batch ON broadcast_job_outcomes (broadcast_id);
CREATE INDEX IF NOT EXISTS idx_broadcast_job_outcomes_created ON broadcast_job_outcomes (created_at);

-- Fingerprint do payload do dispatch (retry com a mesma
-- Idempotency-Key e payload divergente = 409), marca de lote com
-- desfechos rastreados por job (reconciliação só recomputa esses)
-- e marca d'água do alerta de falhas finais por lote.
ALTER TABLE broadcast_batches ADD COLUMN IF NOT EXISTS dispatch_fingerprint text NOT NULL DEFAULT '';
ALTER TABLE broadcast_batches ADD COLUMN IF NOT EXISTS outcomes_tracked boolean NOT NULL DEFAULT false;
ALTER TABLE broadcast_batches ADD COLUMN IF NOT EXISTS alerted_failures bigint NOT NULL DEFAULT 0;

-- Canal que tomou erro permanente de broadcast (bot removido/sem
-- direitos/chat inexistente) sai dos broadcasts em massa até o bot
-- voltar a ser admin ou um envio direto ser entregue.
ALTER TABLE channels ADD COLUMN IF NOT EXISTS broadcast_unreachable_at timestamptz;

-- Lote não rastreado (legado pré-0021, inclusive o que uma 0020
-- anterior deixou 'running') aberto há mais de 7 dias é histórico:
-- nenhum job dele continua na fila (teto da fila drena em minutos).
-- Fecha coerente em vez de running/dispatching eterno. Lote recente
-- não é tocado: pode estar genuinamente enviando na subida.
UPDATE broadcast_batches
SET status = 'finished',
    enqueued = GREATEST(enqueued, 0),
    total = GREATEST(total, enqueued, 0),
    finished_at = COALESCE(finished_at, auto_delete_recorded_at, updated_at, created_at, now())
WHERE outcomes_tracked = false
  AND status <> 'finished'
  AND created_at < now() - interval '7 days';

-- Duplicatas históricas de auto_delete_posts do mesmo broadcast
-- (hook repetido antes do claim por job): mantém a linha mais
-- antiga por (broadcast, chat, mensagem) para o índice único
-- abaixo poder nascer. Auto-delete comum (broadcast_id='') fora.
DELETE FROM auto_delete_posts a
USING auto_delete_posts b
WHERE a.broadcast_id <> ''
  AND a.broadcast_id = b.broadcast_id
  AND a.channel_id = b.channel_id
  AND a.message_id = b.message_id
  AND a.id > b.id;
CREATE UNIQUE INDEX IF NOT EXISTS uq_autodel_broadcast_chat_message
    ON auto_delete_posts (broadcast_id, channel_id, message_id)
    WHERE broadcast_id <> '';

-- Coerência status x finished_at antes do CHECK: finished sem
-- data ganha a melhor data conhecida; data sem finished fecha.
UPDATE broadcast_batches
SET finished_at = COALESCE(auto_delete_recorded_at, updated_at, created_at, now())
WHERE status = 'finished' AND finished_at IS NULL;
UPDATE broadcast_batches SET status = 'finished'
WHERE status <> 'finished' AND finished_at IS NOT NULL;

-- CHECKs novos entram NOT VALID e tentam validar (mesmo critério
-- da 0013): dado legado fora da faixa não trava o deploy, só fica
-- no NOTICE; linha nova fora da faixa é barrada na escrita.
DO $$
DECLARE
    c record;
BEGIN
    FOR c IN
        SELECT * FROM (VALUES
            ('broadcast_batches', 'chk_broadcast_batches_status',
             'status IN (''dispatching'',''running'',''finished'')'),
            ('broadcast_batches', 'chk_broadcast_batches_counters',
             'total >= 0 AND sent >= 0 AND failed >= 0 AND unreachable >= 0 AND discarded >= 0 AND dispatch_discarded >= 0 AND alerted_failures >= 0 AND enqueued >= -1'),
            ('broadcast_batches', 'chk_broadcast_batches_finished',
             '(status = ''finished'') = (finished_at IS NOT NULL)'),
            ('broadcast_batches', 'chk_broadcast_batches_dispatching',
             'status <> ''dispatching'' OR enqueued = -1'),
            ('admin_alert_configs', 'chk_admin_alert_configs_broadcast_limiares',
             'limiar_broadcast_falhas >= 1 AND limiar_broadcast_falhas <= 100000 AND limiar_broadcast_percentual >= 1 AND limiar_broadcast_percentual <= 100')
        ) AS t(tbl, name, expr)
    LOOP
        IF EXISTS (SELECT 1 FROM pg_constraint WHERE conname = c.name) THEN
            CONTINUE;
        END IF;
        EXECUTE format('ALTER TABLE %I ADD CONSTRAINT %I CHECK (%s) NOT VALID', c.tbl, c.name, c.expr);
        BEGIN
            EXECUTE format('ALTER TABLE %I VALIDATE CONSTRAINT %I', c.tbl, c.name);
        EXCEPTION WHEN OTHERS THEN
            RAISE NOTICE 'CHECK % ficou NOT VALID: %', c.name, SQLERRM;
        END;
    END LOOP;
END $$;

CREATE INDEX IF NOT EXISTS idx_broadcast_batches_unfinished_updated
    ON broadcast_batches (status, updated_at) WHERE status <> 'finished';
CREATE INDEX IF NOT EXISTS idx_users_broadcast_unreachable
    ON users (broadcast_unreachable_at) WHERE broadcast_unreachable_at IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_channels_broadcast_unreachable
    ON channels (broadcast_unreachable_at) WHERE broadcast_unreachable_at IS NOT NULL;
