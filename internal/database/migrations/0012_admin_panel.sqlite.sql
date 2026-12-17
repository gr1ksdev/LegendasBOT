-- 0012 (SQLite): mesma mudança da variante Postgres. Sem
-- ADD COLUMN IF NOT EXISTS: em banco novo a baseline já criou as
-- colunas de auto_delete_posts (model atual) e o runner ignora
-- "duplicate column name".
ALTER TABLE auto_delete_posts ADD COLUMN broadcast_id text NOT NULL DEFAULT '';
ALTER TABLE auto_delete_posts ADD COLUMN actor_id integer NOT NULL DEFAULT 0;
CREATE INDEX IF NOT EXISTS idx_autodel_broadcast ON auto_delete_posts (broadcast_id);

CREATE TABLE IF NOT EXISTS broadcast_batches (
    id text PRIMARY KEY,
    actor_id integer NOT NULL DEFAULT 0,
    target text NOT NULL DEFAULT '',
    delete_after_minutes integer NOT NULL DEFAULT 0,
    enqueued integer NOT NULL DEFAULT 0,
    auto_delete_recorded_at datetime,
    created_at datetime,
    updated_at datetime
);
CREATE INDEX IF NOT EXISTS idx_broadcast_batches_actor ON broadcast_batches (actor_id);

CREATE TABLE IF NOT EXISTS admin_alert_configs (
    id integer PRIMARY KEY,
    enabled_erros_seguidos numeric NOT NULL DEFAULT 1,
    enabled_bot_removido numeric NOT NULL DEFAULT 1,
    enabled_dead_letter numeric NOT NULL DEFAULT 1,
    enabled_canal_parado numeric NOT NULL DEFAULT 1,
    enabled_broadcast_falhas numeric NOT NULL DEFAULT 1,
    limiar_erros integer NOT NULL DEFAULT 5,
    limiar_minutos integer NOT NULL DEFAULT 30,
    silencio_minutos integer NOT NULL DEFAULT 360,
    resumo_diario numeric NOT NULL DEFAULT 1,
    resumo_horario text NOT NULL DEFAULT '08:00',
    created_at datetime,
    updated_at datetime
);

CREATE TABLE IF NOT EXISTS admin_alert_states (
    key text PRIMARY KEY,
    last_sent_at datetime,
    created_at datetime,
    updated_at datetime
);
CREATE INDEX IF NOT EXISTS idx_admin_alert_states_last_sent ON admin_alert_states (last_sent_at);

CREATE TABLE IF NOT EXISTS admin_backup_records (
    id integer PRIMARY KEY AUTOINCREMENT,
    filename text NOT NULL DEFAULT '',
    size_bytes integer NOT NULL DEFAULT 0,
    created_at datetime
);
CREATE INDEX IF NOT EXISTS idx_admin_backup_records_created ON admin_backup_records (created_at);
