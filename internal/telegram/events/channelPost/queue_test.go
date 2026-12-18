package channelpost

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/mymmrac/telego"
	"github.com/redis/go-redis/v9"
)

func setupQueueTest(t *testing.T) (*redis.Client, *MessageQueue) {
	t.Helper()
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis: %v", err)
	}
	t.Cleanup(mr.Close)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	q := newMessageQueueWithClient(client)
	q.workers = 2
	q.reaperEvery = time.Hour // reaper manual nos testes
	return client, q
}

func testJob(channelID int64, messageID int) channelPostJob {
	return channelPostJob{
		Update: telego.Update{
			UpdateID: messageID,
			ChannelPost: &telego.Message{
				MessageID: messageID,
				Chat:      telego.Chat{ID: channelID, Type: "channel", Title: "Canal"},
				Text:      "oi",
			},
		},
		MessageType: MessageTypeText,
	}
}

func waitForQueue(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timeout esperando: %s", what)
}

func TestChannelPostQueueEnqueueWorkerAck(t *testing.T) {
	client, q := setupQueueTest(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var executed atomic.Int64
	q.execute = func(_ context.Context, job channelPostJob) error {
		if job.channelID() == -1001 && job.Update.ChannelPost.Text == "oi" {
			executed.Add(1)
		}
		return nil
	}
	q.Start(ctx)
	q.enqueueJob(ctx, testJob(-1001, 1))

	waitForQueue(t, "job executado e ack limpo", func() bool {
		processing, _ := client.LLen(ctx, ChannelPostProcessingKey).Result()
		queue, _ := client.LLen(ctx, ChannelPostQueueKey).Result()
		claims, _ := client.HLen(ctx, ChannelPostClaimsKey).Result()
		return executed.Load() == 1 && processing == 0 && queue == 0 && claims == 0
	})
}

func TestChannelPostQueueRetryThenDeadLetter(t *testing.T) {
	client, q := setupQueueTest(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var attempts atomic.Int64
	q.execute = func(_ context.Context, _ channelPostJob) error {
		attempts.Add(1)
		return errors.New("telegram fora do ar")
	}
	q.Start(ctx)
	q.enqueueJob(ctx, testJob(-1002, 2))

	waitForQueue(t, "job na dead-letter", func() bool {
		dead, _ := client.LLen(ctx, ChannelPostDeadKey).Result()
		return dead == 1
	})
	if got := attempts.Load(); got != channelPostMaxAttempts {
		t.Fatalf("tentativas = %d, want %d", got, channelPostMaxAttempts)
	}
	raw, err := client.LIndex(ctx, ChannelPostDeadKey, 0).Result()
	if err != nil {
		t.Fatalf("lindex dead: %v", err)
	}
	var job channelPostJob
	if err := json.Unmarshal([]byte(raw), &job); err != nil {
		t.Fatalf("dead job json: %v", err)
	}
	if job.Attempts != channelPostMaxAttempts || job.channelID() != -1002 {
		t.Fatalf("dead job = %+v", job)
	}
	if n, _ := client.LLen(ctx, ChannelPostProcessingKey).Result(); n != 0 {
		t.Fatalf("processing = %d, want 0", n)
	}
}

func TestChannelPostQueueSkipJobAckWithoutRetry(t *testing.T) {
	client, q := setupQueueTest(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var attempts atomic.Int64
	q.execute = func(_ context.Context, _ channelPostJob) error {
		attempts.Add(1)
		return errSkipJob
	}
	q.Start(ctx)
	q.enqueueJob(ctx, testJob(-1003, 3))

	waitForQueue(t, "job ignorado com ack", func() bool {
		processing, _ := client.LLen(ctx, ChannelPostProcessingKey).Result()
		return attempts.Load() == 1 && processing == 0
	})
	time.Sleep(300 * time.Millisecond)
	if attempts.Load() != 1 {
		t.Fatalf("skip não deveria repetir: tentativas=%d", attempts.Load())
	}
	if n, _ := client.LLen(ctx, ChannelPostDeadKey).Result(); n != 0 {
		t.Fatalf("dead = %d, want 0", n)
	}
}

func TestChannelPostQueueRecoverExpiredClaimOnly(t *testing.T) {
	client, q := setupQueueTest(t)
	ctx := context.Background()
	q.claimLease = time.Minute

	// Job abandonado: em processamento com claim velho.
	abandoned := testJob(-1004, 4)
	abandoned.ID = "abandoned"
	rawAbandoned, _ := json.Marshal(abandoned)
	// Job vivo em outra instância: claim recente.
	alive := testJob(-1005, 5)
	alive.ID = "alive"
	rawAlive, _ := json.Marshal(alive)

	if err := client.RPush(ctx, ChannelPostProcessingKey, rawAbandoned, rawAlive).Err(); err != nil {
		t.Fatalf("rpush processing: %v", err)
	}
	now := time.Now()
	_ = client.HSet(ctx, ChannelPostClaimsKey, "abandoned", now.Add(-10*time.Minute).Unix()).Err()
	_ = client.HSet(ctx, ChannelPostClaimsKey, "alive", now.Unix()).Err()

	q.recoverExpiredClaims(ctx)

	queue, _ := client.LRange(ctx, ChannelPostQueueKey, 0, -1).Result()
	if len(queue) != 1 || queue[0] != string(rawAbandoned) {
		t.Fatalf("fila após recuperação = %v, want só o abandonado", queue)
	}
	processing, _ := client.LRange(ctx, ChannelPostProcessingKey, 0, -1).Result()
	if len(processing) != 1 || processing[0] != string(rawAlive) {
		t.Fatalf("processing após recuperação = %v, want só o vivo", processing)
	}
}

func TestChannelPostQueueFallbackWithoutRedis(t *testing.T) {
	q := NewMessageQueue()
	q.clientFn = func() *redis.Client { return nil }
	q.workers = 1
	q.backoff = func(int) time.Duration { return 0 }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var executed atomic.Int64
	q.execute = func(_ context.Context, _ channelPostJob) error {
		executed.Add(1)
		return nil
	}
	q.Start(ctx)
	q.enqueueJob(ctx, testJob(-1006, 6))

	waitForQueue(t, "job do fallback executado", func() bool { return executed.Load() == 1 })
}

func TestChannelPostQueueCapDrops(t *testing.T) {
	client, q := setupQueueTest(t)
	ctx := context.Background()

	pipe := client.Pipeline()
	for i := 0; i < channelPostQueueCap; i++ {
		pipe.RPush(ctx, ChannelPostQueueKey, "{}")
	}
	if _, err := pipe.Exec(ctx); err != nil {
		t.Fatalf("prefill: %v", err)
	}
	q.enqueueJob(ctx, testJob(-1007, 7))
	if n, _ := client.LLen(ctx, ChannelPostQueueKey).Result(); n != channelPostQueueCap {
		t.Fatalf("fila = %d, want teto %d (job descartado)", n, channelPostQueueCap)
	}
	if len(q.fallback) != 0 {
		t.Fatal("job descartado por teto não deveria ir pro fallback")
	}
}

// Dois "processos" (filas distintas, mesmo Redis) processando jobs do
// mesmo canal: o lock distribuído serializa entre instâncias.
func TestChannelPostQueueDistributedLockSerializesChannel(t *testing.T) {
	client, q1 := setupQueueTest(t)
	q2 := newMessageQueueWithClient(client)
	q1.workers, q2.workers = 2, 2
	q1.reaperEvery, q2.reaperEvery = time.Hour, time.Hour
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var inFlight, maxInFlight, done atomic.Int64
	execute := func(_ context.Context, _ channelPostJob) error {
		cur := inFlight.Add(1)
		for {
			max := maxInFlight.Load()
			if cur <= max || maxInFlight.CompareAndSwap(max, cur) {
				break
			}
		}
		time.Sleep(120 * time.Millisecond)
		inFlight.Add(-1)
		done.Add(1)
		return nil
	}
	q1.execute, q2.execute = execute, execute
	q1.Start(ctx)
	q2.Start(ctx)

	for i := 0; i < 4; i++ {
		q1.enqueueJob(ctx, testJob(-1008, 10+i))
	}
	waitForQueue(t, "4 jobs concluídos", func() bool { return done.Load() == 4 })
	if maxInFlight.Load() != 1 {
		t.Fatalf("concorrência máxima no mesmo canal = %d, want 1", maxInFlight.Load())
	}
}

// Canais diferentes não se bloqueiam pelo lock distribuído.
func TestChannelPostQueueDifferentChannelsParallel(t *testing.T) {
	_, q := setupQueueTest(t)
	q.workers = 4
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var mu sync.Mutex
	started := map[int64]bool{}
	release := make(chan struct{})
	var done atomic.Int64
	q.execute = func(_ context.Context, job channelPostJob) error {
		mu.Lock()
		started[job.channelID()] = true
		mu.Unlock()
		<-release
		done.Add(1)
		return nil
	}
	q.Start(ctx)
	for i := 0; i < 3; i++ {
		q.enqueueJob(ctx, testJob(int64(-2000-i), 20+i))
	}
	waitForQueue(t, "3 canais em paralelo", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(started) == 3
	})
	close(release)
	waitForQueue(t, "jobs concluídos", func() bool { return done.Load() == 3 })
}

func TestChannelPostJobSerializationRoundTrip(t *testing.T) {
	job := testJob(-1009, 30)
	job.ID = "abc"
	job.IsMediaGroup = true
	job.MediaGroupID = "group-1"
	job.GroupMessages = []MediaMessageTelego{
		{MessageID: 30, FileID: "f1", HasCaption: true, Caption: "legenda"},
		{MessageID: 31, FileID: "f2"},
	}
	raw, err := json.Marshal(job)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded channelPostJob
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if decoded.channelID() != -1009 || decoded.Update.ChannelPost.MessageID != 30 ||
		decoded.MediaGroupID != "group-1" || len(decoded.GroupMessages) != 2 ||
		decoded.GroupMessages[0].Caption != "legenda" || decoded.MessageType != MessageTypeText {
		t.Fatalf("round trip perdeu dados: %+v", decoded)
	}
	// Payload não carrega model do banco nem bot: só dado do update.
	if got := fmt.Sprintf("%s", raw); len(got) == 0 {
		t.Fatal("payload vazio")
	}
}

// B3: falha com ctx cancelado (shutdown no backoff) reenfileira o
// job em vez de perdê-lo após o ack.
func TestChannelPostFailureWithCancelledCtxRequeues(t *testing.T) {
	client, q := setupQueueTest(t)
	ctx := context.Background()

	job := testJob(-1002, 2)
	job.ID = "job-shutdown"
	rawBytes, _ := json.Marshal(job)
	raw := string(rawBytes)
	if err := client.RPush(ctx, ChannelPostProcessingKey, raw).Err(); err != nil {
		t.Fatalf("rpush processing: %v", err)
	}
	claim := &channelPostClaim{client: client, jobID: job.ID, token: "token-teste", done: make(chan struct{})}
	claimValue := claim.token + ":" + strconv.FormatInt(time.Now().Unix(), 10)
	if err := client.HSet(ctx, ChannelPostClaimsKey, job.ID, claimValue).Err(); err != nil {
		t.Fatalf("hset claim: %v", err)
	}

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	q.handleFailure(cancelled, client, raw, job, claim, context.Canceled)

	if n, _ := client.LLen(ctx, ChannelPostQueueKey).Result(); n != 1 {
		t.Fatalf("fila = %d, esperado 1 (job reenfileirado apesar do shutdown)", n)
	}
	if n, _ := client.LLen(ctx, ChannelPostProcessingKey).Result(); n != 0 {
		t.Fatalf("processing = %d, esperado 0 (ack após gravar destino)", n)
	}
	if n, _ := client.HLen(ctx, ChannelPostClaimsKey).Result(); n != 0 {
		t.Fatalf("claims = %d, esperado 0", n)
	}
}

// B3: recuperação de claim expirado move processing->fila sem
// janela de perda e sem duplicar em chamadas repetidas.
func TestChannelPostRecoverExpiredClaimMovesAtomically(t *testing.T) {
	client, q := setupQueueTest(t)
	ctx := context.Background()
	q.claimLease = time.Minute

	job := testJob(-1003, 3)
	job.ID = "job-abandonado"
	rawBytes, _ := json.Marshal(job)
	if err := client.RPush(ctx, ChannelPostProcessingKey, rawBytes).Err(); err != nil {
		t.Fatalf("rpush: %v", err)
	}
	// Claim velho (instância dona morreu).
	if err := client.HSet(ctx, ChannelPostClaimsKey, job.ID, time.Now().Add(-10*time.Minute).Unix()).Err(); err != nil {
		t.Fatalf("hset: %v", err)
	}

	q.recoverExpiredClaims(ctx)
	q.recoverExpiredClaims(ctx) // segunda vez não duplica

	if n, _ := client.LLen(ctx, ChannelPostQueueKey).Result(); n != 1 {
		t.Fatalf("fila = %d, esperado 1", n)
	}
	if n, _ := client.LLen(ctx, ChannelPostProcessingKey).Result(); n != 0 {
		t.Fatalf("processing = %d, esperado 0", n)
	}
}

func TestQueueSnapshotDepthAndAge(t *testing.T) {
	client, q := setupQueueTest(t)
	ctx := context.Background()
	job := channelPostJob{ID: "old", EnqueuedAt: time.Now().Add(-5 * time.Minute)}
	raw, _ := json.Marshal(job)
	if err := client.RPush(ctx, ChannelPostQueueKey, raw).Err(); err != nil {
		t.Fatal(err)
	}
	depths, ages, err := q.Snapshot(ctx)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if depths["queue"] != 1 {
		t.Errorf("profundidade esperada 1, veio %v", depths)
	}
	if ages["queue"] < 290 || ages["queue"] > 320 {
		t.Errorf("idade ~300s esperada, veio %v", ages["queue"])
	}
}

func TestQueueSnapshotRedisErrorIsNotZero(t *testing.T) {
	client := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", DialTimeout: 100 * time.Millisecond, MaxRetries: 0})
	defer client.Close()
	q := newMessageQueueWithClient(client)
	depths, _, err := q.Snapshot(context.Background())
	if err == nil {
		t.Fatal("snapshot com Redis fora deveria retornar erro")
	}
	if _, ok := depths["queue"]; ok {
		t.Errorf("profundidade desconhecida não pode virar 0: %v", depths)
	}
}

// Lane FIFO: jobs do mesmo canal executam na ordem da fila (antes a
// disputa dos workers pelo mutex embaralhava a ordem).
func TestChannelPostQueueSameChannelFIFOOrder(t *testing.T) {
	client, q := setupQueueTest(t)
	q.workers = 4
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var mu sync.Mutex
	var order []int
	q.execute = func(_ context.Context, job channelPostJob) error {
		mu.Lock()
		order = append(order, job.Update.ChannelPost.MessageID)
		mu.Unlock()
		return nil
	}
	q.Start(ctx)
	for i := 1; i <= 5; i++ {
		q.enqueueJob(ctx, testJob(-1010, i))
	}
	waitForQueue(t, "5 jobs concluídos com ack/finalize limpos", func() bool {
		processing, _ := client.LLen(ctx, ChannelPostProcessingKey).Result()
		claims, _ := client.HLen(ctx, ChannelPostClaimsKey).Result()
		lock, _ := client.Exists(ctx, "channelpost:lock:-1010:v1").Result()
		mu.Lock()
		defer mu.Unlock()
		return len(order) == 5 && processing == 0 && claims == 0 && lock == 0
	})
	mu.Lock()
	defer mu.Unlock()
	for i, id := range order {
		if id != i+1 {
			t.Fatalf("ordem = %v, want FIFO 1..5", order)
		}
	}
}
