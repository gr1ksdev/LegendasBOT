// Package queue fornece a fila durável do pipeline (Redis Streams com
// consumer group) e o controle de idempotência de updates.
package queue

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// ErrNoGroup indica que o consumer group ainda não existe.
var ErrNoGroup = errors.New("consumer group inexistente")

// Stream é uma fila durável sobre Redis Streams.
type Stream struct {
	client   *redis.Client
	key      string
	group    string
	consumer string
	maxLen   int64
}

// NewStream cria a fila. maxLen limita o tamanho (aprox.); 0 = sem limite.
func NewStream(client *redis.Client, key, group, consumer string, maxLen int64) *Stream {
	return &Stream{client: client, key: key, group: group, consumer: consumer, maxLen: maxLen}
}

// EnsureGroup cria o consumer group (idempotente), lendo desde o início do
// stream caso ele ainda não exista.
func (s *Stream) EnsureGroup(ctx context.Context) error {
	err := s.client.XGroupCreateMkStream(ctx, s.key, s.group, "0").Err()
	if err != nil && !strings.Contains(err.Error(), "BUSYGROUP") {
		return err
	}
	return nil
}

// Publish adiciona um job (bytes) ao stream e devolve o ID gerado.
func (s *Stream) Publish(ctx context.Context, payload []byte) (string, error) {
	args := &redis.XAddArgs{
		Stream: s.key,
		Values: map[string]any{"payload": payload},
	}
	if s.maxLen > 0 {
		args.MaxLen = s.maxLen
		args.Approx = true
	}
	return s.client.XAdd(ctx, args).Result()
}

// Handler processa um job. Deve retornar erro para que a mensagem não seja
// confirmada (fica pendente e pode ser recuperada).
type Handler func(id string, payload []byte) error

// Consume lê até count mensagens novas, processa e confirma cada uma que
// terminar sem erro. Bloqueia até block quando não há mensagens (0 = volta
// imediatamente).
func (s *Stream) Consume(ctx context.Context, count int64, block time.Duration, fn Handler) (int, error) {
	streams, err := s.client.XReadGroup(ctx, &redis.XReadGroupArgs{
		Group:    s.group,
		Consumer: s.consumer,
		Streams:  []string{s.key, ">"},
		Count:    count,
		Block:    block,
	}).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return 0, nil
		}
		return 0, err
	}

	processed := 0
	for _, stream := range streams {
		for _, msg := range stream.Messages {
			if err := s.handle(ctx, msg, fn); err != nil {
				return processed, err
			}
			processed++
		}
	}
	return processed, nil
}

// ClaimPending recupera mensagens pendentes de consumidores inativos há mais
// de minIdle (ex.: processo que caiu no meio do processamento).
func (s *Stream) ClaimPending(ctx context.Context, minIdle time.Duration, count int64, fn Handler) (int, error) {
	msgs, _, err := s.client.XAutoClaim(ctx, &redis.XAutoClaimArgs{
		Stream:   s.key,
		Group:    s.group,
		Consumer: s.consumer,
		MinIdle:  minIdle,
		Start:    "0-0",
		Count:    count,
	}).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return 0, nil
		}
		return 0, err
	}

	processed := 0
	for _, msg := range msgs {
		if err := s.handle(ctx, msg, fn); err != nil {
			return processed, err
		}
		processed++
	}
	return processed, nil
}

func (s *Stream) handle(ctx context.Context, msg redis.XMessage, fn Handler) error {
	raw, ok := msg.Values["payload"]
	if !ok {
		return s.client.XAck(ctx, s.key, s.group, msg.ID).Err()
	}

	payload, ok := raw.(string)
	if !ok {
		return errors.New("payload do job não é string")
	}

	if err := fn(msg.ID, []byte(payload)); err != nil {
		return err
	}
	return s.client.XAck(ctx, s.key, s.group, msg.ID).Err()
}

// Pending conta as mensagens pendentes (não confirmadas) do grupo.
func (s *Stream) Pending(ctx context.Context) (int64, error) {
	res, err := s.client.XPending(ctx, s.key, s.group).Result()
	if err != nil {
		return 0, err
	}
	return res.Count, nil
}
