package container

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func setupBroadcastTest(t *testing.T) (*redis.Client, *BroadcastQueue) {
	t.Helper()
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis: %v", err)
	}
	t.Cleanup(mr.Close)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	return client, newBroadcastQueueWithClient(client)
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timeout esperando: %s", what)
}

func TestBroadcastEnqueueWorkerAck(t *testing.T) {
	client, q := setupBroadcastTest(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var sent atomic.Int64
	q.Start(ctx, 2, func(_ context.Context, job BroadcastJob) error {
		if job.ChatID == 42 && job.Text == "oi" {
			sent.Add(1)
		}
		return nil
	})

	if err := q.Enqueue(ctx, BroadcastJob{ChatID: 42, Text: "oi"}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}

	waitFor(t, "job enviado e ack limpo", func() bool {
		processing, _ := client.LLen(ctx, BroadcastProcessingKey).Result()
		queue, _ := client.LLen(ctx, BroadcastQueueKey).Result()
		return sent.Load() == 1 && processing == 0 && queue == 0
	})
}

func TestBroadcastRetryThenDeadLetter(t *testing.T) {
	client, q := setupBroadcastTest(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var attempts atomic.Int64
	q.Start(ctx, 1, func(_ context.Context, _ BroadcastJob) error {
		attempts.Add(1)
		return errors.New("telegram fora do ar")
	})

	if err := q.Enqueue(ctx, BroadcastJob{ChatID: 7, Text: "falha"}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}

	waitFor(t, "job na dead-letter", func() bool {
		dead, _ := client.LLen(ctx, BroadcastDeadKey).Result()
		return dead == 1
	})
	if got := attempts.Load(); got != broadcastMaxAttempts {
		t.Fatalf("tentativas = %d, want %d", got, broadcastMaxAttempts)
	}
	raw, err := client.LIndex(ctx, BroadcastDeadKey, 0).Result()
	if err != nil {
		t.Fatalf("lindex dead: %v", err)
	}
	var job BroadcastJob
	if err := json.Unmarshal([]byte(raw), &job); err != nil {
		t.Fatalf("dead job json: %v", err)
	}
	if job.Attempts != broadcastMaxAttempts || job.ChatID != 7 {
		t.Fatalf("dead job = %+v", job)
	}
	if n, _ := client.LLen(ctx, BroadcastProcessingKey).Result(); n != 0 {
		t.Fatalf("processing = %d, want 0", n)
	}
}

func TestBroadcastRecoverProcessingOnStart(t *testing.T) {
	client, q := setupBroadcastTest(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Simula crash anterior: job preso na lista de processamento.
	raw, _ := json.Marshal(BroadcastJob{ChatID: 99, Text: "recuperado", Attempts: 1})
	if err := client.RPush(ctx, BroadcastProcessingKey, raw).Err(); err != nil {
		t.Fatalf("rpush processing: %v", err)
	}

	var sent atomic.Int64
	q.Start(ctx, 1, func(_ context.Context, job BroadcastJob) error {
		if job.ChatID == 99 {
			sent.Add(1)
		}
		return nil
	})

	waitFor(t, "job recuperado e enviado", func() bool {
		processing, _ := client.LLen(ctx, BroadcastProcessingKey).Result()
		return sent.Load() == 1 && processing == 0
	})
}

func TestBroadcastFallbackWithoutRedis(t *testing.T) {
	q := NewBroadcastQueue()
	q.clientFn = func() *redis.Client { return nil }
	q.rateLimit = 0
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var sent atomic.Int64
	q.Start(ctx, 1, func(_ context.Context, _ BroadcastJob) error {
		sent.Add(1)
		return nil
	})

	if err := q.Enqueue(ctx, BroadcastJob{ChatID: 1, Text: "sem redis"}); err != nil {
		t.Fatalf("enqueue fallback: %v", err)
	}
	waitFor(t, "job do fallback enviado", func() bool { return sent.Load() == 1 })
}
