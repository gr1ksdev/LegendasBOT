-- 0003 (Postgres): CHECKs de status/enums + NOT NULL óbvios (Frente B3).
--
-- Segurança com dados existentes:
--   * CHECK entra como NOT VALID (não varre a tabela, já vale para
--     escrita nova) e a validação é tentada em seguida; se houver
--     linha legada fora do enum, a constraint fica NOT VALID e a
--     migração NÃO falha nem altera dado — corrigir a linha e rodar
--     ALTER TABLE ... VALIDATE CONSTRAINT manualmente depois.
--   * NOT NULL só é aplicado se não existir nenhum NULL na coluna.
--   * '' é aceito onde o código trata vazio como legado/default
--     (schedule_type, channel_events.status, native_reaction_mode,
--     separators.type). Apertar isso é migração futura, com limpeza.
--
-- Foreign keys novas NÃO entram aqui: scheduled_posts.channel_id,
-- auto_delete_posts.channel_id, channel_events.channel_id/owner_id,
-- votes e user_emoji_access podem ter órfãos (canal/usuário removido
-- não apaga essas linhas hoje). FK só depois de auditar órfãos em
-- produção; ver docs/CONVENCOES.md.

DO $$
DECLARE
    c record;
BEGIN
    FOR c IN
        SELECT * FROM (VALUES
            ('scheduled_posts',  'chk_scheduled_posts_status',
             'status IN (''pending'',''processing'',''sent'',''cancelled'',''paused'',''failed'')'),
            ('scheduled_posts',  'chk_scheduled_posts_schedule_type',
             'schedule_type IN (''once'',''daily'',''weekly'',''queue'',''interval'','''')'),
            ('auto_delete_posts','chk_auto_delete_posts_status',
             'status IN (''pending'',''processing'',''deleted'',''failed'')'),
            ('channel_events',   'chk_channel_events_status',
             'status IS NULL OR status IN (''success'',''error'',''skipped'',''info'','''')'),
            ('channels',         'chk_channels_native_reaction_mode',
             'native_reaction_mode IS NULL OR native_reaction_mode IN (''fixed'',''random'','''')'),
            ('channels',         'chk_channels_newpack_position',
             'new_pack_message_position IS NULL OR new_pack_message_position IN (''above'',''below'')'),
            ('separators',       'chk_separators_type',
             'type IS NULL OR type IN (''sticker'',''custom_emoji'','''')')
        ) AS t(tbl, name, expr)
    LOOP
        IF NOT EXISTS (
            SELECT 1 FROM pg_constraint WHERE conname = c.name
        ) THEN
            EXECUTE format(
                'ALTER TABLE %I ADD CONSTRAINT %I CHECK (%s) NOT VALID',
                c.tbl, c.name, c.expr
            );
        END IF;
        BEGIN
            EXECUTE format(
                'ALTER TABLE %I VALIDATE CONSTRAINT %I', c.tbl, c.name
            );
        EXCEPTION WHEN OTHERS THEN
            RAISE NOTICE 'constraint % ficou NOT VALID (dado legado fora do enum): %',
                c.name, SQLERRM;
        END;
    END LOOP;
END $$;

DO $$
DECLARE
    c record;
    has_null boolean;
BEGIN
    FOR c IN
        SELECT * FROM (VALUES
            ('scheduled_posts',   'status'),
            ('scheduled_posts',   'schedule_type'),
            ('scheduled_posts',   'next_run_at'),
            ('scheduled_posts',   'owner_id'),
            ('scheduled_posts',   'channel_id'),
            ('auto_delete_posts', 'status'),
            ('auto_delete_posts', 'delete_at'),
            ('auto_delete_posts', 'channel_id'),
            ('auto_delete_posts', 'message_id'),
            ('channels',          'owner_id')
        ) AS t(tbl, col)
    LOOP
        EXECUTE format(
            'SELECT EXISTS (SELECT 1 FROM %I WHERE %I IS NULL)', c.tbl, c.col
        ) INTO has_null;
        IF NOT has_null THEN
            EXECUTE format(
                'ALTER TABLE %I ALTER COLUMN %I SET NOT NULL', c.tbl, c.col
            );
        ELSE
            RAISE NOTICE 'NOT NULL adiado em %.% (existe NULL legado)', c.tbl, c.col;
        END IF;
    END LOOP;
END $$;
