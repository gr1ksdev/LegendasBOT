package channelpost

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

// Heartbeat não recria claim depois do release.
func TestChannelPostHeartbeatAfterRelease(t *testing.T) {
	client, q := setupQueueTest(t)
	ctx := context.Background()
	q.claimLease = 30 * time.Millisecond
	claim := q.startClaimHeartbeat(ctx, client, "job-release")
	claim.release(ctx)
	claim.release(ctx)
	time.Sleep(120 * time.Millisecond)
	if exists, _ := client.HExists(ctx, ChannelPostClaimsKey, "job-release").Result(); exists {
		t.Fatal("heartbeat recriou claim após release")
	}
}

// Job legado sem ID: heartbeat e reaper no mesmo identificador.
func TestChannelPostLegacyClaimIDMatchesReaper(t *testing.T) {
	client, q := setupQueueTest(t)
	ctx := context.Background()
	job := testJob(-1001, 1)
	job.ID = ""
	raw, _ := json.Marshal(job)
	if err := client.RPush(ctx, ChannelPostProcessingKey, string(raw)).Err(); err != nil {
		t.Fatal(err)
	}
	q.claimLease = time.Minute
	claim := q.startClaimHeartbeat(ctx, client, legacyClaimID(string(raw)))
	defer claim.release(ctx)
	q.recoverExpiredClaims(ctx)
	if n, _ := client.LLen(ctx, ChannelPostProcessingKey).Result(); n != 1 {
		t.Fatalf("processing = %d, quer 1", n)
	}
	if n, _ := client.LLen(ctx, ChannelPostQueueKey).Result(); n != 0 {
		t.Fatalf("fila = %d, quer 0 (sem duplicado)", n)
	}
}

// ID estável do chamador: retentativa do mesmo update/álbum cai
// no dedup em vez de duplicar.
func TestChannelPostStableJobID(t *testing.T) {
	client, q := setupQueueTest(t)
	ctx := context.Background()
	job := testJob(-1001, 1)
	job.ID = ""
	if !q.enqueueJob(ctx, job) || !q.enqueueJob(ctx, job) {
		t.Fatal("enqueue deveria aceitar (segunda é dedup)")
	}
	if n, _ := client.LLen(ctx, ChannelPostQueueKey).Result(); n != 1 {
		t.Fatalf("fila = %d, quer 1 (ID estável)", n)
	}
	album := testJob(-1001, 2)
	album.ID = ""
	album.IsMediaGroup = true
	album.MediaGroupID = "album-1"
	if !q.enqueueJob(ctx, album) || !q.enqueueJob(ctx, album) {
		t.Fatal("enqueue álbum deveria aceitar")
	}
	if n, _ := client.LLen(ctx, ChannelPostQueueKey).Result(); n != 2 {
		t.Fatalf("fila = %d, quer 2 (álbum uma vez só)", n)
	}
}

// Shutdown para o dispatcher: job novo não sai da fila Redis
// enquanto drena.
func TestChannelPostStopDispatch(t *testing.T) {
	client, q := setupQueueTest(t)
	ctx := context.Background()
	q.execute = func(ctx context.Context, job channelPostJob) error { return nil }
	q.Start(ctx)
	q.StopDispatch()
	q.StopDispatch() // idempotente
	job := testJob(-1001, 7)
	job.ID = "job-shutdown"
	raw, _ := json.Marshal(job)
	if err := client.RPush(ctx, ChannelPostQueueKey, string(raw)).Err(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if n, _ := client.LLen(ctx, ChannelPostQueueKey).Result(); n != 1 {
		t.Fatalf("fila = %d, quer 1 (dispatcher parado não despacha)", n)
	}
	if q.activeLaneJobs() != 0 {
		t.Fatal("lane com job após StopDispatch")
	}
}
