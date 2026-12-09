# Estágio 1: build do dashboard
FROM node:24-alpine3.23 AS frontend
WORKDIR /app/dashboard

COPY dashboard/package*.json ./
RUN npm ci

COPY dashboard/ ./
RUN npm run build

# Estágio 2: build do servidor Go
FROM golang:1.26-alpine AS builder
WORKDIR /app

RUN apk add --no-cache git

COPY go.mod go.sum ./
RUN go mod download

COPY . .
COPY --from=frontend /app/dashboard/dist ./dashboard/dist

RUN CGO_ENABLED=0 go build -trimpath -o /out/bot ./cmd/bot

# Estágio 3: imagem final
FROM alpine:3.23
WORKDIR /app

RUN apk add --no-cache ca-certificates && \
    addgroup -S app && adduser -S app -G app

COPY --from=builder /out/bot ./bot
COPY --from=builder /app/dashboard/dist ./dashboard/dist

USER app

EXPOSE 7000

HEALTHCHECK --interval=30s --timeout=5s --retries=3 \
  CMD wget -qO- http://127.0.0.1:7000/healthz || exit 1

CMD ["./bot"]
