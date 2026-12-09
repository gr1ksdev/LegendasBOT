package queue

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// Idempotency evita processar o mesmo update duas vezes (webhook reenviado,
// retry do Telegram, múltiplas instâncias).
type Idempotency struct {
	client *redis.Client
	prefix string
	ttl    time.Duration
}

// NewIdempotency cria o controle. TTL define por quanto tempo uma chave
// processada é lembrada.
func NewIdempotency(client *redis.Client, prefix string, ttl time.Duration) *Idempotency {
	if ttl <= 0 {
		ttl = time.Hour
	}
	return &Idempotency{client: client, prefix: prefix, ttl: ttl}
}

func (i *Idempotency) key(k string) string {
	return fmt.Sprintf("%s%s", i.prefix, k)
}

// Acquire marca a chave como em processamento (SET NX). Retorna false se ela
// já foi vista.
func (i *Idempotency) Acquire(ctx context.Context, k string) (bool, error) {
	return i.client.SetNX(ctx, i.key(k), "1", i.ttl).Result()
}

// Release remove a marca, permitindo reprocessar após falha.
func (i *Idempotency) Release(ctx context.Context, k string) error {
	return i.client.Del(ctx, i.key(k)).Err()
}

// Seen informa se a chave já existe.
func (i *Idempotency) Seen(ctx context.Context, k string) (bool, error) {
	n, err := i.client.Exists(ctx, i.key(k)).Result()
	return n > 0, err
}
