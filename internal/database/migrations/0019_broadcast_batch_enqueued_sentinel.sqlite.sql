-- 0019 (SQLite): sem ação. A 0013 não criou CHECK em
-- broadcast_batches no SQLite (exigiria rebuild de tabela), então
-- o sentinela enqueued = -1 (dispatch em andamento) nunca foi
-- barrado aqui. A correção é só da variante Postgres; este
-- arquivo mantém a paridade de versões entre dialetos.
SELECT 1;
