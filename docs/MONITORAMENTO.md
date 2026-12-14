# Monitoramento (Prometheus + Grafana) — opcional

Stack separada do bot: **o bot não depende dela para funcionar**.
Sem subir o compose de monitoramento, nada muda — `/metrics` continua
existindo e protegido. Arquivos versionados:

- `docker-compose.monitoring.yml` — Prometheus, Alertmanager, Grafana
  (portas só em `127.0.0.1`: 9090/9093/3000; retenção 30d/2GB).
- `monitoring/prometheus/prometheus.yml` — scrape de `/metrics` a cada 30s.
- `monitoring/prometheus/alerts.yml` — regras (fila cheia/idade,
  dead-letter > 0, erro HTTP/Telegram, scheduler parado, backup velho).
- `monitoring/grafana/dashboards/legendasbot.json` — dashboard
  provisionado automaticamente (20 painéis).
- `monitoring/alertmanager/alertmanager.yml` — receiver nulo por
  padrão: alertas visíveis na UI, sem notificação até configurar um
  canal real (webhook/e-mail) nesse arquivo.

## Como subir

1. Gere o token de scrape e coloque no `.env` do bot (mín. 16 chars):

   ```
   METRICS_SCRAPE_TOKEN=<openssl rand -hex 32>
   ```

   Reinicie o bot. Sem essa variável, `/metrics` aceita só JWT
   admin/owner (comportamento anterior); com ela, o Prometheus usa o
   token dedicado (`Authorization: Bearer <token>` ou header
   `X-Metrics-Token`) sem precisar de sessão de usuário. O JWT
   admin/owner continua funcionando nos dois casos.

2. Copie o mesmo valor para o arquivo que o Prometheus lê
   (gitignored, nunca commitar):

   ```
   cp monitoring/prometheus/metrics_token.txt.example monitoring/prometheus/metrics_token.txt
   # edite e cole o token (sem quebra de linha extra no meio)
   ```

3. Suba a stack (defina a senha do Grafana):

   ```
   GRAFANA_ADMIN_PASSWORD=<senha> docker compose -f docker-compose.monitoring.yml up -d
   ```

   Grafana em `http://127.0.0.1:3000` (usuário `admin`), Prometheus em
   `http://127.0.0.1:9090`, Alertmanager em `http://127.0.0.1:9093`.

4. Confira em Prometheus → Status → Targets: `legendasbot` deve estar
   `UP`. O target padrão é `host.docker.internal:7000` (bot rodando
   no host). Se o bot rodar em container, ajuste o target em
   `monitoring/prometheus/prometheus.yml` para `<serviço>:7000` e
   conecte as redes dos dois composes. Se a porta do bot não for
   7000 (`APP_PORT`), ajuste também.

## Alertas

Limiares em `monitoring/prometheus/alerts.yml` — ajuste à operação:
idade de fila > 10min, dead-letter > 0 por 10min, 5xx > 5%,
429/400 sustentados, heartbeat de scheduler/auto-delete > 3min,
agendamento vencido > 10min, backup > 7 dias (backup é manual via
`/backup`; sem rotina de backup, desative `LegendasBotBackupOld`).

Semântica importante: **série ausente ≠ zero**. Se o Redis cair, as
séries de profundidade/idade das filas somem e
`queue_scrape_success{system}` vai a 0 — fila vazia de verdade
reporta profundidade 0 com `queue_scrape_success=1`.

## Logs

- `LOG_LEVEL=debug|info|warn|error` (default `info`).
- `LOG_FORMAT=text|json` (default `text`; JSON é uma linha por evento
  com `ts/level/module/msg` e `req`/`upd` quando há correlação).
- `LOG_COLOR=auto|always|never` (default `auto`: cor só em terminal
  fora de produção — em `APP_ENV=prod` o texto sai sem ANSI).

## Métricas (resumo)

HTTP (método normalizado em lista fechada), filas broadcast/
channelPost (profundidade, idade do job mais antigo, retry,
dead-letter, scrape success), Bot API (chamadas/erros por método e
classe 429/403/400/other/network, com `blocked` separando bloqueio
permanente), scheduler/auto-delete (execuções, falhas, atraso,
heartbeat, pendentes por status, vencido mais antigo), banco (pool,
operações/duração/erros por tipo), Redis (pool, comandos/duração/
erros, ping), cache hit/miss por camada, processo (goroutines,
heap, GC, uptime), backup (execuções, duração, tamanho, idade do
último sucesso), negócio (posts por fonte, handlers por nome do
registro, usuários/canais, eventos de canal) e auth/webhook (falhas
por motivo). Nenhuma label carrega ID de usuário/canal/chat.
