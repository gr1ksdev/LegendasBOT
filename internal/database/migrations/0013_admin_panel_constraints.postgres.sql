-- 0013 (Postgres): CHECKs das tabelas do Painel Admin (0012 nasceu
-- sem FK/CHECK) + índices de retenção/busca + last_sent_at NOT NULL.
-- FK para users não entra de propósito: actor_id pode ser o owner
-- ainda sem linha em users e lote/alerta são histórico válido de
-- usuário removido (mesmo critério de channel_events/votes na 0008).
-- CHECK entra NOT VALID e tenta validar: dado legado fora da faixa
-- não trava o deploy, só fica registrado no NOTICE.

-- admin_alert_states.last_sent_at NULL suprimia alerta para sempre
-- (comparação com NULL nunca vence o cooldown): backfill e NOT NULL.
UPDATE admin_alert_states
SET last_sent_at = COALESCE(created_at, now())
WHERE last_sent_at IS NULL;
ALTER TABLE admin_alert_states ALTER COLUMN last_sent_at SET NOT NULL;

DO $$
DECLARE
    c record;
BEGIN
    FOR c IN
        SELECT * FROM (VALUES
            ('broadcast_batches', 'chk_broadcast_batches_delete_after',
             'delete_after_minutes >= 0 AND delete_after_minutes <= 43200'),
            ('broadcast_batches', 'chk_broadcast_batches_enqueued',
             'enqueued >= 0'),
            ('broadcast_batches', 'chk_broadcast_batches_target',
             'target IN (''single'',''user_ids'',''channel_ids'',''users'',''channels'',''all'','''')'),
            ('admin_alert_configs', 'chk_admin_alert_configs_limiares',
             'limiar_erros >= 1 AND limiar_erros <= 1000 AND limiar_minutos >= 1 AND limiar_minutos <= 10080 AND silencio_minutos >= 0 AND silencio_minutos <= 10080'),
            ('admin_alert_configs', 'chk_admin_alert_configs_horario',
             'resumo_horario ~ ''^[0-9]{2}:[0-9]{2}$'''),
            ('admin_backup_records', 'chk_admin_backup_records_size',
             'size_bytes >= 0'),
            ('auto_delete_posts', 'chk_auto_delete_posts_actor',
             'actor_id >= 0')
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

-- Índices das consultas novas de retenção/auditoria (delete em
-- lotes por faixa de data) e do resumo diário do backup.
CREATE INDEX IF NOT EXISTS idx_channel_events_source_created ON channel_events (source, created_at);
CREATE INDEX IF NOT EXISTS idx_votes_created ON votes (created_at);
CREATE INDEX IF NOT EXISTS idx_auto_delete_status_updated ON auto_delete_posts (status, updated_at);
CREATE INDEX IF NOT EXISTS idx_scheduled_status_updated ON scheduled_posts (status, updated_at);
CREATE INDEX IF NOT EXISTS idx_broadcast_batches_created ON broadcast_batches (created_at);
