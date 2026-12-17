# Backup e restore

Dois formatos, dois papéis:

| Formato | O que é | Para quê |
|---|---|---|
| **Essencial** (JSON, v2) | Usuários, canais, botões, legendas, permissões, templates, agendamentos pendentes/pausados, auto-deletes pendentes, votos, lotes de broadcast, acessos de emoji, config, auditoria, resumo diário e retrato das dead-letters. Sem eventos brutos de `channel_events` e sem bytes de emoji (baixa de novo). Tem **checksum SHA-256** no pacote. | Restore leve (ex.: importar num Postgres novo/Aiven sem estourar), ensaio rápido. |
| **Full** (`pg_dump` custom) | Dump do Postgres inteiro, exceto dados de `channel_events`. | Disaster recovery do banco. |

## Backup automático

Com o R2 configurado, o **backup diário** roda sozinho
(`BACKUP_DAILY_ENABLED`, default ligado com R2;
`BACKUP_DAILY_TIME=03:00` America/Sao_Paulo;
`BACKUP_DAILY_KIND=essencial|full|both`, default `both`).
Manual continua existindo: `/backup` no Telegram (full) e o botão
do Painel Admin (essencial). URL assinada de download expira em no
máximo **1h** (`BACKUP_URL_EXPIRATION`, default 15m).

Falha no backup diário **libera o claim do dia e tenta de novo**
no mesmo dia (backoff 15min/1h/3h, só a parte que faltou —
essencial ou full); com várias instâncias, outra pode assumir o
retry. O pacote essencial é montado **em memória** (não é
streaming): pico estimado de ~3x o tamanho final do JSON, com
teto de 256MiB serializados e guard de um-por-vez entre
instâncias (lock no Redis). Acima do teto ele falha com erro
claro — para bases desse tamanho, use o full (`pg_dump` em
arquivo). O resumo diário de 90 dias do pacote vem do agregado
persistido (`channel_event_daily_summaries`, rollup feito pela
retenção antes de apagar os eventos), então não depende da
retenção configurada dos logs.

## Ensaio de restore do essencial (fazer antes de precisar)

1. Baixe o pacote mais recente do R2 (prefixo `essencial/`).
2. Dry-run (verifica checksum e resume, não importa nada):

   ```sh
   go run ./tools/backup-restore -in legendasbot-essencial-AAAA-MM-DD_HH-MM-SS.json
   ```

3. Importe num banco **novo e vazio** (SQLite local para ensaio
   rápido, ou um Postgres descartável):

   ```sh
   go run ./tools/backup-restore -in pacote.json -dsn "file:ensaio.db" -confirm
   # ou
   go run ./tools/backup-restore -in pacote.json \
     -dsn "postgres://user:pass@host:5432/legendasbot_ensaio?sslmode=require" -confirm
   ```

   O importador roda as migrations no destino, recusa banco que já
   tem usuários, importa em ordem de FK numa transação e volta
   agendamento/auto-delete `processing` para `pending`.
4. Suba uma instância de ensaio apontando para esse banco
   (`APP_ENV=dev` + `DATABASE_FILE=ensaio.db` no SQLite, ou
   `DATABASE_URL` do Postgres de ensaio), confira login no painel,
   um canal com legenda/botões, agendamentos e templates.
5. Registre a data do ensaio. Repita a cada mudança de schema
   relevante (migration nova) ou pelo menos 1x/mês.

> **Último ensaio executado: 2026-12-17** — round-trip completo
> num Postgres 17.5 descartável local: pacote essencial v2 gerado
> de banco semeado (2 usuários, 1 canal, legenda, agendamento
> `processing`, auto-delete, voto e resumo diário persistido),
> checksum conferido no dry-run, importação no Postgres novo com
> migrations aplicadas (incl. índices trigram da 0015), contagens
> conferidas no destino, agendamento voltando para `pending` e
> resumo diário restaurado em `channel_event_daily_summaries`.
> O ensaio do full (`pg_dump`/`pg_restore`) não rodou nesse
> ambiente por falta dos binários cliente; rode-o na máquina de
> deploy, onde o cliente existe.

> Pacote **v1** (antes do checksum e das tabelas novas) também
> importa: permissões/agendamentos/votos simplesmente não vêm.

## Restore do full (pg_dump)

```sh
# Baixe o .dmp do R2 e confira o SHA-256 que o /backup reportou.
pg_restore --list legendasbot-AAAA-MM-DD_HH-MM-SS.dmp | head

# Banco novo e vazio, mesma major version ou mais nova que a origem:
createdb legendasbot_restore
pg_restore --no-owner --no-privileges \
  --dbname="postgres://user:pass@host:5432/legendasbot_restore?sslmode=require" \
  legendasbot-AAAA-MM-DD_HH-MM-SS.dmp
```

Atenção:

- O `pg_dump`/`pg_restore` da máquina precisa ser **>= versão do
  servidor** de origem; cliente velho recusa o dump. A imagem
  Docker fixa a base Alpine — ao trocá-la, confira a versão do
  `postgresql-client`.
- `channel_events` volta só com o schema (dados excluídos de
  propósito): logs antigos não retornam, a auditoria admin volta
  pelo pacote essencial.
- Depois do restore, suba o bot em ensaio contra esse banco antes
  de trocar a `DATABASE_URL` de produção. Nunca restaure por cima
  do banco em uso.

## Checklist pós-restore

- [ ] Login no painel e lista de canais conferem
- [ ] Legenda/botões/permissões de um canal conhecido
- [ ] Agendamentos pendentes presentes (e nenhum duplicado)
- [ ] Templates `!codigo` e rascunhos abrem (chave de templates:
      `TEMPLATE_ENCRYPTION_KEY`/`SECRET_KEY` precisam ser as mesmas
      da origem, senão rascunho cifrado não abre)
- [ ] `/metrics` sem erro de scrape e backup diário reagendado
