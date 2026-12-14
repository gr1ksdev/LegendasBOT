package container

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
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

	// Simula crash anterior: job preso em processamento com claim
	// expirado (dono morreu há mais que o lease).
	q.claimLease = time.Minute
	raw, _ := json.Marshal(BroadcastJob{ID: "job-crash", ChatID: 99, Text: "recuperado", Attempts: 1})
	if err := client.RPush(ctx, BroadcastProcessingKey, raw).Err(); err != nil {
		t.Fatalf("rpush processing: %v", err)
	}
	stale := "outra-instancia:" + strconv.FormatInt(time.Now().Add(-10*time.Minute).Unix(), 10)
	if err := client.HSet(ctx, BroadcastClaimsKey, "job-crash", stale).Err(); err != nil {
		t.Fatalf("hset claim: %v", err)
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

// B3: falha com ctx já cancelado (shutdown durante o backoff) ainda
// grava o destino antes do ack — o job volta para a fila em vez de
// sumir.
func TestBroadcastFailureWithCancelledCtxRequeues(t *testing.T) {
	client, q := setupBroadcastTest(t)
	ctx := context.Background()

	job := BroadcastJob{ChatID: 55, Text: "shutdown", Attempts: 0}
	rawBytes, _ := json.Marshal(job)
	raw := string(rawBytes)
	if err := client.RPush(ctx, BroadcastProcessingKey, raw).Err(); err != nil {
		t.Fatalf("rpush processing: %v", err)
	}

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	q.handleFailure(cancelled, client, raw, job, errors.New("telegram fora do ar"))

	if n, _ := client.LLen(ctx, BroadcastQueueKey).Result(); n != 1 {
		t.Fatalf("fila = %d, esperado 1 (job reenfileirado apesar do shutdown)", n)
	}
	if n, _ := client.LLen(ctx, BroadcastProcessingKey).Result(); n != 0 {
		t.Fatalf("processing = %d, esperado 0 (ack após gravar destino)", n)
	}
}

// B3: esgotadas as tentativas com ctx cancelado, o job vai para a
// dead-letter (destino gravado) e só então sai de processing.
func TestBroadcastDeadLetterWithCancelledCtx(t *testing.T) {
	client, q := setupBroadcastTest(t)
	ctx := context.Background()

	job := BroadcastJob{ChatID: 56, Text: "morto", Attempts: broadcastMaxAttempts - 1}
	rawBytes, _ := json.Marshal(job)
	raw := string(rawBytes)
	if err := client.RPush(ctx, BroadcastProcessingKey, raw).Err(); err != nil {
		t.Fatalf("rpush processing: %v", err)
	}

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	q.handleFailure(cancelled, client, raw, job, errors.New("falha definitiva"))

	if n, _ := client.LLen(ctx, BroadcastDeadKey).Result(); n != 1 {
		t.Fatalf("dead = %d, esperado 1", n)
	}
	if n, _ := client.LLen(ctx, BroadcastProcessingKey).Result(); n != 0 {
		t.Fatalf("processing = %d, esperado 0", n)
	}
}

func TestBroadcastSnapshotDepthAndAge(t *testing.T) {
	client, q := setupBroadcastTest(t)
	ctx := context.Background()
	old := BroadcastJob{ChatID: 1, Text: "velho", EnqueuedAt: time.Now().Add(-10 * time.Minute)}
	raw, _ := json.Marshal(old)
	if err := client.RPush(ctx, BroadcastQueueKey, raw).Err(); err != nil {
		t.Fatal(err)
	}
	depths, ages, err := q.Snapshot(ctx)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if depths["queue"] != 1 || depths["dead"] != 0 {
		t.Errorf("profundidades inesperadas: %v", depths)
	}
	if ages["queue"] < 590 || ages["queue"] > 620 {
		t.Errorf("idade do job mais antigo ~600s esperada, veio %v", ages["queue"])
	}
	if ages["dead"] != 0 {
		t.Errorf("fila vazia tem idade 0 conhecida, veio %v", ages["dead"])
	}
}

func TestBroadcastSnapshotRedisErrorIsNotZero(t *testing.T) {
	// Cliente apontando para porta morta: erro, sem profundidades Redis.
	client := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", DialTimeout: 100 * time.Millisecond, MaxRetries: 0})
	defer client.Close()
	q := newBroadcastQueueWithClient(client)
	depths, _, err := q.Snapshot(context.Background())
	if err == nil {
		t.Fatal("snapshot com Redis fora deveria retornar erro")
	}
	if _, ok := depths["queue"]; ok {
		t.Errorf("profundidade Redis desconhecida não pode virar 0: %v", depths)
	}
	if _, ok := depths["fallback"]; !ok {
		t.Errorf("fallback em memória é sempre conhecido: %v", depths)
	}
}
