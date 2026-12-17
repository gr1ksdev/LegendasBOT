-- 0015 (SQLite): agregado diário persistido (mesma tabela da
-- variante Postgres). Trigram é recurso do Postgres; no SQLite
-- (dev) a busca substring segue sem índice dedicado.
CREATE TABLE IF NOT EXISTS channel_event_daily_summaries (
    day text PRIMARY KEY,
    posts integer NOT NULL DEFAULT 0,
    errors integer NOT NULL DEFAULT 0,
    active_channels integer NOT NULL DEFAULT 0,
    created_at datetime,
    updated_at datetime
);
