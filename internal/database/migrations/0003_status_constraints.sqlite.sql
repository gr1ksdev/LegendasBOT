-- 0003 (SQLite): mesmos CHECKs de status/enums + NOT NULL óbvios da
-- variante Postgres (Frente B3).
--
-- O SQLite não tem ALTER TABLE ADD CHECK nem SET NOT NULL; a
-- alternativa seria reconstruir cada tabela (risco com FKs e índices).
-- Em dev, triggers BEFORE INSERT/UPDATE impõem a mesma regra para
-- escrita nova sem tocar dado existente — equivalente prático do
-- CHECK NOT VALID do Postgres. Limitação conhecida: trigger não
-- aparece como constraint no schema; produção (Postgres) tem o CHECK
-- de verdade.
--
-- '' é aceito onde o código trata vazio como legado/default.
-- Foreign keys novas não entram (risco de órfãos); ver
-- docs/CONVENCOES.md.

CREATE TRIGGER IF NOT EXISTS trg_scheduled_posts_constraints_insert
BEFORE INSERT ON scheduled_posts
WHEN NEW.status IS NULL
  OR NEW.status NOT IN ('pending','processing','sent','cancelled','paused','failed')
  OR NEW.schedule_type IS NULL
  OR NEW.schedule_type NOT IN ('once','daily','weekly','queue','interval','')
  OR NEW.next_run_at IS NULL
  OR NEW.owner_id IS NULL
  OR NEW.channel_id IS NULL
BEGIN
    SELECT RAISE(ABORT, 'scheduled_posts: status/schedule_type inválido ou coluna obrigatória nula');
END;

CREATE TRIGGER IF NOT EXISTS trg_scheduled_posts_constraints_update
BEFORE UPDATE OF status, schedule_type, next_run_at, owner_id, channel_id ON scheduled_posts
WHEN NEW.status IS NULL
  OR NEW.status NOT IN ('pending','processing','sent','cancelled','paused','failed')
  OR NEW.schedule_type IS NULL
  OR NEW.schedule_type NOT IN ('once','daily','weekly','queue','interval','')
  OR NEW.next_run_at IS NULL
  OR NEW.owner_id IS NULL
  OR NEW.channel_id IS NULL
BEGIN
    SELECT RAISE(ABORT, 'scheduled_posts: status/schedule_type inválido ou coluna obrigatória nula');
END;

CREATE TRIGGER IF NOT EXISTS trg_auto_delete_posts_constraints_insert
BEFORE INSERT ON auto_delete_posts
WHEN NEW.status IS NULL
  OR NEW.status NOT IN ('pending','processing','deleted','failed')
  OR NEW.delete_at IS NULL
  OR NEW.channel_id IS NULL
  OR NEW.message_id IS NULL
BEGIN
    SELECT RAISE(ABORT, 'auto_delete_posts: status inválido ou coluna obrigatória nula');
END;

CREATE TRIGGER IF NOT EXISTS trg_auto_delete_posts_constraints_update
BEFORE UPDATE OF status, delete_at, channel_id, message_id ON auto_delete_posts
WHEN NEW.status IS NULL
  OR NEW.status NOT IN ('pending','processing','deleted','failed')
  OR NEW.delete_at IS NULL
  OR NEW.channel_id IS NULL
  OR NEW.message_id IS NULL
BEGIN
    SELECT RAISE(ABORT, 'auto_delete_posts: status inválido ou coluna obrigatória nula');
END;

CREATE TRIGGER IF NOT EXISTS trg_channel_events_constraints_insert
BEFORE INSERT ON channel_events
WHEN NEW.status IS NOT NULL
 AND NEW.status NOT IN ('success','error','skipped','info','')
BEGIN
    SELECT RAISE(ABORT, 'channel_events: status inválido');
END;

CREATE TRIGGER IF NOT EXISTS trg_channel_events_constraints_update
BEFORE UPDATE OF status ON channel_events
WHEN NEW.status IS NOT NULL
 AND NEW.status NOT IN ('success','error','skipped','info','')
BEGIN
    SELECT RAISE(ABORT, 'channel_events: status inválido');
END;

CREATE TRIGGER IF NOT EXISTS trg_channels_constraints_insert
BEFORE INSERT ON channels
WHEN NEW.owner_id IS NULL
  OR (NEW.native_reaction_mode IS NOT NULL
      AND NEW.native_reaction_mode NOT IN ('fixed','random',''))
  OR (NEW.new_pack_message_position IS NOT NULL
      AND NEW.new_pack_message_position NOT IN ('above','below'))
BEGIN
    SELECT RAISE(ABORT, 'channels: enum inválido ou owner_id nulo');
END;

CREATE TRIGGER IF NOT EXISTS trg_channels_constraints_update
BEFORE UPDATE OF owner_id, native_reaction_mode, new_pack_message_position ON channels
WHEN NEW.owner_id IS NULL
  OR (NEW.native_reaction_mode IS NOT NULL
      AND NEW.native_reaction_mode NOT IN ('fixed','random',''))
  OR (NEW.new_pack_message_position IS NOT NULL
      AND NEW.new_pack_message_position NOT IN ('above','below'))
BEGIN
    SELECT RAISE(ABORT, 'channels: enum inválido ou owner_id nulo');
END;

CREATE TRIGGER IF NOT EXISTS trg_separators_constraints_insert
BEFORE INSERT ON separators
WHEN NEW.type IS NOT NULL
 AND NEW.type NOT IN ('sticker','custom_emoji','')
BEGIN
    SELECT RAISE(ABORT, 'separators: type inválido');
END;

CREATE TRIGGER IF NOT EXISTS trg_separators_constraints_update
BEFORE UPDATE OF type ON separators
WHEN NEW.type IS NOT NULL
 AND NEW.type NOT IN ('sticker','custom_emoji','')
BEGIN
    SELECT RAISE(ABORT, 'separators: type inválido');
END;
