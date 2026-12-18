package container

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

// ALTO2/BAIXO12: job JSON inválido com broadcast_id conta failed
// no lote (hook), dead-letter guarda last_error/failed_at e o cru,
// e o replay descarta em vez de reenviar job vazio.
func TestBroadcastInvalidJobCountsFailedAndDeadLetterHasError(t *testing.T) {
	client, q := setupBroadcastTest(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	type outcome struct {
		job BroadcastJob
		out BroadcastJobOutcome
		err error
	}
	outcomes := make(chan outcome, 4)
	q.SetOutcomeHook(func(job BroadcastJob, out BroadcastJobOutcome, err error) {
		outcomes <- outcome{job, out, err}
	})
	q.Start(ctx, 1, func(_ context.Context, _ BroadcastJob) error { return nil })

	raw := `{"id":"job-quebrado","chat_id":42,"broadcast_id":"lote-x","actor_id":999,"delete_after_minutes":30,"text":`
	if err := client.RPush(ctx, BroadcastQueueKey, raw).Err(); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-outcomes:
		if got.out != BroadcastOutcomeFailed || got.job.BroadcastID != "lote-x" ||
			got.job.ID != "job-quebrado" || got.job.ChatID != 42 {
			t.Fatalf("desfecho do job inválido errado: %+v", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("job inválido não gerou desfecho failed")
	}
	waitFor(t, "dead-letter com last_error/failed_at", func() bool {
		dead, err := client.LRange(ctx, BroadcastDeadKey, 0, -1).Result()
		if err != nil || len(dead) != 1 {
			return false
		}
		var job BroadcastJob
		if json.Unmarshal([]byte(dead[0]), &job) != nil {
			return false
		}
		return strings.Contains(job.LastError, "job inválido") &&
			job.FailedAt != nil && job.InvalidRaw != "" && job.BroadcastID == "lote-x"
	})
	// Replay descarta o inválido (não volta para a fila).
	// Fila separada sem workers: o job replayado fica na lista
	// para inspeção (o worker da primeira o consumiria).
	q2 := newBroadcastQueueWithClient(client)
	replayed, err := q2.ReplayDead(ctx, 10)
	if err != nil || replayed != 0 {
		t.Fatalf("replay do inválido = %d, %v; quer 0", replayed, err)
	}
	if n, _ := client.LLen(ctx, BroadcastQueueKey).Result(); n != 0 {
		t.Fatalf("job inválido voltou para a fila: %d", n)
	}
}

// ALTO1: sem Redis, enqueue idempotente no fallback não duplica
// no retry com o mesmo ID estável.
func TestBroadcastFallbackEnqueueIdempotent(t *testing.T) {
	q := NewBroadcastQueue()
	q.clientFn = func() *redis.Client { return nil }
	ctx := context.Background()
	job := BroadcastJob{ID: "notice:abc", ChatID: 42, Text: "oi", BroadcastID: "lote-1"}
	if err := q.Enqueue(ctx, job); err != nil {
		t.Fatal(err)
	}
	if err := q.Enqueue(ctx, job); err != nil {
		t.Fatal(err)
	}
	if len(q.fallback) != 1 {
		t.Fatalf("fallback duplicou no retry: %d jobs", len(q.fallback))
	}
}

// BAIXO12: motivo do descarte chega no desfecho; replay preserva
// last_error/failed_at anteriores.
func TestBroadcastDiscardedReasonAndReplayPreservesLastError(t *testing.T) {
	client, q := setupBroadcastTest(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errs := make(chan error, 4)
	q.SetOutcomeHook(func(job BroadcastJob, out BroadcastJobOutcome, err error) {
		if out == BroadcastOutcomeDiscarded {
			errs <- err
		}
	})
	q.Start(ctx, 1, func(_ context.Context, _ BroadcastJob) error {
		return DiscardBroadcastJob("usuário na blacklist")
	})
	if err := q.Enqueue(ctx, BroadcastJob{ChatID: 42, Text: "oi", BroadcastID: "lote-1"}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-errs:
		if !errors.Is(err, ErrBroadcastDiscarded) || !strings.Contains(err.Error(), "blacklist") {
			t.Fatalf("motivo do descarte perdido: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("descarte não gerou desfecho")
	}

	cancel()
	q.Wait()
	ctx = context.Background()

	// Replay mantém o motivo da morte anterior.
	failedAt := time.Now().Add(-time.Hour).UTC()
	dead, _ := json.Marshal(BroadcastJob{
		ID: "job-morto", ChatID: 7, Text: "oi",
		LastError: "telegram fora do ar", FailedAt: &failedAt,
	})
	if err := client.RPush(ctx, BroadcastDeadKey, string(dead)).Err(); err != nil {
		t.Fatal(err)
	}
	// Fila separada sem workers: o job replayado fica na lista
	// para inspeção (o worker da primeira o consumiria).
	q2 := newBroadcastQueueWithClient(client)
	replayed, err := q2.ReplayDead(ctx, 10)
	if err != nil || replayed != 1 {
		t.Fatalf("replay = %d, %v", replayed, err)
	}
	raws, err := client.LRange(ctx, BroadcastQueueKey, 0, -1).Result()
	if err != nil || len(raws) == 0 {
		t.Fatalf("fila após replay: %v %v", raws, err)
	}
	var job BroadcastJob
	if err := json.Unmarshal([]byte(raws[len(raws)-1]), &job); err != nil {
		t.Fatal(err)
	}
	if job.LastError != "telegram fora do ar" || job.FailedAt == nil {
		t.Fatalf("replay apagou last_error/failed_at: %+v", job)
	}
}
