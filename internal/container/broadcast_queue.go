package container

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/metrics"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/redis/go-redis/v9"
)

// Chaves da fila durável de broadcast (Camada 5).
const (
	BroadcastQueueKey      = "broadcast:queue:v1"
	BroadcastProcessingKey = "broadcast:processing:v1"
	BroadcastDeadKey       = "broadcast:dead:v1"

	broadcastMaxAttempts = 3
	broadcastRateLimit   = 35 * time.Millisecond
)

// BroadcastSender envia um job (extraído para permitir teste sem Telegram).
type BroadcastSender func(ctx context.Context, job BroadcastJob) error

// BroadcastQueue é a fila de broadcast: Redis como caminho principal
// (durável, com ack/retry/dead-letter) e chan em memória como fallback
// quando o Redis está indisponível — broadcast não para porque o Redis caiu.
type BroadcastQueue struct {
	clientFn  func() *redis.Client
	fallback  chan BroadcastJob
	rateLimit time.Duration
	backoff   func(attempts int) time.Duration
}

func NewBroadcastQueue() *BroadcastQueue {
	return &BroadcastQueue{
		clientFn:  cache.GetRedisClient,
		fallback:  make(chan BroadcastJob, 10000),
		rateLimit: broadcastRateLimit,
		backoff:   func(attempts int) time.Duration { return time.Duration(attempts) * 500 * time.Millisecond },
	}
}

func newBroadcastQueueWithClient(client *redis.Client) *BroadcastQueue {
	q := NewBroadcastQueue()
	q.clientFn = func() *redis.Client { return client }
	q.rateLimit = 0
	q.backoff = func(int) time.Duration { return 0 }
	return q
}

func (q *BroadcastQueue) client() *redis.Client {
	if q.clientFn == nil {
		return nil
	}
	return q.clientFn()
}

// Enqueue coloca o job na fila Redis; sem Redis (ou com erro), cai pro
// chan em memória e loga o fallback.
func (q *BroadcastQueue) Enqueue(ctx context.Context, job BroadcastJob) error {
	if client := q.client(); client != nil {
		raw, err := json.Marshal(job)
		if err == nil {
			if err := client.RPush(ctx, BroadcastQueueKey, raw).Err(); err == nil {
				metrics.Inc("broadcast_enqueue_total", "Jobs de broadcast enfileirados por backend.", metrics.Labels{"backend": "redis"})
				return nil
			} else {
				logger.Warn("APP", "Broadcast: Redis falhou no enqueue (%v), usando fila em memória", err)
			}
		} else {
			logger.Warn("APP", "Broadcast: erro ao serializar job (%v), usando fila em memória", err)
		}
	} else {
		logger.Warn("APP", "Broadcast: Redis indisponível, usando fila em memória")
	}
	select {
	case q.fallback <- job:
		metrics.Inc("broadcast_enqueue_total", "Jobs de broadcast enfileirados por backend.", metrics.Labels{"backend": "fallback"})
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Depths devolve a profundidade atual das filas para o scrape de
// /metrics: listas Redis (queue/processing/dead) e o chan de fallback.
// Sem Redis, as listas Redis reportam 0.
func (q *BroadcastQueue) Depths(ctx context.Context) map[string]int64 {
	depths := map[string]int64{
		"queue":      0,
		"processing": 0,
		"dead":       0,
		"fallback":   int64(len(q.fallback)),
	}
	if client := q.client(); client != nil {
		for name, key := range map[string]string{
			"queue":      BroadcastQueueKey,
			"processing": BroadcastProcessingKey,
			"dead":       BroadcastDeadKey,
		} {
			if n, err := client.LLen(ctx, key).Result(); err == nil {
				depths[name] = n
			}
		}
	}
	return depths
}

// Start recupera jobs presos em processamento (crash anterior) e sobe os workers.
func (q *BroadcastQueue) Start(ctx context.Context, workers int, sender BroadcastSender) {
	q.recoverProcessing(ctx)
	for i := 0; i < workers; i++ {
		go q.worker(ctx, sender)
	}
}

// recoverProcessing devolve pra fila o que ficou na lista de processamento.
func (q *BroadcastQueue) recoverProcessing(ctx context.Context) {
	client := q.client()
	if client == nil {
		return
	}
	recovered := 0
	for {
		// RIGHT -> LEFT preserva a ordem original ao mover todos.
		_, err := client.LMove(ctx, BroadcastProcessingKey, BroadcastQueueKey, "RIGHT", "LEFT").Result()
		if errors.Is(err, redis.Nil) {
			break
		}
		if err != nil {
			logger.Warn("APP", "Broadcast: erro ao recuperar jobs em processamento: %v", err)
			break
		}
		recovered++
	}
	if recovered > 0 {
		logger.Bot("Broadcast: %d job(s) recuperados da lista de processamento", recovered)
	}
}

func (q *BroadcastQueue) worker(ctx context.Context, sender BroadcastSender) {
	for ctx.Err() == nil {
		client := q.client()
		if client == nil {
			select {
			case <-ctx.Done():
				return
			case job := <-q.fallback:
				q.processFallbackJob(ctx, job, sender)
			}
			continue
		}

		raw, err := client.BLMove(ctx, BroadcastQueueKey, BroadcastProcessingKey, "LEFT", "RIGHT", time.Second).Result()
		switch {
		case err == nil:
			q.processRedisJob(ctx, client, raw, sender)
			// Não deixar job do fallback esperando atrás da fila Redis.
			select {
			case job := <-q.fallback:
				q.processFallbackJob(ctx, job, sender)
			default:
			}
		case errors.Is(err, redis.Nil):
			q.waitFallback(ctx, sender, 100*time.Millisecond)
		case ctx.Err() != nil:
			return
		default:
			logger.Warn("APP", "Broadcast: erro no BLMOVE (%v), consumindo fallback", err)
			q.waitFallback(ctx, sender, time.Second)
		}
	}
}

func (q *BroadcastQueue) waitFallback(ctx context.Context, sender BroadcastSender, d time.Duration) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	case job := <-q.fallback:
		q.processFallbackJob(ctx, job, sender)
	}
}

func (q *BroadcastQueue) processRedisJob(ctx context.Context, client *redis.Client, raw string, sender BroadcastSender) {
	var job BroadcastJob
	if err := json.Unmarshal([]byte(raw), &job); err != nil {
		logger.Error("APP", "Broadcast: job inválido na fila, movendo pra dead-letter: %v", err)
		_ = client.LRem(ctx, BroadcastProcessingKey, 1, raw).Err()
		_ = client.RPush(ctx, BroadcastDeadKey, raw).Err()
		metrics.Inc("broadcast_dead_letter_total", "Jobs de broadcast movidos para dead-letter.", nil)
		return
	}

	if err := q.send(ctx, job, sender); err != nil {
		logger.Error("APP", "Erro ao enviar para %d: %v", job.ChatID, err)
		q.handleFailure(ctx, client, raw, job)
		return
	}
	// Ack: sai da lista de processamento.
	if err := client.LRem(ctx, BroadcastProcessingKey, 1, raw).Err(); err != nil {
		logger.Warn("APP", "Broadcast: erro no ack do job %d (pode reenviar após restart): %v", job.ChatID, err)
	}
	q.sleepRateLimit(ctx)
}

func (q *BroadcastQueue) processFallbackJob(ctx context.Context, job BroadcastJob, sender BroadcastSender) {
	if err := q.send(ctx, job, sender); err != nil {
		logger.Error("APP", "Erro ao enviar para %d: %v", job.ChatID, err)
		q.handleFailure(ctx, q.client(), "", job)
		return
	}
	q.sleepRateLimit(ctx)
}

func (q *BroadcastQueue) send(ctx context.Context, job BroadcastJob, sender BroadcastSender) error {
	sendCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	err := sender(sendCtx, job)
	result := "sent"
	if err != nil {
		result = "failed"
	}
	metrics.Inc("broadcast_send_attempts_total", "Tentativas de envio de broadcast por resultado.", metrics.Labels{"result": result})
	return err
}

// handleFailure incrementa Attempts; reenfileira com backoff se ainda há
// tentativas, senão move pra dead-letter. raw é o payload em processamento
// (vazio quando o job veio do fallback em memória).
func (q *BroadcastQueue) handleFailure(ctx context.Context, client *redis.Client, raw string, job BroadcastJob) {
	job.Attempts++
	if client != nil && raw != "" {
		_ = client.LRem(ctx, BroadcastProcessingKey, 1, raw).Err()
	}

	if job.Attempts >= broadcastMaxAttempts {
		metrics.Inc("broadcast_dead_letter_total", "Jobs de broadcast movidos para dead-letter.", nil)
		logger.Error("APP", "Broadcast: job para %d falhou %d vezes, movendo pra dead-letter", job.ChatID, job.Attempts)
		if client != nil {
			if payload, err := json.Marshal(job); err == nil {
				if err := client.RPush(ctx, BroadcastDeadKey, payload).Err(); err != nil {
					logger.Error("APP", "Broadcast: erro ao gravar dead-letter: %v", err)
				}
				return
			}
		}
		logger.Error("APP", "Broadcast: sem Redis, job para %d descartado após %d tentativas", job.ChatID, job.Attempts)
		return
	}

	if d := q.backoff(job.Attempts); d > 0 {
		timer := time.NewTimer(d)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}

	metrics.Inc("broadcast_retries_total", "Jobs de broadcast reenfileirados apos falha.", nil)
	if client != nil {
		if payload, err := json.Marshal(job); err == nil {
			if err := client.RPush(ctx, BroadcastQueueKey, payload).Err(); err == nil {
				return
			} else {
				logger.Warn("APP", "Broadcast: erro ao reenfileirar (%v), usando memória", err)
			}
		}
	}
	select {
	case q.fallback <- job:
	case <-ctx.Done():
	}
}

func (q *BroadcastQueue) sleepRateLimit(ctx context.Context) {
	if q.rateLimit <= 0 {
		return
	}
	timer := time.NewTimer(q.rateLimit)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}
