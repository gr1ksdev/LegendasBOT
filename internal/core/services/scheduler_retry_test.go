package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
)

// B4: falha transitória volta a pending com backoff e retry_count,
// em vez de failed terminal na primeira falha.
func TestSchedulerFailureRetriesWithBackoff(t *testing.T) {
	mr, svc, postRepo, _, _ := setupSchedulerTest(t)
	defer mr.Close()
	ctx := context.Background()

	post := &models.ScheduledPost{
		ID: "retry-1", OwnerID: 1, ChannelID: 100,
		PostData: `{"body":"oi"}`, ScheduleType: "once",
		NextRunAt: time.Now().Add(-time.Minute), Status: "processing",
	}
	if err := postRepo.Create(ctx, post); err != nil {
		t.Fatal(err)
	}
	svc.sendFn = func(context.Context, *models.ScheduledPost, *cache.PostBuilderState) (int, error) {
		return 0, errors.New("429 flood control")
	}

	before := time.Now()
	svc.sendScheduledPost(ctx, post)

	got, err := postRepo.GetByID(ctx, post.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "pending" {
		t.Fatalf("status = %q, esperado pending (retry)", got.Status)
	}
	if got.RetryCount != 1 {
		t.Fatalf("retry_count = %d, esperado 1", got.RetryCount)
	}
	if !got.NextRunAt.After(before.Add(30 * time.Second)) {
		t.Fatalf("next_run_at = %v, esperado backoff futuro", got.NextRunAt)
	}
	if size, _ := svc.queue.Size(ctx); size != 1 {
		t.Fatalf("fila = %d, esperado 1 (retry enfileirado)", size)
	}
}

// B4: one-shot que esgota os retries vira failed; recorrente agenda
// a próxima ocorrência e sobrevive.
func TestSchedulerExhaustedRetries(t *testing.T) {
	mr, svc, postRepo, _, _ := setupSchedulerTest(t)
	defer mr.Close()
	ctx := context.Background()
	svc.sendFn = func(context.Context, *models.ScheduledPost, *cache.PostBuilderState) (int, error) {
		return 0, errors.New("canal inacessível")
	}

	once := &models.ScheduledPost{
		ID: "once-fail", OwnerID: 1, ChannelID: 100,
		PostData: `{"body":"oi"}`, ScheduleType: "once",
		NextRunAt: time.Now().Add(-time.Minute), Status: "processing",
		RetryCount: maxSchedulerRetries,
	}
	daily := &models.ScheduledPost{
		ID: "daily-fail", OwnerID: 1, ChannelID: 100,
		PostData: `{"body":"oi"}`, ScheduleType: "daily", ScheduleTime: "14:00",
		NextRunAt: time.Now().Add(-time.Minute), Status: "processing",
		RetryCount: maxSchedulerRetries,
	}
	for _, p := range []*models.ScheduledPost{once, daily} {
		if err := postRepo.Create(ctx, p); err != nil {
			t.Fatal(err)
		}
		svc.sendScheduledPost(ctx, p)
	}

	gotOnce, _ := postRepo.GetByID(ctx, once.ID)
	if gotOnce.Status != "failed" {
		t.Fatalf("one-shot status = %q, esperado failed", gotOnce.Status)
	}
	gotDaily, _ := postRepo.GetByID(ctx, daily.ID)
	if gotDaily.Status != "pending" {
		t.Fatalf("daily status = %q, esperado pending (sobrevive à falha)", gotDaily.Status)
	}
	if gotDaily.RetryCount != 0 {
		t.Fatalf("daily retry_count = %d, esperado 0 (próxima ocorrência limpa)", gotDaily.RetryCount)
	}
	if !gotDaily.NextRunAt.After(time.Now()) {
		t.Fatalf("daily next_run_at = %v, esperado próxima ocorrência futura", gotDaily.NextRunAt)
	}
}

// B4: sucesso após retry zera o contador e reagenda o recorrente.
func TestSchedulerSuccessResetsRetry(t *testing.T) {
	mr, svc, postRepo, _, _ := setupSchedulerTest(t)
	defer mr.Close()
	ctx := context.Background()
	svc.sendFn = func(context.Context, *models.ScheduledPost, *cache.PostBuilderState) (int, error) {
		return 42, nil
	}

	post := &models.ScheduledPost{
		ID: "daily-ok", OwnerID: 1, ChannelID: 100,
		PostData: `{"body":"oi"}`, ScheduleType: "daily", ScheduleTime: "14:00",
		NextRunAt: time.Now().Add(-time.Minute), Status: "processing",
		RetryCount: 2, LastError: "falha anterior",
	}
	if err := postRepo.Create(ctx, post); err != nil {
		t.Fatal(err)
	}
	svc.sendScheduledPost(ctx, post)

	got, _ := postRepo.GetByID(ctx, post.ID)
	if got.Status != "pending" || got.RetryCount != 0 || got.SentCount != 1 {
		t.Fatalf("post = status %q retry %d sent %d, esperado pending/0/1",
			got.Status, got.RetryCount, got.SentCount)
	}
	if !got.NextRunAt.After(time.Now()) {
		t.Fatalf("next_run_at = %v, esperado futuro", got.NextRunAt)
	}
}

// B5: reconciliação sem Clear não apaga item criado depois do
// snapshot e recupera claim stale.
func TestSchedulerReconcileWithoutClear(t *testing.T) {
	mr, svc, postRepo, _, db := setupSchedulerTest(t)
	defer mr.Close()
	ctx := context.Background()
	now := time.Now().UTC()

	pending := &models.ScheduledPost{
		ID: "pend-1", OwnerID: 1, ChannelID: 100, PostData: `{}`,
		ScheduleType: "once", NextRunAt: now.Add(time.Hour), Status: "pending",
	}
	staleAt := now.Add(-10 * time.Minute)
	stale := &models.ScheduledPost{
		ID: "stale-1", OwnerID: 1, ChannelID: 100, PostData: `{}`,
		ScheduleType: "once", NextRunAt: now.Add(-time.Hour), Status: "processing",
		ProcessingAt: &staleAt,
	}
	for _, p := range []*models.ScheduledPost{pending, stale} {
		if err := postRepo.Create(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	// Item que já está na fila mas não no snapshot de pendentes
	// (ex.: criado por outra instância): o Clear antigo apagava.
	if err := svc.queue.Add(ctx, "externo-1", now.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}

	if err := svc.RebuildQueue(ctx); err != nil {
		t.Fatalf("RebuildQueue: %v", err)
	}

	if size, _ := svc.queue.Size(ctx); size != 3 {
		t.Fatalf("fila = %d, esperado 3 (pendente + stale recuperado + externo preservado)", size)
	}
	got, _ := postRepo.GetByID(ctx, stale.ID)
	if got.Status != "pending" {
		t.Fatalf("stale status = %q, esperado pending após recover", got.Status)
	}
	_ = db
}

// B5: loop com teto de sono + reconciliação enxerga item criado
// direto no banco por outra instância, sem Wake local.
func TestSchedulerLoopPicksUpExternalItem(t *testing.T) {
	mr, svc, postRepo, _, _ := setupSchedulerTest(t)
	defer mr.Close()
	svc.reconcileEvery = 50 * time.Millisecond
	svc.maxSleep = 50 * time.Millisecond

	sent := make(chan string, 1)
	svc.sendFn = func(_ context.Context, post *models.ScheduledPost, _ *cache.PostBuilderState) (int, error) {
		sent <- post.ID
		return 1, nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { svc.Start(ctx); close(done) }()

	// "Outra instância" cria o post vencido só no banco: sem Wake,
	// sem ZADD. A reconciliação periódica tem que trazê-lo.
	time.Sleep(120 * time.Millisecond)
	post := &models.ScheduledPost{
		ID: "externo-due", OwnerID: 1, ChannelID: 100,
		PostData: `{"body":"oi"}`, ScheduleType: "once",
		NextRunAt: time.Now().Add(-time.Second), Status: "pending",
	}
	if err := postRepo.Create(ctx, post); err != nil {
		t.Fatal(err)
	}

	select {
	case id := <-sent:
		if id != post.ID {
			t.Fatalf("enviou %q, esperado %q", id, post.ID)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("scheduler não enxergou item externo (reconciliação/teto de sono falhou)")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("scheduler não encerrou")
	}
}
