-- 0007 (SQLite): equivalente do jsonb — triggers json_valid nas
-- colunas de JSON de verdade (mesma lista da variante Postgres).
-- Vazio/nulo continua aceito em escrita nova (legado); JSON presente
-- precisa ser válido. Pré-requisito: 0006 saneou o existente.
CREATE TRIGGER IF NOT EXISTS trg_json_scheduled_posts_post_data_insert
BEFORE INSERT ON scheduled_posts
WHEN NEW.post_data IS NOT NULL AND NEW.post_data <> '' AND NOT json_valid(NEW.post_data)
BEGIN SELECT RAISE(ABORT, 'scheduled_posts.post_data: JSON inválido'); END;
CREATE TRIGGER IF NOT EXISTS trg_json_scheduled_posts_post_data_update
BEFORE UPDATE OF post_data ON scheduled_posts
WHEN NEW.post_data IS NOT NULL AND NEW.post_data <> '' AND NOT json_valid(NEW.post_data)
BEGIN SELECT RAISE(ABORT, 'scheduled_posts.post_data: JSON inválido'); END;
CREATE TRIGGER IF NOT EXISTS trg_json_scheduled_posts_schedule_days_insert
BEFORE INSERT ON scheduled_posts
WHEN NEW.schedule_days IS NOT NULL AND NEW.schedule_days <> '' AND NOT json_valid(NEW.schedule_days)
BEGIN SELECT RAISE(ABORT, 'scheduled_posts.schedule_days: JSON inválido'); END;
CREATE TRIGGER IF NOT EXISTS trg_json_scheduled_posts_schedule_days_update
BEFORE UPDATE OF schedule_days ON scheduled_posts
WHEN NEW.schedule_days IS NOT NULL AND NEW.schedule_days <> '' AND NOT json_valid(NEW.schedule_days)
BEGIN SELECT RAISE(ABORT, 'scheduled_posts.schedule_days: JSON inválido'); END;
CREATE TRIGGER IF NOT EXISTS trg_json_channel_events_metadata_insert
BEFORE INSERT ON channel_events
WHEN NEW.metadata IS NOT NULL AND NEW.metadata <> '' AND NOT json_valid(NEW.metadata)
BEGIN SELECT RAISE(ABORT, 'channel_events.metadata: JSON inválido'); END;
CREATE TRIGGER IF NOT EXISTS trg_json_channel_events_metadata_update
BEFORE UPDATE OF metadata ON channel_events
WHEN NEW.metadata IS NOT NULL AND NEW.metadata <> '' AND NOT json_valid(NEW.metadata)
BEGIN SELECT RAISE(ABORT, 'channel_events.metadata: JSON inválido'); END;
CREATE TRIGGER IF NOT EXISTS trg_json_default_captions_entities_insert
BEFORE INSERT ON default_captions
WHEN NEW.entities IS NOT NULL AND NEW.entities <> '' AND NOT json_valid(NEW.entities)
BEGIN SELECT RAISE(ABORT, 'default_captions.entities: JSON inválido'); END;
CREATE TRIGGER IF NOT EXISTS trg_json_default_captions_entities_update
BEFORE UPDATE OF entities ON default_captions
WHEN NEW.entities IS NOT NULL AND NEW.entities <> '' AND NOT json_valid(NEW.entities)
BEGIN SELECT RAISE(ABORT, 'default_captions.entities: JSON inválido'); END;
CREATE TRIGGER IF NOT EXISTS trg_json_separators_emoji_entities_insert
BEFORE INSERT ON separators
WHEN NEW.emoji_entities_json IS NOT NULL AND NEW.emoji_entities_json <> '' AND NOT json_valid(NEW.emoji_entities_json)
BEGIN SELECT RAISE(ABORT, 'separators.emoji_entities_json: JSON inválido'); END;
CREATE TRIGGER IF NOT EXISTS trg_json_separators_emoji_entities_update
BEFORE UPDATE OF emoji_entities_json ON separators
WHEN NEW.emoji_entities_json IS NOT NULL AND NEW.emoji_entities_json <> '' AND NOT json_valid(NEW.emoji_entities_json)
BEGIN SELECT RAISE(ABORT, 'separators.emoji_entities_json: JSON inválido'); END;
CREATE TRIGGER IF NOT EXISTS trg_json_server_configs_payload_insert
BEFORE INSERT ON server_configs
WHEN NEW.fixed_post_builder_payload IS NOT NULL AND NEW.fixed_post_builder_payload <> '' AND NOT json_valid(NEW.fixed_post_builder_payload)
BEGIN SELECT RAISE(ABORT, 'server_configs.fixed_post_builder_payload: JSON inválido'); END;
CREATE TRIGGER IF NOT EXISTS trg_json_server_configs_payload_update
BEFORE UPDATE OF fixed_post_builder_payload ON server_configs
WHEN NEW.fixed_post_builder_payload IS NOT NULL AND NEW.fixed_post_builder_payload <> '' AND NOT json_valid(NEW.fixed_post_builder_payload)
BEGIN SELECT RAISE(ABORT, 'server_configs.fixed_post_builder_payload: JSON inválido'); END;
