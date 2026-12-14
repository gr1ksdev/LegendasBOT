# 🤖 FreddyBot - V2 Motor

> **CONFIDENTIAL & PROPRIETARY**
> This repository contains proprietary code. Unauthorized access, distribution, or copying is strictly prohibited.

> **⚠️ STATUS: MANUTENÇÃO**
> A v2 está congelada em produção (tag `v2.0.0`). Apenas correções de bug e segurança são aceitas.
> Novas funcionalidades são desenvolvidas na v3.

FreddyBot é um motor avançado de automação para Telegram, focado em gerenciamento de canais, processamento de legendas e construção de postagens interativas (Post Builder).

---

## 🚀 Funcionalidades Principais

- **V2 Pipeline Engine**: Processamento modular de posts (Sticker Separator, Dynamic Links, Global Captions).
- **Post Builder**: Interface interativa para criação de conteúdos com mídias e botões.
- **Dual-Layer Cache**: Implementação de cache em L1 (RAM) e L2 (Redis) para alta performance.
- **Multi-Database**: Suporte nativo a SQLite (desenvolvimento) e PostgreSQL (produção).
- **Admin Dashboard**: Painel centralizado para controle global de configurações e usuários.

---

## 🛠️ Instalação e Deploy

### 1. Configuração do Ambiente
Clone o repositório e configure as variáveis de ambiente necessárias:

```bash
cp .env-example .env
```

Edite o arquivo `.env`. Obrigatórias:
- `TELEGRAM_BOT_TOKEN`: Token gerado pelo @BotFather.
- `OWNER_ID`: Seu ID no Telegram (dono/admin principal).
- `SECRET_KEY`: Chave de assinatura JWT/criptografia (mín. 32 caracteres, ex.: `openssl rand -hex 32`).

Em produção (`APP_ENV=prod`), também são obrigatórias:
- `DATABASE_URL`: DSN do PostgreSQL. Em `dev`, é omitida e o SQLite (`database.db`) é automático.
- `APP_URL`: URL pública do app (botões do dashboard). Em `dev`, default `http://localhost:7000`.

Opcionais (com default no código): `MODE=polling|webhook` (default `polling`; em `webhook`, a URL registrada é `APP_URL/webhook` e o secret do webhook é auto-gerado por boot), `REDIS_HOST`, `APP_PORT`, `CORS_ALLOW_ORIGINS` e o bloco `R2_*` do backup `/backup`.

Aliases legados aceitos com warning: `DATABASE_FILE` (DSN/path) e `WEBAPP_URL`.

### 2. Execução via Docker (Testes/Local)
Para ambientes que suportam Docker, utilize o compose para subir as dependências rapidamente:
```bash
docker-compose up -d
```

### 3. Build e Execução Manual
```bash
go mod tidy
go build -o freddybot ./cmd/FreddyBot/main.go
./freddybot
```

---

## 📂 Estrutura de Diretórios

- `cmd/FreddyBot`: Ponto de entrada da aplicação Go.
- `internal/api`: Servidor REST e lógica do Admin Dashboard.
- `internal/core`: Serviços de domínio e lógica de negócio.
- `internal/telegram`: Handlers, middlewares e motor de eventos do bot.
- `pkg/`: Pacotes utilitários de configuração e logging.
- `dashboard/`: Código-fonte do Dashboard (React/Vite).

---

## 📜 Licença

© 2026 FreddyBot Development Team. Todos os direitos reservados.
Código de uso estritamente privado e confidencial.
