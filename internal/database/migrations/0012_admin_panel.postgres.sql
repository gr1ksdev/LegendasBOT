-- 0012 (Postgres): Painel Admin — broadcast com exclusão automática,
-- alertas ao owner e backup essencial.
--
-- auto_delete_posts ganha o vínculo com o broadcast que gerou a
-- exclusão (broadcast_id) e quem disparou (actor_id); o worker de
-- auto-delete existente executa a exclusão e, ao fechar o lote,
-- registra o evento admin_audit/broadcast_auto_delete.
ALTER TABLE auto_delete_posts ADD COLUMN IF NOT EXISTS broadcast_id text NOT NULL DEFAULT '';
ALTER TABLE auto_delete_posts ADD COLUMN IF NOT EXISTS actor_id bigint NOT NULL DEFAULT 0;
CREATE INDEX IF NOT EXISTS idx_autodel_broadcast ON auto_delete_posts (broadcast_id);

-- Um broadcast do painel com deleteAfterMinutes > 0. enqueued é
-- quantos jobs entraram na fila; auto_delete_recorded_at é o claim
-- atômico do evento agregado de exclusão (só uma instância registra).
CREATE TABLE IF NOT EXISTS broadcast_batches (
    id text PRIMARY KEY,
    actor_id bigint NOT NULL DEFAULT 0,
    target text NOT NULL DEFAULT '',
    delete_after_minutes bigint NOT NULL DEFAULT 0,
    enqueued bigint NOT NULL DEFAULT 0,
    auto_delete_recorded_at timestamptz,
    created_at timestamptz,
    updated_at timestamptz
);
CREATE INDEX IF NOT EXISTS idx_broadcast_batches_actor ON broadcast_batches (actor_id);

-- Configuração singleton (id=1) dos alertas ao privado do owner.
CREATE TABLE IF NOT EXISTS admin_alert_configs (
    id bigint PRIMARY KEY,
    enabled_erros_seguidos boolean NOT NULL DEFAULT true,
    enabled_bot_removido boolean NOT NULL DEFAULT true,
    enabled_dead_letter boolean NOT NULL DEFAULT true,
    enabled_canal_parado boolean NOT NULL DEFAULT true,
    enabled_broadcast_falhas boolean NOT NULL DEFAULT true,
    limiar_erros bigint NOT NULL DEFAULT 5,
    limiar_minutos bigint NOT NULL DEFAULT 30,
    silencio_minutos bigint NOT NULL DEFAULT 360,
    resumo_diario boolean NOT NULL DEFAULT true,
    resumo_horario text NOT NULL DEFAULT '08:00',
    created_at timestamptz,
    updated_at timestamptz
);

-- Dedup/cooldown persistente dos alertas (tipo:canal, tipo:global,
-- resumo:AAAA-MM-DD): último envio por chave.
CREATE TABLE IF NOT EXISTS admin_alert_states (
    key text PRIMARY KEY,
    last_sent_at timestamptz,
    created_at timestamptz,
    updated_at timestamptz
);
CREATE INDEX IF NOT EXISTS idx_admin_alert_states_last_sent ON admin_alert_states (last_sent_at);

-- Registro dos backups essenciais gerados pelo painel (status lê o
-- mais recente; o pacote não fica no banco).
CREATE TABLE IF NOT EXISTS admin_backup_records (
    id bigserial PRIMARY KEY,
    filename text NOT NULL DEFAULT '',
    size_bytes bigint NOT NULL DEFAULT 0,
    created_at timestamptz
);
CREATE INDEX IF NOT EXISTS idx_admin_backup_records_created ON admin_backup_records (created_at);
