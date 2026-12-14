-- 0010 (SQLite): mesma mudança da variante Postgres. Sem
-- ADD COLUMN IF NOT EXISTS: em banco novo a baseline já criou as
-- colunas e o runner ignora "duplicate column name" (ver 0004).
ALTER TABLE users ADD COLUMN last_name text NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN photo_url text NOT NULL DEFAULT '';
