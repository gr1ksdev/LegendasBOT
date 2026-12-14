# Convenções do LegendasBOT

Guia prático baseado no código atual (branch `dev`). Regra geral que
vale para tudo: **não mudar comportamento visível nem formato JSON da
API** sem versionar — o dashboard consome o que existe, inclusive os
legados citados no fim.

## Nomenclatura

- **Go**: `PascalCase` exportado, `camelCase` interno, siglas como no
  resto do projeto (`ID`, `URL`, `JWT`). Arquivos em `snake_case.go`
  nos pacotes novos; os antigos em `camelCase.go`
  (`captionController.go`) ficam como estão — renomear arquivo sem
  ganho só gera ruído de diff.
- **Banco**: tabelas e colunas em `snake_case` plural
  (`scheduled_posts.next_run_at`), que é o padrão do GORM a partir dos
  models. Índice novo: `idx_<tabela>_<colunas>`; constraint:
  `chk_<tabela>_<coluna>`; trigger (SQLite): `trg_<tabela>_...`.
- **JSON da API**: `camelCase` (`ownerChannelId`, `nextRunAt`).
  Exceções legadas que o dashboard já consome (`created_at`,
  `first_name`, `maintence`) **não se renomeiam** — ver "Legados".
- **IDs do Telegram são `int64`** e o nome diz de quem é:
  `userID`/`OwnerID` (usuário), `channelID`/`OwnerChannelID` (canal),
  `chatID` (chat da conversa), `messageID` é `int` (ID de mensagem).
  Nunca um `id int64` solto atravessando camadas sem dizer de quem é.
  IDs internos gerados (legenda, botão, agendamento, template) são
  `string` (UUID/texto) com nome próprio: `captionID`, `buttonID`.

## Estrutura de pacotes e fronteiras

```
cmd/FreddyBot/          entrypoint
internal/
  api/                  HTTP: auth, controllers (+adminController), dto,
                        handlers, middleware, routes, routedef, types
  cache/                Redis (estado, filas, dedup)
  container/            composition root (AppContainer)
  core/services/        regra de negócio
  core/types/           tipos de entrada/saída do core (sem HTTP)
  database/models/      models GORM
  database/repositories/ acesso a dados (um arquivo por agregado)
  database/migrations/  migrações versionadas (ver abaixo)
  telegram/             loader + registry; handlers/{callbacks,commands,events};
                        events/channelPost (pipeline do canal)
  middleware/           middlewares do Telegram
  metrics/  utils/
pkg/                    config, errors, logger, miniapp, parser, crypto
dashboard/              React/Vite (src/api por recurso, components, hooks)
```

Fronteiras travadas por teste (`internal/core/boundary_test.go`):
**core não importa api nem telegram; telegram não importa api.**
Tipo que os dois lados precisam vai para `core/types` (a API re-exporta
com alias em `api/types` quando precisa) ou para `pkg/`.

Dependência entra por struct `Deps` do próprio pacote, só com os
campos usados, montada por `NewDeps(container)` no composition root
(loader/routes). Handler/controller **não** recebe o `AppContainer`
inteiro. Service recebe repository/cache pelo construtor
(`NewCaptionService(channelRepo, buttonRepo, cache)`).

## Contexto, erro e log

- Toda chamada que atravessa camada leva `context.Context` como
  primeiro parâmetro: controller usa `ctx.Request.Context()`, handler
  do Telegram usa o ctx do update, trabalho desacoplado usa
  `context.WithoutCancel` + `WithTimeout` (nunca
  `context.Background()` solto no meio do fluxo).
- Erro de negócio é `pkg/errors.AppError` com código HTTP:
  `errors.BadRequest("...")`, `errors.Internal(err)`, sentinelas
  `ErrNotFound` etc. Service devolve `AppError`; controller só faz
  `ctx.Error(err)` e o `ErrorHandler` da API formata a resposta
  (`{success:false, message}`). Não montar JSON de erro na mão.
- Repository devolve o erro do GORM como veio; quem traduz para
  `AppError` é o service.
- Log pelo `pkg/logger` (`Bot`, `API`, `DB`, `Error` e variantes
  `...Ctx` que carregam request_id/update_id). Mensagem em português,
  com os IDs relevantes (`Canal: %d`). Sem `fmt.Println`/`log.Printf`
  novos.

## Banco e migrações

SQLite em dev, Postgres em produção, GORM nos dois. Schema muda
**só por migração versionada** em `internal/database/migrations/`:

- `0001_baseline` é a única em Go: AutoMigrate sobre a lista congelada
  de models = schema atual. Banco existente registra a baseline na
  primeira subida e nunca reaplica; depois disso o AutoMigrate não
  roda mais. **Model novo/campo novo não cria nada em produção
  sozinho** — precisa da migração SQL junto.
- Da `0002` em diante: arquivo `NNNN_nome.sql` (portável) ou par
  `NNNN_nome.sqlite.sql` + `NNNN_nome.postgres.sql` quando o SQL
  diverge. Embutidos com `go:embed`, aplicados em ordem, cada um numa
  transação com o registro em `schema_migrations`. Migração aplicada
  nunca se edita: corrige-se com a próxima numerada.
- Migração tem que ser segura com dado existente: `IF NOT EXISTS`,
  CHECK como `NOT VALID` + tentativa de `VALIDATE` no Postgres (dado
  legado fora do enum não quebra a subida nem é alterado), `NOT NULL`
  só onde não há NULL. No SQLite, que não tem `ADD CHECK`, a mesma
  regra entra como trigger `BEFORE INSERT/UPDATE` (limitação
  conhecida e documentada no arquivo da migração).
- As migrações manuais legadas (`runManualMigrations` em
  `database.go`, ids `2026_01_01_*`) ficam como estão; migração nova
  não entra lá.
- Índice novo só com a query quente na mão, conferindo os que as tags
  dos models já criam (a `0002` lista os existentes). Composto começa
  pela coluna de igualdade da query (`status, next_run_at`, não o
  contrário).
- **Foreign key nova só sem risco de órfão.** Hoje NÃO têm FK (e não
  ganham sem auditar órfãos em produção antes):
  `scheduled_posts.channel_id/owner_id`,
  `auto_delete_posts.channel_id`, `channel_events.channel_id/owner_id`,
  `votes.*`, `user_emoji_access.*` — canal/usuário removido não apaga
  essas linhas. As FKs que existem vêm das associações dos models
  (botões/legendas/separador → canal, com `OnDelete:CASCADE`).

## Registro declarativo (handlers e rotas)

- **Telegram**: cada pacote de handler tem `register.go` com
  `Registrations(container, session) []registry.Registration`. O
  loader só junta, valida e registra ordenado por `Order`.
  **A ordem de matching é o `Order`** (primeiro predicate que casa
  vence; folga de 10 entre vizinhos). Handler novo: escolher o
  `Order` entre os vizinhos certos e atualizar
  `loader_registry_test.go`, que trava a sequência inteira.
  Escopo (`ScopeAdmin`, `ScopeAddChannel`, ...) é o grupo do
  telegohandler: grupo entra na fila de matching na posição do
  primeiro handler dele, então escopo novo também é decisão de ordem.
  Predicate de sessão (depende de cache) nasce no loader e entra por
  `registry.SessionPredicates`.
  Parte arriscada que ficou de fora de propósito: middlewares globais
  e os predicates de sessão continuam no loader (são transversais,
  não de um pacote), e o `/info` segue em grupo admin separado
  (`ScopeAdminInfo`) para não mudar de posição.
- **API**: cada pacote de controllers tem `routes.go` com
  `Routes(...) []routedef.Route`; `internal/api/routes` itera e
  aplica o middleware de cada `Scope` (raiz/pública/protegida/canal/
  admin) na primeira rota do escopo — o Gin só aplica `Use()` às
  rotas registradas depois, então **a ordem da lista importa**
  (públicas → protegidas → canal → admin). Rota nova entra no bloco
  do escopo dela, no `openapi.yaml` e no dashboard; o teste de
  contrato (`openapi_contract_test.go`) trava rota × spec.

## Testes

- `go test ./...`, `go vet ./...`, `go build ./...` e `gofmt` verdes
  antes de entregar; `npm run build` se mexeu no dashboard.
- Banco em teste: SQLite em memória
  (`file:<nome>?mode=memory&cache=shared`), como nos testes de
  repositories/migrations. Migração nova ganha caso em
  `migrations_test.go` (banco novo, reaplicação idempotente e banco
  pré-existente simulado quando a migração toca dado).
- Regra de negócio nova no service ganha teste unitário; rota nova
  cai no teste de contrato; handler novo cai no teste de ordem.
  Mapper de DTO tem teste de JSON (`api/dto/mapper_test.go`) — campo
  renomeado sem querer quebra lá, não em produção.

## Checklist de feature nova

1. **Model** em `database/models` (+ **migração SQL numerada** se a
   tabela/coluna é nova — sem isso produção não tem a coluna).
2. **Repository** em `database/repositories`, métodos com `ctx`,
   query quente conferida contra índice existente.
3. **Service** em `core/services` com a regra; tipos de entrada/saída
   em `core/types`; erro como `AppError`.
4. **DTO/mapper** em `api/dto` se a API expõe — JSON igual ao
   combinado, sem vazar model cru.
5. **Controller** fino (bind → service → resposta/`ctx.Error`),
   dependências na struct `Deps` do pacote.
6. **Rota** no `routes.go` do pacote de controllers, no bloco do
   escopo certo.
7. **OpenAPI** (`internal/api/openapi.yaml`) — o teste de contrato
   cobra.
8. **Dashboard**: cliente em `dashboard/src/api/<recurso>.ts`, tipo em
   `types.ts`, tela no padrão visual existente.
9. **Telegram** (se tiver): handler no pacote certo +
   `register.go` com `Order` entre os vizinhos + teste de ordem
   atualizado. Callback data com prefixo próprio (`pb-`, `config:`)
   que não colida com prefixo existente.
10. **Textos** ao usuário em português, no tom dos existentes;
    comando novo também entra no `/help` (e `/admin` se for admin).
11. Testes da camada tocada + suíte completa verde.

## Legados que não se "consertam" de passagem

- `maintence` (grafia), JSON snake_case antigo (`created_at`,
  `first_name`, `is_admin`), `DisconectChannel`,
  `TransferAcessHandlerTelego`: renomear quebra dashboard/cliente ou
  gera diff gigante sem ganho. Só com versionamento de API ou
  refatoração dedicada e combinada.
- Models ainda têm tag `json:` e aparecem em core/telegram/api
  (entidade de domínio completa é frente futura); DTO novo não deve
  aumentar esse acoplamento.
