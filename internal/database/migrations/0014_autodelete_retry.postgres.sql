-- 0014 (Postgres): retry do auto-delete.
--
-- auto_delete_posts ganha retry_count: falha transitória (rede,
-- 429 com retry_after) reagenda a exclusão com backoff em vez de
-- marcar failed terminal na primeira tentativa (auditoria A4).
ALTER TABLE auto_delete_posts ADD COLUMN IF NOT EXISTS retry_count bigint NOT NULL DEFAULT 0;
