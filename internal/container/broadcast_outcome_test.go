package container

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mymmrac/telego/telegoapi"
)

type outcomeRecorder struct {
	ch chan BroadcastJobOutcome
}

func (r *outcomeRecorder) hook(job BroadcastJob, outcome BroadcastJobOutcome, err error) {
	r.ch <- outcome
}

// Erro permanente (bloqueado/desativado/chat inexistente): sem
// retry, sem dead-letter replayável, desfecho unreachable uma vez.
func TestBroadcastPermanentErrorUnreachableNoRetryNoDeadLetter(t *testing.T) {
	for _, desc := range []string{
		"Forbidden: bot was blocked by the user",
		"Forbidden: user is deactivated",
		"Bad Request: chat not found",
	} {
		t.Run(desc, func(t *testing.T) {
			client, q := setupBroadcastTest(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			rec := &outcomeRecorder{ch: make(chan BroadcastJobOutcome, 4)}
			q.SetOutcomeHook(rec.hook)
			var attempts atomic.Int64
			q.Start(ctx, 1, func(_ context.Context, _ BroadcastJob) error {
				attempts.Add(1)
				code := 403
				if strings.Contains(desc, "chat not found") {
					code = 400
				}
				return &telegoapi.Error{ErrorCode: code, Description: desc}
			})
			if err := q.Enqueue(ctx, BroadcastJob{ChatID: 42, Text: "oi", BroadcastID: "lote-1"}); err != nil {
				t.Fatalf("enqueue: %v", err)
			}
			if got := <-rec.ch; got != BroadcastOutcomeUnreachable {
				t.Fatalf("desfecho = %s, quer unreachable", got)
			}
			waitFor(t, "fila limpa sem dead-letter", func() bool {
				queue, _ := client.LLen(ctx, BroadcastQueueKey).Result()
				processing, _ := client.LLen(ctx, BroadcastProcessingKey).Result()
				dead, _ := client.LLen(ctx, BroadcastDeadKey).Result()
				return queue == 0 && processing == 0 && dead == 0
			})
			if got := attempts.Load(); got != 1 {
				t.Fatalf("tentativas = %d, quer 1 (permanente não retenta)", got)
			}
		})
	}
}

// Descarte na revalidação: desfecho discarded, sem retry/dead-letter.
func TestBroadcastDiscardedOutcome(t *testing.T) {
	client, q := setupBroadcastTest(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rec := &outcomeRecorder{ch: make(chan BroadcastJobOutcome, 4)}
	q.SetOutcomeHook(rec.hook)
	q.Start(ctx, 1, func(_ context.Context, _ BroadcastJob) error {
		return ErrBroadcastDiscarded
	})
	if err := q.Enqueue(ctx, BroadcastJob{ChatID: 42, Text: "oi", BroadcastID: "lote-1"}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	if got := <-rec.ch; got != BroadcastOutcomeDiscarded {
		t.Fatalf("desfecho = %s, quer discarded", got)
	}
	waitFor(t, "fila limpa", func() bool {
		dead, _ := client.LLen(ctx, BroadcastDeadKey).Result()
		processing, _ := client.LLen(ctx, BroadcastProcessingKey).Result()
		return dead == 0 && processing == 0
	})
}

// Falha final: payload da dead-letter expõe last_error/failed_at e
// o desfecho é failed.
func TestBroadcastDeadLetterPayloadLastErrorFailedAt(t *testing.T) {
	client, q := setupBroadcastTest(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rec := &outcomeRecorder{ch: make(chan BroadcastJobOutcome, 4)}
	q.SetOutcomeHook(rec.hook)
	q.Start(ctx, 1, func(_ context.Context, _ BroadcastJob) error {
		return errors.New("telegram fora do ar")
	})
	if err := q.Enqueue(ctx, BroadcastJob{ChatID: 7, Text: "falha", BroadcastID: "lote-1"}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	if got := <-rec.ch; got != BroadcastOutcomeFailed {
		t.Fatalf("desfecho = %s, quer failed", got)
	}
	raw, err := client.LIndex(ctx, BroadcastDeadKey, 0).Result()
	if err != nil {
		t.Fatalf("lindex dead: %v", err)
	}
	var job BroadcastJob
	if err := json.Unmarshal([]byte(raw), &job); err != nil {
		t.Fatalf("payload dead-letter ilegível: %v", err)
	}
	if job.LastError != "telegram fora do ar" || job.FailedAt == nil {
		t.Fatalf("payload sem last_error/failed_at: %+v", job)
	}
	if !strings.Contains(raw, `"last_error"`) || !strings.Contains(raw, `"failed_at"`) {
		t.Fatalf("payload cru sem last_error/failed_at: %s", raw)
	}
}

// Sucesso: desfecho sent uma vez.
func TestBroadcastSentOutcome(t *testing.T) {
	_, q := setupBroadcastTest(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rec := &outcomeRecorder{ch: make(chan BroadcastJobOutcome, 4)}
	q.SetOutcomeHook(rec.hook)
	q.Start(ctx, 1, func(_ context.Context, _ BroadcastJob) error { return nil })
	if err := q.Enqueue(ctx, BroadcastJob{ChatID: 42, Text: "oi", BroadcastID: "lote-1"}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	if got := <-rec.ch; got != BroadcastOutcomeSent {
		t.Fatalf("desfecho = %s, quer sent", got)
	}
}
