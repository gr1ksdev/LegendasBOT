package container

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/mymmrac/telego/telegoapi"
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

// Flood control: espera o retry_after exato (sem sleep real, via wait
// injetado) e reenfileira sem queimar tentativa comum — o job entrega
// na sequência mesmo já tendo falhado o máximo de vezes antes.
func TestBroadcastRateLimitWaitsRetryAfterWithoutBurningAttempt(t *testing.T) {
	client, q := setupBroadcastTest(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var waits []time.Duration
	q.wait = func(_ context.Context, d time.Duration) { waits = append(waits, d) }

	var calls atomic.Int64
	q.Start(ctx, 1, func(_ context.Context, _ BroadcastJob) error {
		if calls.Add(1) == 1 {
			return &telegoapi.Error{
				ErrorCode:   429,
				Description: "Too Many Requests: retry after 42",
				Parameters:  &telegoapi.ResponseParameters{RetryAfter: 42},
			}
		}
		return nil
	})

	// Attempts já no limite: se o 429 queimasse tentativa, iria pra dead-letter.
	job := BroadcastJob{ChatID: 7, Text: "flood", Attempts: broadcastMaxAttempts - 1}
	if err := q.Enqueue(ctx, job); err != nil {
		t.Fatalf("enqueue: %v", err)
	}

	waitFor(t, "job entregue após espera de flood control", func() bool {
		processing, _ := client.LLen(ctx, BroadcastProcessingKey).Result()
		queue, _ := client.LLen(ctx, BroadcastQueueKey).Result()
		dead, _ := client.LLen(ctx, BroadcastDeadKey).Result()
		return calls.Load() == 2 && processing == 0 && queue == 0 && dead == 0
	})
	if len(waits) != 1 || waits[0] != 42*time.Second {
		t.Fatalf("esperava uma espera de 42s, veio %v", waits)
	}
}

// retry_after extremo é limitado pelo teto por espera.
func TestBroadcastRateLimitWaitIsCapped(t *testing.T) {
	_, q := setupBroadcastTest(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var waits []time.Duration
	q.wait = func(_ context.Context, d time.Duration) { waits = append(waits, d) }

	var calls atomic.Int64
	q.Start(ctx, 1, func(_ context.Context, _ BroadcastJob) error {
		if calls.Add(1) == 1 {
			return &telegoapi.Error{
				ErrorCode:   429,
				Description: "Too Many Requests: retry after 86400",
				Parameters:  &telegoapi.ResponseParameters{RetryAfter: 86400},
			}
		}
		return nil
	})

	if err := q.Enqueue(ctx, BroadcastJob{ChatID: 8, Text: "flood longo"}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	waitFor(t, "job entregue", func() bool { return calls.Load() == 2 })
	if len(waits) != 1 || waits[0] != broadcastMaxRateLimitWait {
		t.Fatalf("esperava espera limitada a %v, veio %v", broadcastMaxRateLimitWait, waits)
	}
}

// Estourado o teto de esperas por flood control, a falha volta a ser
// comum (queima tentativa e pode ir pra dead-letter).
func TestBroadcastRateLimitWaitsExhaustedBurnsAttempt(t *testing.T) {
	client, q := setupBroadcastTest(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	q.Start(ctx, 1, func(_ context.Context, _ BroadcastJob) error {
		return &telegoapi.Error{
			ErrorCode:   429,
			Description: "Too Many Requests: retry after 1",
			Parameters:  &telegoapi.ResponseParameters{RetryAfter: 1},
		}
	})

	job := BroadcastJob{ChatID: 9, Text: "flood eterno", Attempts: broadcastMaxAttempts - 1, RateLimitWaits: broadcastMaxRateLimitWaits}
	if err := q.Enqueue(ctx, job); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	waitFor(t, "job na dead-letter", func() bool {
		dead, _ := client.LLen(ctx, BroadcastDeadKey).Result()
		return dead == 1
	})
	raw, err := client.LIndex(ctx, BroadcastDeadKey, 0).Result()
	if err != nil {
		t.Fatalf("ler dead-letter: %v", err)
	}
	var deadJob BroadcastJob
	if err := json.Unmarshal([]byte(raw), &deadJob); err != nil {
		t.Fatalf("dead-letter inválida: %v", err)
	}
	if deadJob.Attempts != broadcastMaxAttempts {
		t.Fatalf("esperava Attempts=%d, veio %d", broadcastMaxAttempts, deadJob.Attempts)
	}
}
