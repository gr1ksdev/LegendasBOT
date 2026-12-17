-- 0015 (Postgres): agregado diário persistido + busca textual.
--
-- channel_event_daily_summaries guarda o resumo por dia (posts,
-- erros, canais ativos) que a retenção de channel_events faz
-- rollup antes de apagar: o resumo de 90 dias do backup essencial
-- deixa de depender da retenção dos logs (default 30 dias).
CREATE TABLE IF NOT EXISTS channel_event_daily_summaries (
    day text PRIMARY KEY,
    posts bigint NOT NULL DEFAULT 0,
    errors bigint NOT NULL DEFAULT 0,
    active_channels bigint NOT NULL DEFAULT 0,
    created_at timestamptz,
    updated_at timestamptz
);

-- Busca do Monitoramento é substring (LIKE %q%) em título/erro/
-- metadata: sem índice trigram é seq scan na tabela inteira a
-- cada tecla. pg_trgm pode não estar disponível/permitido em
-- alguns Postgres gerenciados: nesse caso a migração registra
-- NOTICE e segue sem os índices (busca continua funcionando).
DO $$
BEGIN
    CREATE EXTENSION IF NOT EXISTS pg_trgm;
    CREATE INDEX IF NOT EXISTS idx_channel_events_title_trgm
        ON channel_events USING gin (channel_title gin_trgm_ops);
    CREATE INDEX IF NOT EXISTS idx_channel_events_error_trgm
        ON channel_events USING gin (error_message gin_trgm_ops);
    CREATE INDEX IF NOT EXISTS idx_channel_events_metadata_trgm
        ON channel_events USING gin ((metadata::text) gin_trgm_ops);
EXCEPTION WHEN OTHERS THEN
    RAISE NOTICE 'pg_trgm indisponível, busca de channel_events sem índice trigram: %', SQLERRM;
END $$;
