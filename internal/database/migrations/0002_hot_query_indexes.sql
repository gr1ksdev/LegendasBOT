-- 0002: índices compostos das queries quentes (Frente A3).
-- SQL portável SQLite/Postgres. CREATE INDEX dentro da transação da
-- migração: em Postgres isso trava escrita na tabela durante a criação
-- (tabelas pequenas hoje; se crescerem, migração futura pode usar
-- CREATE INDEX CONCURRENTLY fora de transação).
--
-- Conferido contra os índices que o AutoMigrate já cria pelas tags dos
-- models (não duplicar):
--   channels(owner_id), buttons(owner_channel_id),
--   buttons(position_x, position_y), custom_captions(code, owner_channel_id),
--   scheduled_posts(next_run_at, status), scheduled_posts(owner_id),
--   scheduled_posts(channel_id), scheduled_posts(queue_group_id),
--   auto_delete_posts(channel_id, delete_at, status).
-- Os compostos abaixo começam pela coluna de igualdade da query real,
-- que os índices existentes não cobrem como prefixo.

-- Canais por dono ordenados por atualização
-- (ChannelRepository: WHERE owner_id = ? ORDER BY updated_at).
CREATE INDEX IF NOT EXISTS idx_channels_owner_updated
    ON channels (owner_id, updated_at);

-- Botões do canal na ordem do layout
-- (WHERE owner_channel_id = ? ORDER BY position_y, position_x;
--  o idx_button_pos existente é (position_x, position_y), sem o canal).
CREATE INDEX IF NOT EXISTS idx_buttons_channel_pos
    ON buttons (owner_channel_id, position_y, position_x);

-- Legendas customizadas por canal
-- (WHERE owner_channel_id = ?; o idx_hashtag_lookup começa por code,
--  que não serve de prefixo para listar por canal).
CREATE INDEX IF NOT EXISTS idx_custom_captions_channel
    ON custom_captions (owner_channel_id, created_at);

-- Botões da legenda customizada na ordem do layout
-- (WHERE owner_caption_id = ? ORDER BY position_y, position_x).
CREATE INDEX IF NOT EXISTS idx_custom_caption_buttons_pos
    ON custom_caption_buttons (owner_caption_id, position_y, position_x);

-- Agendamentos vencidos (scheduler)
-- (WHERE status = 'pending' AND next_run_at <= ? ORDER BY next_run_at;
--  o idx_schedule_next_run existente é (next_run_at, status)).
CREATE INDEX IF NOT EXISTS idx_scheduled_due
    ON scheduled_posts (status, next_run_at);

-- Agendamentos do dono por status
-- (WHERE owner_id = ? AND status IN ('pending','paused')
--  ORDER BY next_run_at).
CREATE INDEX IF NOT EXISTS idx_scheduled_owner_status_next
    ON scheduled_posts (owner_id, status, next_run_at);

-- Auto-delete vencidos
-- (WHERE status = 'pending' AND delete_at <= ? ORDER BY delete_at;
--  o idx_autodel_due existente começa por channel_id).
CREATE INDEX IF NOT EXISTS idx_autodel_due_status
    ON auto_delete_posts (status, delete_at);
