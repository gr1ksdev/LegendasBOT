-- 0010 (Postgres): nome completo e foto de perfil do Telegram,
-- sincronizados a cada login (photo_url do InitData validado).
ALTER TABLE users ADD COLUMN IF NOT EXISTS last_name text NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN IF NOT EXISTS photo_url text NOT NULL DEFAULT '';
