-- 0008 (Postgres): CHECK do enum restante + FKs onde não há órfão.
-- Os demais enums já entraram na 0003. FK só é criada se a varredura
-- de órfãos voltar zerada; com órfão, pula com NOTICE (não apaga dado
-- nem trava o deploy) — corrigir e criar manualmente depois.
-- channel_events/votes ficam sem FK de propósito: log/voto de canal
-- ou usuário removido é histórico válido.
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'chk_custom_emojis_file_type') THEN
        ALTER TABLE custom_emojis ADD CONSTRAINT chk_custom_emojis_file_type
            CHECK (file_type IS NULL OR file_type IN ('.webp','.webm','.tgs','')) NOT VALID;
    END IF;
    BEGIN
        ALTER TABLE custom_emojis VALIDATE CONSTRAINT chk_custom_emojis_file_type;
    EXCEPTION WHEN OTHERS THEN
        RAISE NOTICE 'chk_custom_emojis_file_type ficou NOT VALID: %', SQLERRM;
    END;
END $$;

DO $$
DECLARE
    c record;
    orphans bigint;
BEGIN
    FOR c IN
        SELECT * FROM (VALUES
            ('channels', 'owner_id', 'users', 'user_id', 'fk_channels_owner', 'NO ACTION'),
            ('scheduled_posts', 'channel_id', 'channels', 'id', 'fk_scheduled_posts_channel', 'CASCADE'),
            ('scheduled_posts', 'owner_id', 'users', 'user_id', 'fk_scheduled_posts_owner', 'NO ACTION'),
            ('auto_delete_posts', 'channel_id', 'channels', 'id', 'fk_auto_delete_posts_channel', 'CASCADE'),
            ('buttons', 'owner_channel_id', 'channels', 'id', 'fk_buttons_channel', 'CASCADE'),
            ('custom_captions', 'owner_channel_id', 'channels', 'id', 'fk_custom_captions_channel', 'CASCADE'),
            ('custom_caption_buttons', 'owner_caption_id', 'custom_captions', 'caption_id', 'fk_custom_caption_buttons_caption', 'CASCADE'),
            ('default_captions', 'owner_channel_id', 'channels', 'id', 'fk_default_captions_channel', 'CASCADE'),
            ('separators', 'owner_channel_id', 'channels', 'id', 'fk_separators_channel', 'CASCADE'),
            ('message_permissions', 'owner_caption_id', 'default_captions', 'caption_id', 'fk_message_permissions_caption', 'CASCADE'),
            ('buttons_permissions', 'owner_caption_id', 'default_captions', 'caption_id', 'fk_buttons_permissions_caption', 'CASCADE'),
            ('user_caption_templates', 'user_id', 'users', 'user_id', 'fk_user_caption_templates_user', 'CASCADE'),
            ('user_caption_template_buttons', 'owner_template_id', 'user_caption_templates', 'id', 'fk_user_caption_template_buttons_template', 'CASCADE'),
            ('user_post_templates', 'owner_id', 'users', 'user_id', 'fk_user_post_templates_owner', 'CASCADE'),
            ('user_emoji_accesses', 'user_id', 'users', 'user_id', 'fk_user_emoji_accesses_user', 'CASCADE'),
            ('user_emoji_accesses', 'emoji_id', 'custom_emojis', 'emoji_id', 'fk_user_emoji_accesses_emoji', 'CASCADE')
        ) AS t(tbl, col, ref_tbl, ref_col, name, on_delete)
    LOOP
        IF EXISTS (SELECT 1 FROM pg_constraint WHERE conname = c.name) THEN
            CONTINUE;
        END IF;
        EXECUTE format(
            'SELECT count(*) FROM %I x WHERE x.%I IS NOT NULL AND NOT EXISTS (SELECT 1 FROM %I r WHERE r.%I = x.%I)',
            c.tbl, c.col, c.ref_tbl, c.ref_col, c.col) INTO orphans;
        IF orphans > 0 THEN
            RAISE NOTICE 'FK % pulada: % órfão(s) em %.%', c.name, orphans, c.tbl, c.col;
            CONTINUE;
        END IF;
        EXECUTE format(
            'ALTER TABLE %I ADD CONSTRAINT %I FOREIGN KEY (%I) REFERENCES %I(%I) ON DELETE %s NOT VALID',
            c.tbl, c.name, c.col, c.ref_tbl, c.ref_col, c.on_delete);
        BEGIN
            EXECUTE format('ALTER TABLE %I VALIDATE CONSTRAINT %I', c.tbl, c.name);
        EXCEPTION WHEN OTHERS THEN
            RAISE NOTICE 'FK % ficou NOT VALID: %', c.name, SQLERRM;
        END;
    END LOOP;
END $$;
