-- 0007 (Postgres): colunas de JSON de verdade viram jsonb.
-- Pré-requisito: 0006 saneou JSON inválido/vazio. Só entram colunas
-- cujo conteúdo é JSON (verificado no código); reactions/style são
-- emojis/enum e template_data é criptografado — ficam texto.
-- O model GORM continua string: pgx lê jsonb como texto JSON.
DO $$
DECLARE
    c record;
    coltype text;
BEGIN
    FOR c IN
        SELECT * FROM (VALUES
            ('scheduled_posts', 'post_data'),
            ('scheduled_posts', 'schedule_days'),
            ('channel_events',  'metadata'),
            ('default_captions','entities'),
            ('separators',      'emoji_entities_json'),
            ('server_configs',  'fixed_post_builder_payload')
        ) AS t(tbl, col)
    LOOP
        SELECT data_type INTO coltype FROM information_schema.columns
         WHERE table_name = c.tbl AND column_name = c.col;
        IF coltype IS NOT NULL AND coltype <> 'jsonb' THEN
            EXECUTE format(
                'ALTER TABLE %I ALTER COLUMN %I TYPE jsonb USING %I::jsonb',
                c.tbl, c.col, c.col);
        END IF;
    END LOOP;
END $$;
