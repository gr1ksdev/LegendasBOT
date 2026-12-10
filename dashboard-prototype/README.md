# LegendasBOT — Protótipo de Dashboards (somente teste)

Protótipo **isolado** da aplicação real (`v3/`). Nenhuma chamada de API:
todos os dados são fictícios (`src/data/mock.ts`) e as edições ficam só em memória.

## Dashboards

- `#/admin` — painel do administrador (visão geral, usuários, canais, configurações, broadcast)
- `#/channels` — canais do usuário (lista + busca)
- `#/channel/:channelId` — studio do canal (legenda, botões, permissões e preview)

## Rodar

```bash
npm install
npm run dev      # http://localhost:5174
npm run build    # valida o build de produção
npm run typecheck
```
