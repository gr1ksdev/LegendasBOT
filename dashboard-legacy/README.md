# Dashboard anterior (backup)

Esta pasta é a dashboard do LegendasBOT **antes do redesign** baseado no app
de nutrição (dez/2026): lista de canais, abas do canal (geral, legendas,
botões, agendamentos, permissões) e dashboard admin, do jeito que estava na
branch `dev` no commit da foto/nome do Telegram.

Ela **não é compilada nem servida** pelo backend — o build (Dockerfile e
`internal/api`) usa só `dashboard/`. Fica aqui como referência e plano B
enquanto a nova dashboard é construída passo a passo.

## Como voltar

1. Apague o conteúdo de `dashboard/` (menos `node_modules/` e `dist/`, se
   existirem).
2. Copie tudo desta pasta para `dashboard/` (menos este README).
3. Rode `npm ci && npm run build` em `dashboard/` e suba o bot como sempre.

Nenhuma rota de API mudou no redesign, então a dashboard antiga volta a
funcionar contra o mesmo backend.
