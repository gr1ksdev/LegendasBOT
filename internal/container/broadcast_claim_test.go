package container

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"
)

// B6: subir outra instância não pode roubar job em envio com
// heartbeat vivo.
func TestBroadcastRecoveryDoesNotStealLiveClaim(t *testing.T) {
	client, q := setupBroadcastTest(t)
	ctx := context.Background()
	q.claimLease = time.Minute

	raw, _ := json.Marshal(BroadcastJob{ID: "job-vivo", ChatID: 5, Text: "em envio"})
	if err := client.RPush(ctx, BroadcastProcessingKey, raw).Err(); err != nil {
		t.Fatal(err)
	}
	live := "instancia-a:" + strconv.FormatInt(time.Now().Unix(), 10)
	if err := client.HSet(ctx, BroadcastClaimsKey, "job-vivo", live).Err(); err != nil {
		t.Fatal(err)
	}

	q.recoverExpiredClaims(ctx)

	if n, _ := client.LLen(ctx, BroadcastProcessingKey).Result(); n != 1 {
		t.Fatalf("processing = %d, job vivo foi roubado", n)
	}
	if n, _ := client.LLen(ctx, BroadcastQueueKey).Result(); n != 0 {
		t.Fatalf("queue = %d, job vivo reenfileirado", n)
	}
}

// Claim órfão expirado (sem job em processamento) é limpo do hash.
func TestBroadcastRecoveryPrunesOrphanClaims(t *testing.T) {
	client, q := setupBroadcastTest(t)
	ctx := context.Background()
	q.claimLease = time.Minute
	stale := "x:" + strconv.FormatInt(time.Now().Add(-time.Hour).Unix(), 10)
	_ = client.HSet(ctx, BroadcastClaimsKey, "orfao", stale).Err()

	q.recoverExpiredClaims(ctx)

	if n, _ := client.HLen(ctx, BroadcastClaimsKey).Result(); n != 0 {
		t.Fatalf("claims = %d, órfão não limpo", n)
	}
}

func TestBroadcastEnqueueAssignsIDAndCapsQueue(t *testing.T) {
	client, q := setupBroadcastTest(t)
	ctx := context.Background()

	if err := q.Enqueue(ctx, BroadcastJob{ChatID: 1, Text: "oi"}); err != nil {
		t.Fatal(err)
	}
	raw, err := client.LIndex(ctx, BroadcastQueueKey, 0).Result()
	if err != nil {
		t.Fatal(err)
	}
	var job BroadcastJob
	if err := json.Unmarshal([]byte(raw), &job); err != nil {
		t.Fatal(err)
	}
	if job.ID == "" || job.EnqueuedAt.IsZero() {
		t.Fatalf("job sem ID/EnqueuedAt: %+v", job)
	}

	// Enche até o teto com payloads crus e confere a recusa.
	pipe := client.Pipeline()
	for i := 1; i < broadcastQueueCap; i++ {
		pipe.RPush(ctx, BroadcastQueueKey, "{}")
	}
	if _, err := pipe.Exec(ctx); err != nil {
		t.Fatal(err)
	}
	if err := q.Enqueue(ctx, BroadcastJob{ChatID: 2, Text: "estourou"}); !errors.Is(err, ErrBroadcastQueueFull) {
		t.Fatalf("enqueue acima do teto = %v, quer ErrBroadcastQueueFull", err)
	}
}

func TestBroadcastDeadLetterCapTTLReplayClear(t *testing.T) {
	client, q := setupBroadcastTest(t)
	ctx := context.Background()

	for i := 0; i < broadcastDeadCap+5; i++ {
		raw, _ := json.Marshal(BroadcastJob{ID: strconv.Itoa(i), ChatID: 1, Text: "morto", Attempts: 3})
		if !q.pushDead(ctx, client, string(raw)) {
			t.Fatalf("pushDead %d falhou", i)
		}
	}
	if n, _ := client.LLen(ctx, BroadcastDeadKey).Result(); n != broadcastDeadCap {
		t.Fatalf("dead = %d, quer teto %d", n, broadcastDeadCap)
	}
	if ttl, _ := client.TTL(ctx, BroadcastDeadKey).Result(); ttl <= 0 {
		t.Fatalf("dead sem TTL: %v", ttl)
	}

	raws, total, err := q.DeadLetters(ctx, 10)
	if err != nil || total != broadcastDeadCap || len(raws) != 10 {
		t.Fatalf("DeadLetters = %d/%d err=%v", len(raws), total, err)
	}

	replayed, err := q.ReplayDead(ctx, 3)
	if err != nil || replayed != 3 {
		t.Fatalf("ReplayDead = %d err=%v", replayed, err)
	}
	raw, _ := client.LIndex(ctx, BroadcastQueueKey, 0).Result()
	var job BroadcastJob
	_ = json.Unmarshal([]byte(raw), &job)
	if job.Attempts != 0 || job.ID == "" {
		t.Fatalf("replay não zerou tentativas/ID: %+v", job)
	}

	cleared, err := q.ClearDead(ctx)
	if err != nil || cleared != broadcastDeadCap-3 {
		t.Fatalf("ClearDead = %d err=%v", cleared, err)
	}
	if n, _ := client.LLen(ctx, BroadcastDeadKey).Result(); n != 0 {
		t.Fatalf("dead após clear = %d", n)
	}
}

// O espaçamento é global: N workers pedindo slot ao mesmo tempo
// recebem slots separados pelo intervalo, não o mesmo instante.
func TestBroadcastGlobalRateLimiter(t *testing.T) {
	_, q := setupBroadcastTest(t)
	q.rateLimit = 20 * time.Millisecond
	ctx := context.Background()

	start := time.Now()
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = q.waitSendSlot(ctx)
		}()
	}
	wg.Wait()
	// 5 slots a 20ms: o último sai >= 80ms depois do primeiro.
	if elapsed := time.Since(start); elapsed < 80*time.Millisecond {
		t.Fatalf("slots não espaçados globalmente: %v", elapsed)
	}
}
