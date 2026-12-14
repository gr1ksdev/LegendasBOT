# Escala horizontal (2+ instâncias)

O bot roda com webhook em produção; o Telegram entrega cada update para
uma instância (atrás de um balanceador) e o dedup por `update_id` no
Redis já protege contra reenvio. Este documento descreve o que foi feito
para 2+ instâncias poderem rodar ao mesmo tempo (Frente D do plano de
melhorias) e os riscos operacionais que continuam existindo.

**Pré-requisitos para 2+ instâncias:** todas apontando para o mesmo
Postgres e o mesmo Redis (com persistência AOF/RDB ligada — sem isso, um
restart do Redis perde filas e locks), mesmo `TELEGRAM_WEBHOOK_SECRET`,
e webhook atrás de balanceador. Em modo polling **não** rode 2
instâncias: o Telegram só entrega updates para um `getUpdates` por vez.

Com 1 instância, o comportamento é o mesmo de antes; tudo abaixo degrada
para o caminho local quando o Redis está fora (fail-open), exceto onde
indicado.

## D1 — Fila do pipeline channelPost durável

Antes: `chan` de 5.000 em memória; restart perdia os posts enfileirados
e cada instância tinha a sua fila. Agora, mesmo padrão da fila de
broadcast (Camada 5):

- Chaves: `channelpost:queue:v1` → `channelpost:processing:v1`
  (BLMOVE) → ack (LREM); retry até 3 tentativas com backoff;
  `channelpost:dead:v1` para o que falhar sempre ou vier inválido.
- Payload é só dado: o update do Telegram + estado do media group.
  Canal e permissões são **recarregados na instância que executa** e o
  pipeline de execução é remontado com o bot local. Mudança de
  configuração do canal entre enqueue e execução vale na execução.
- Teto de 5.000 na fila Redis (aproximado sob concorrência): acima
  disso descarta com métrica `dropped_queue_full`, como antes.
- Redis fora no enqueue: cai para o `chan` em memória de 5.000
  (fallback), e os workers consomem o fallback junto da fila Redis.
- 20 workers por instância, como antes. Com N instâncias são 20×N
  workers disputando a mesma fila — atenção ao rate limit do Telegram.

### Recuperação sem roubar job de outra instância

Diferente do broadcast (que devolve tudo de `processing` no start e
assume instância única), cada job em processamento tem um **claim com
heartbeat** (`channelpost:claims:v1`, renovado a cada ~1min). A
recuperação — no start e a cada 30s — só devolve para a fila jobs cujo
claim expirou há mais de 3min (instância dona morreu). Job com heartbeat
vivo nunca é tocado.

### Semântica: at-least-once

Crash depois do envio e antes do ack, ou retry após falha parcial, pode
duplicar efeito (ex.: separador enviado 2x, reação repetida). É o mesmo
trade-off do broadcast. Jobs que falham 3x vão para a dead-letter e
**ficam lá** (sem TTL nem tela): inspecionar com
`LLEN/LRANGE channelpost:dead:v1` e reenfileirar manualmente se fizer
sentido. Profundidade das filas em `/metrics`
(`channelpost_queue_depth`, `channelpost_dead_letter_total`,
`channelpost_retries_total`, `channelpost_recovered_total`).

## D2 — Lock distribuído por canal

Jobs do mesmo canal eram serializados por mutex local; com 2+
instâncias, dois posts do mesmo canal podiam se atropelar. Agora:

- Mutex local primeiro (reduz contenção), depois lock no Redis
  (`channelpost:lock:<canal>:v1`, SET NX com token, TTL 30s e renovação
  automática; liberação só pelo dono, via Lua).
- Espera máxima de 10min pelo lock de outra instância; estourado o
  prazo, ou com o Redis fora, **fail-open**: processa só com o mutex
  local e conta em `channelpost_lock_fail_open_total`. Justificativa:
  travar o bot porque o Redis caiu é pior que perder a serialização
  entre instâncias por um tempo.
- O espaçamento mínimo de 500ms entre jobs do canal passou a usar
  timestamp compartilhado no Redis (`channelpost:last:<canal>:v1`),
  com fallback local.
- Limitação: é lock de coordenação, sem fencing token. Se um processo
  pausar por mais que o TTL (GC longo, suspensão da VM), outra
  instância pode assumir o canal e a primeira acordar achando que ainda
  é dona. A renovação detecta a perda (`Lost()`), mas a janela existe.

## D3 — Scheduler, auto-delete, backup e limpeza

- **Disparo do scheduler**: já era seguro — claim atômico no banco por
  post (`pending → processing`). Nada mudou no disparo.
- **Disparo do auto-delete**: ganhou o mesmo claim atômico no banco
  (`AutoDeleteRepository.ClaimSingle`, novo status `processing`).
  Claims presos há mais de 5min voltam a `pending` no rebuild.
- **Rebuild das filas Redis no startup** (scheduler e auto-delete): o
  Clear+repopulate é serializado entre instâncias por lock distribuído
  (`scheduler:rebuild:lock:v1`, `auto_delete:rebuild:lock:v1`). Cada
  instância ainda reconstrói (idempotente), só não ao mesmo tempo.
  Redis fora = fail-open, rebuild sem lock como antes.
- **Backup (`/backup`)**: além do guard local, lock distribuído
  (`backup:lock:v1`, renovado durante o backup). Outra instância em
  backup → `ErrBackupInProgress`. Redis fora = fail-open com o guard
  local (dois backups simultâneos desperdiçam recurso, não corrompem).
- **Limpeza horária de `channel_events`**: claim de janela de 55min
  (`channel_events:cleanup:claim:v1`); só uma instância limpa por hora.
  Redis fora = fail-open (limpeza é idempotente).

Limitações conhecidas:

- A recuperação de claims presos do scheduler/auto-delete usa janela de
  5min: um envio que demore mais que isso pode ser reivindicado por
  outra instância no rebuild dela e duplicar. Janela pré-existente no
  scheduler, mantida.
- A fila de **broadcast** (Camada 5) ainda recupera `processing` no
  start sem claim: reiniciar uma instância pode reenfileirar broadcast
  em andamento em outra (duplicado). Fora do escopo desta frente;
  aplicar o mesmo claim com heartbeat da D1 é o próximo passo natural.
- `Wake()` do scheduler/auto-delete é local. Um
agendamento criado na instância A acorda A; B só percebe no próximo
timer dela. Como A processa, não há atraso visível; se A morrer logo
depois de criar, B pega o item vencido quando o timer dela disparar ou
no próximo rebuild.

## D4 — Media groups e newpack

- **Media groups (álbuns)**: acúmulo compartilhado no Redis
  (`mediagroup:<id>:msgs/ctx/processed:v1`, TTL de 2min no acúmulo,
  30min no marcador de processado). Append e flush são atômicos via
  Lua: nenhuma mensagem entra depois que o flush reivindica o grupo e
  só um flush enfileira o job. Um lock por grupo elege a instância que
  espera o debounce (mesma fórmula de antes: 800ms + 200ms/mensagem,
  teto 2s); as demais acompanham e assumem se a eleita morrer. As
  mensagens são ordenadas por ID no flush (podem ter chegado fora de
  ordem em instâncias diferentes).
- **Newpack**: estado "aguardando sticker" no Redis
  (`newpack:waiting:<canal>:v1`, TTL 1h — antes não expirava; na
  prática o sticker vem em segundos), com mapa local como fallback.
  Comando e sticker podem cair em instâncias diferentes.
- Redis fora: media group volta ao acúmulo local com timer e newpack ao
  mapa local — comportamento anterior. Se o Redis cair **no meio** de
  um álbum, parte das mensagens pode ficar no acúmulo compartilhado
  (expira pelo TTL) e parte no local, e o álbum pode ser processado
  incompleto ou em duas partes. É uma janela rara e aceita; sticky
  sessions no balanceador reduziriam a exposição, mas não são
  necessárias com o Redis de pé.

## O que continua local (de propósito)

- `BotLastSeparatorSent` (último separador por canal): coordenação
  local; a proteção principal contra loop é o check de ViaBot/From do
  próprio bot no preflight. Com 2+ instâncias, um separador enviado por
  uma pode gerar channel_post tratado pela outra sem esse registro —
  risco baixo, monitorar se aparecer separador duplicado.
- Cache de permissões do pipeline, rate limit da API, sessões e demais
  `sync.Map` avaliados na Camada 5: caches deriváveis ou estado por
  processo, sem impacto de correção entre instâncias.

## Checklist operacional para subir a 2ª instância

1. Redis compartilhado com AOF/RDB ligado e memória monitorada
   (filas, locks e acúmulos vivem nele).
2. Mesmo Postgres, mesmo secret de webhook, `MODE=webhook` nas duas.
3. Balanceador na frente do webhook; health check por instância.
4. Observar `/metrics`: profundidade das filas, dead-letters,
   `channelpost_lock_fail_open_total` (Redis instável aparece aqui).
5. Deploy: instância nova pode subir com a antiga rodando — a
   recuperação por claim não rouba job em andamento. Na derrubada,
   jobs em processamento voltam para a fila após ~3min sem heartbeat.
