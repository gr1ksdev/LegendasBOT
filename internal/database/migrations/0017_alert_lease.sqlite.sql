-- 0017 (SQLite): mesma mudança da variante Postgres. Sem
-- ADD COLUMN IF NOT EXISTS: em banco novo a baseline já criou a
-- coluna (model atual) e o runner ignora "duplicate column name".
ALTER TABLE admin_alert_states ADD COLUMN lease_until datetime;
