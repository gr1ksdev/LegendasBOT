-- 0019 (Postgres): corrige o CHECK de broadcast_batches.enqueued.
--
-- enqueued = -1 é o sentinela documentado de "dispatch ainda em
-- andamento": o lote é criado antes de enfileirar os jobs e só
-- recebe a contagem final (>= 0) ao fim do dispatch; o fechamento
-- do lote espera esse valor. A 0013 criou o CHECK como
-- enqueued >= 0 e passou a barrar a criação de todo lote com
-- exclusão automática (23514 em POST /api/admin/notice).
-- O piso correto é -1: qualquer valor abaixo continua inválido.
ALTER TABLE broadcast_batches
    DROP CONSTRAINT IF EXISTS chk_broadcast_batches_enqueued;
ALTER TABLE broadcast_batches
    ADD CONSTRAINT chk_broadcast_batches_enqueued CHECK (enqueued >= -1);
