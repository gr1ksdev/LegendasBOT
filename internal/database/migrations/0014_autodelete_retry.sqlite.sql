-- 0014 (SQLite): mesma mudança da variante Postgres. Sem
-- ADD COLUMN IF NOT EXISTS: em banco novo a baseline já criou a
-- coluna (model atual) e o runner ignora "duplicate column name".
ALTER TABLE auto_delete_posts ADD COLUMN retry_count integer NOT NULL DEFAULT 0;
