-- 0009 (Postgres): DEFAULT nas colunas jsonb da 0007, defesa em
-- profundidade para escrita que omite a coluna. A garantia principal
-- é o hook BeforeSave nos models (string vazia explícita não usa
-- DEFAULT). Idempotente: SET DEFAULT repetido é no-op semântico.
DO $$
DECLARE
    c record;
BEGIN
    FOR c IN
        SELECT * FROM (VALUES
            ('scheduled_posts', 'post_data', '{}'),
            ('scheduled_posts', 'schedule_days', '[]'),
            ('channel_events',  'metadata', '{}'),
            ('default_captions','entities', '[]'),
            ('separators',      'emoji_entities_json', '[]'),
            ('server_configs',  'fixed_post_builder_payload', '{}')
        ) AS t(tbl, col, def)
    LOOP
        IF EXISTS (SELECT 1 FROM information_schema.columns
                    WHERE table_name = c.tbl AND column_name = c.col) THEN
            EXECUTE format(
                'ALTER TABLE %I ALTER COLUMN %I SET DEFAULT %L::jsonb',
                c.tbl, c.col, c.def);
        END IF;
    END LOOP;
END $$;
