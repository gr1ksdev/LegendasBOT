package channelpost

import (
	"context"
	"encoding/json"
	"strconv"
	"testing"
	"time"
)

// Enqueue idempotente pelo ID do job.
func TestChannelPostEnqueueIdempotentByID(t *testing.T) {
	client, q := setupQueueTest(t)
	ctx := context.Background()
	job := testJob(-1001, 1)
	job.ID = "job-dedup"
	if !q.enqueueJob(ctx, job) || !q.enqueueJob(ctx, job) {
		t.Fatal("enqueue deveria aceitar (segunda vez é dedup)")
	}
	if n, _ := client.LLen(ctx, ChannelPostQueueKey).Result(); n != 1 {
		t.Fatalf("fila = %d, quer 1", n)
	}
}

// A8: heartbeat assume claim expirado; fresco de outro dono fica.
func TestChannelPostClaimAssumesExpired(t *testing.T) {
	client, q := setupQueueTest(t)
	ctx := context.Background()
	q.claimLease = time.Minute

	stale := "dono-morto:" + strconv.FormatInt(time.Now().Add(-10*time.Minute).Unix(), 10)
	_ = client.HSet(ctx, ChannelPostClaimsKey, "job-x", stale).Err()
	claim := q.startClaimHeartbeat(ctx, client, "job-x")
	defer claim.release(ctx)
	if got, _ := client.HGet(ctx, ChannelPostClaimsKey, "job-x").Result(); got == stale {
		t.Fatal("claim expirado não foi assumido")
	}

	fresh := "dono-vivo:" + strconv.FormatInt(time.Now().Unix(), 10)
	_ = client.HSet(ctx, ChannelPostClaimsKey, "job-y", fresh).Err()
	claim2 := q.startClaimHeartbeat(ctx, client, "job-y")
	defer claim2.release(ctx)
	if got, _ := client.HGet(ctx, ChannelPostClaimsKey, "job-y").Result(); got != fresh {
		t.Fatalf("claim fresco sobrescrito: %q", got)
	}
}

// A7/A8: recuperação de job legado sem ID atribui ID e move uma vez.
func TestChannelPostRecoveryLegacyJobGetsID(t *testing.T) {
	client, q := setupQueueTest(t)
	ctx := context.Background()
	q.claimLease = time.Minute

	job := testJob(-1004, 4) // sem ID
	raw, _ := json.Marshal(job)
	if err := client.RPush(ctx, ChannelPostProcessingKey, raw).Err(); err != nil {
		t.Fatal(err)
	}
	q.recoverExpiredClaims(ctx)
	q.unclaimedSeen.Store(legacyClaimID(string(raw)), time.Now().Add(-10*time.Minute))
	q.recoverExpiredClaims(ctx)
	q.recoverExpiredClaims(ctx)

	if n, _ := client.LLen(ctx, ChannelPostQueueKey).Result(); n != 1 {
		t.Fatalf("fila = %d, quer 1", n)
	}
	moved, _ := client.LIndex(ctx, ChannelPostQueueKey, 0).Result()
	var got channelPostJob
	if err := json.Unmarshal([]byte(moved), &got); err != nil {
		t.Fatal(err)
	}
	if got.ID == "" {
		t.Fatal("job legado recuperado sem ID")
	}
}

// A7: replay atômico com ilegível na cabeça.
func TestChannelPostReplayDeadAtomic(t *testing.T) {
	client, q := setupQueueTest(t)
	ctx := context.Background()
	_ = client.RPush(ctx, ChannelPostDeadKey, "não-json").Err()
	job := testJob(-1005, 5)
	job.ID = "morto"
	job.Attempts = 3
	raw, _ := json.Marshal(job)
	_ = client.RPush(ctx, ChannelPostDeadKey, raw).Err()

	replayed, err := q.replayDead(ctx, 10)
	if err != nil || replayed != 1 {
		t.Fatalf("replayDead = %d err=%v, quer 1", replayed, err)
	}
	if n, _ := client.LLen(ctx, ChannelPostDeadKey).Result(); n != 0 {
		t.Fatalf("dead = %d, quer 0", n)
	}
	if n, _ := client.LLen(ctx, ChannelPostQueueKey).Result(); n != 1 {
		t.Fatalf("fila = %d, quer 1", n)
	}
}

// Espera pelo lock distribuído não segura o semáforo global: com 1
// slot, job de outro canal executa enquanto um espera o lock.
func TestChannelPostLockWaitDoesNotHoldExecSem(t *testing.T) {
	client, q := setupQueueTest(t)
	q.workers = 1
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Lock do canal -3001 segurado por "outro processo".
	if err := client.Set(ctx, "channelpost:lock:-3001:v1", "outro", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	done := make(chan int64, 2)
	q.execute = func(_ context.Context, job channelPostJob) error {
		done <- job.channelID()
		return nil
	}
	q.Start(ctx)
	q.enqueueJob(ctx, testJob(-3001, 1)) // espera o lock
	q.enqueueJob(ctx, testJob(-3002, 2)) // deve executar mesmo assim

	select {
	case channelID := <-done:
		if channelID != -3002 {
			t.Fatalf("executou canal %d, quer -3002 (lock não segura semáforo)", channelID)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("job de outro canal faminto atrás da espera de lock")
	}
	// Libera o lock: o job que esperava executa em seguida.
	_ = client.Del(ctx, "channelpost:lock:-3001:v1").Err()
	select {
	case channelID := <-done:
		if channelID != -3001 {
			t.Fatalf("executou canal %d, quer -3001", channelID)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("job que esperava o lock não executou após liberar")
	}
}
