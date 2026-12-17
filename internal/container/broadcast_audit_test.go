package container

import (
	"context"
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

// Enqueue idempotente: mesmo ID duas vezes entra uma vez só
// (erro ambíguo/retry do chamador não duplica o envio).
func TestBroadcastEnqueueIdempotentByID(t *testing.T) {
	client, q := setupBroadcastTest(t)
	ctx := context.Background()

	job := BroadcastJob{ID: "job-dedup", ChatID: 1, Text: "oi"}
	if err := q.Enqueue(ctx, job); err != nil {
		t.Fatal(err)
	}
	if err := q.Enqueue(ctx, job); err != nil {
		t.Fatal(err)
	}
	if n, _ := client.LLen(ctx, BroadcastQueueKey).Result(); n != 1 {
		t.Fatalf("fila = %d, quer 1 (dedup por ID)", n)
	}
}

// A8: heartbeat assume claim expirado de outro dono; claim fresco
// de outro dono continua intocado.
func TestBroadcastClaimAssumesExpired(t *testing.T) {
	client, q := setupBroadcastTest(t)
	ctx := context.Background()
	q.claimLease = time.Minute

	stale := "dono-morto:" + strconv.FormatInt(time.Now().Add(-10*time.Minute).Unix(), 10)
	if err := client.HSet(ctx, BroadcastClaimsKey, "job-x", stale).Err(); err != nil {
		t.Fatal(err)
	}
	claim := q.startClaimHeartbeat(ctx, client, "job-x")
	defer claim.release(ctx)
	got, _ := client.HGet(ctx, BroadcastClaimsKey, "job-x").Result()
	if got == stale {
		t.Fatal("claim expirado não foi assumido pelo heartbeat")
	}

	fresh := "dono-vivo:" + strconv.FormatInt(time.Now().Unix(), 10)
	if err := client.HSet(ctx, BroadcastClaimsKey, "job-y", fresh).Err(); err != nil {
		t.Fatal(err)
	}
	claim2 := q.startClaimHeartbeat(ctx, client, "job-y")
	defer claim2.release(ctx)
	got, _ = client.HGet(ctx, BroadcastClaimsKey, "job-y").Result()
	if got != fresh {
		t.Fatalf("claim fresco sobrescrito: %q, quer %q", got, fresh)
	}
}

// A7/A8: recuperação move atomicamente, atribui ID a job legado e
// não duplica em chamadas repetidas.
func TestBroadcastRecoveryLegacyJobGetsID(t *testing.T) {
	client, q := setupBroadcastTest(t)
	ctx := context.Background()
	q.claimLease = time.Minute

	raw, _ := json.Marshal(BroadcastJob{ChatID: 77, Text: "legado"})
	if err := client.RPush(ctx, BroadcastProcessingKey, raw).Err(); err != nil {
		t.Fatal(err)
	}
	// Sem claim: primeira passagem registra, segunda (após o lease
	// simulado) recupera.
	q.recoverExpiredClaims(ctx)
	if n, _ := client.LLen(ctx, BroadcastQueueKey).Result(); n != 0 {
		t.Fatalf("fila = %d antes do lease, quer 0", n)
	}
	claimID := broadcastClaimID(BroadcastJob{}, string(raw))
	q.unclaimedSeen.Store(claimID, time.Now().Add(-10*time.Minute))
	q.recoverExpiredClaims(ctx)
	q.recoverExpiredClaims(ctx)

	if n, _ := client.LLen(ctx, BroadcastQueueKey).Result(); n != 1 {
		t.Fatalf("fila = %d, quer 1 (sem duplicar)", n)
	}
	if n, _ := client.LLen(ctx, BroadcastProcessingKey).Result(); n != 0 {
		t.Fatalf("processing = %d, quer 0", n)
	}
	moved, _ := client.LIndex(ctx, BroadcastQueueKey, 0).Result()
	var job BroadcastJob
	if err := json.Unmarshal([]byte(moved), &job); err != nil {
		t.Fatal(err)
	}
	if job.ID == "" {
		t.Fatal("job legado recuperado sem ID")
	}
}

// A7: replay move sem perder/duplicar, inclusive com ilegível na
// cabeça da dead-letter.
func TestBroadcastReplayDeadAtomic(t *testing.T) {
	client, q := setupBroadcastTest(t)
	ctx := context.Background()

	_ = client.RPush(ctx, BroadcastDeadKey, "não-json").Err()
	raw, _ := json.Marshal(BroadcastJob{ID: "morto", ChatID: 3, Text: "x", Attempts: 3})
	_ = client.RPush(ctx, BroadcastDeadKey, raw).Err()

	replayed, err := q.ReplayDead(ctx, 10)
	if err != nil || replayed != 1 {
		t.Fatalf("ReplayDead = %d err=%v, quer 1", replayed, err)
	}
	if n, _ := client.LLen(ctx, BroadcastDeadKey).Result(); n != 0 {
		t.Fatalf("dead = %d, quer 0", n)
	}
	if n, _ := client.LLen(ctx, BroadcastQueueKey).Result(); n != 1 {
		t.Fatalf("fila = %d, quer 1", n)
	}
	// Replay de novo não duplica.
	replayed, err = q.ReplayDead(ctx, 10)
	if err != nil || replayed != 0 {
		t.Fatalf("ReplayDead vazio = %d err=%v, quer 0", replayed, err)
	}
}

// Requeue de job só em memória com fallback cheio não perde o job:
// retenta em background até abrir espaço.
func TestBroadcastRequeueAsyncWhenFallbackFull(t *testing.T) {
	q := NewBroadcastQueue()
	q.clientFn = func() *redis.Client { return nil }
	q.fallback = make(chan BroadcastJob, 1)
	q.fallback <- BroadcastJob{ID: "ocupando", ChatID: 1}

	go q.requeueAsync(BroadcastJob{ID: "esperando", ChatID: 2})
	time.Sleep(100 * time.Millisecond)
	<-q.fallback // abre espaço
	select {
	case job := <-q.fallback:
		if job.ID != "esperando" {
			t.Fatalf("fallback = %q, quer esperando", job.ID)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("job do requeue async não chegou ao fallback")
	}
}
