-- 0011: a tira de Reações/Vote vira posicionável na grade de
-- botões. reaction_position passa a ser a linha da grade ANTES da
-- qual a tira entra (0 = topo, entre linhas, depois da última),
-- em vez de uma linha reservada sem botões.
--
-- Saneamento: no comportamento antigo, posição colidindo com uma
-- linha de botões (ex.: default 0 com botões na linha 0) mandava o
-- vote para DEPOIS de todas as linhas. Para esses canais não
-- mudarem de comportamento com a nova leitura, a posição colidida
-- vira "depois da última linha de botões". Posições em linha livre
-- já significam o mesmo nas duas leituras e ficam como estão.
UPDATE channels
SET reaction_position = (
    SELECT COALESCE(MAX(position_y), -1) + 1
    FROM buttons
    WHERE buttons.owner_channel_id = channels.id
)
WHERE EXISTS (
    SELECT 1
    FROM buttons
    WHERE buttons.owner_channel_id = channels.id
      AND buttons.position_y = channels.reaction_position
);

-- Posição negativa não tem significado na grade: volta para o
-- topo (0), que era o clamp do montador de teclado antigo.
UPDATE channels SET reaction_position = 0 WHERE reaction_position < 0;
