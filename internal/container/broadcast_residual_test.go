package container

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

// Heartbeat não recria claim depois do release.
func TestBroadcastHeartbeatAfterRelease(t *testing.T) {
	client, q := setupBroadcastTest(t)
	ctx := context.Background()
	q.claimLease = 30 * time.Millisecond
	claim := q.startClaimHeartbeat(ctx, client, "job-release")
	claim.release(ctx)
	claim.release(ctx) // idempotente, sem panic de close duplo
	time.Sleep(120 * time.Millisecond)
	if exists, _ := client.HExists(ctx, BroadcastClaimsKey, "job-release").Result(); exists {
		t.Fatal("heartbeat recriou claim após release")
	}
}

// Job legado sem ID: heartbeat e reaper usam o mesmo identificador
// (hash do payload), então job em processamento não é devolvido.
func TestBroadcastLegacyClaimIDMatchesReaper(t *testing.T) {
	client, q := setupBroadcastTest(t)
	ctx := context.Background()
	raw, _ := json.Marshal(BroadcastJob{ChatID: 9, Text: "legado"})
	if err := client.RPush(ctx, BroadcastProcessingKey, string(raw)).Err(); err != nil {
		t.Fatal(err)
	}
	var job BroadcastJob
	_ = json.Unmarshal(raw, &job)
	job.ID = broadcastClaimID(job, string(raw))
	q.claimLease = time.Minute
	claim := q.startClaimHeartbeat(ctx, client, job.ID)
	defer claim.release(ctx)
	q.recoverExpiredClaims(ctx)
	if n, _ := client.LLen(ctx, BroadcastProcessingKey).Result(); n != 1 {
		t.Fatalf("processing = %d, quer 1 (job legado vivo não volta pra fila)", n)
	}
	if n, _ := client.LLen(ctx, BroadcastQueueKey).Result(); n != 0 {
		t.Fatalf("fila = %d, quer 0 (sem duplicado)", n)
	}
}

// requeueAsync que desiste avisa o hook de dead-letter (fecha o
// lote de auto-delete).
func TestBroadcastRequeueAsyncDeadLetterHook(t *testing.T) {
	_, q := setupBroadcastTest(t)
	old := requeueAsyncTimeout
	requeueAsyncTimeout = 50 * time.Millisecond
	defer func() { requeueAsyncTimeout = old }()
	// Sem Redis e fallback cheio: desiste e avisa.
	q.clientFn = func() *redis.Client { return nil }
	q.fallback = make(chan BroadcastJob, 1)
	q.fallback <- BroadcastJob{ChatID: 1}
	dead := make(chan BroadcastJob, 1)
	q.SetDeadLetterHook(func(job BroadcastJob) { dead <- job })
	q.requeueAsync(BroadcastJob{ID: "job-perdido", ChatID: 2, BroadcastID: "lote-1", DeleteAfterMinutes: 60})
	select {
	case job := <-dead:
		if job.ID != "job-perdido" {
			t.Fatalf("hook job = %q", job.ID)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("hook de dead-letter não avisado no descarte do requeueAsync")
	}
}
