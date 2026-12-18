package services

import (
	"context"
	"testing"

	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
)

// Lote sempre criado (sem exclusão automática), contadores por
// desfecho final, fechamento com finished_at/status e UM evento
// broadcast_finished; inalcançável marca o usuário e entrega
// limpa a marca.
func TestBroadcastBatchLifecycleCountersAndFinishEvent(t *testing.T) {
	db, _, svc := setupAdminPanelTest(t)
	ctx := context.Background()
	svc.SetChannelEventService(NewChannelEventService(repositories.NewChannelEventRepository(db)))
	if err := db.Create(&models.User{UserId: 42, FirstName: "Bloqueou"}).Error; err != nil {
		t.Fatal(err)
	}

	batch := &models.BroadcastBatch{ID: "lote-1", ActorID: 999, Target: "users"}
	if err := svc.StartBroadcastBatch(ctx, batch); err != nil {
		t.Fatal(err)
	}
	if err := svc.CompleteBroadcastDispatch(ctx, "lote-1", 999, 5, 4, 1); err != nil {
		t.Fatal(err)
	}

	svc.RecordBroadcastJobOutcome(ctx, "job-10", "lote-1", 999, 10, repositories.BroadcastOutcomeSent, false)
	svc.RecordBroadcastJobOutcome(ctx, "job-42", "lote-1", 999, 42, repositories.BroadcastOutcomeUnreachable, false)
	svc.RecordBroadcastJobOutcome(ctx, "job-11", "lote-1", 999, 11, repositories.BroadcastOutcomeFailed, false)

	var got models.BroadcastBatch
	if err := db.Where("id = ?", "lote-1").First(&got).Error; err != nil {
		t.Fatal(err)
	}
	if got.Status != "running" || got.FinishedAt != nil || got.Pending() != 1 {
		t.Fatalf("lote deveria estar running com 1 pendente: %+v", got)
	}
	var user models.User
	if err := db.Where("user_id = ?", 42).First(&user).Error; err != nil {
		t.Fatal(err)
	}
	if user.BroadcastUnreachableAt == nil {
		t.Fatal("usuário não marcado inalcançável")
	}

	// Último desfecho fecha o lote e registra o evento uma vez só
	// (fechar de novo não duplica).
	svc.RecordBroadcastJobOutcome(ctx, "job-12", "lote-1", 999, 12, repositories.BroadcastOutcomeDiscarded, false)
	svc.FinishBroadcastBatchIfDone(ctx, "lote-1", 999)
	if err := db.Where("id = ?", "lote-1").First(&got).Error; err != nil {
		t.Fatal(err)
	}
	if got.Status != "finished" || got.FinishedAt == nil || got.Pending() != 0 {
		t.Fatalf("lote não fechou: %+v", got)
	}
	if got.Total != 5 || got.Enqueued != 4 || got.Sent != 1 || got.Failed != 1 ||
		got.Unreachable != 1 || got.Discarded != 1 || got.DispatchDiscarded != 1 {
		t.Fatalf("contadores errados: %+v", got)
	}
	var events int64
	db.Model(&models.ChannelEvent{}).
		Where("source = ? AND event_type = ?", "admin_audit", "broadcast_finished").
		Count(&events)
	if events != 1 {
		t.Fatalf("eventos broadcast_finished = %d, quer 1", events)
	}

	// Entrega em massa NÃO limpa; entrega direta limpa a marca.
	svc.RecordBroadcastJobOutcome(ctx, "job-massa", "", 999, 42, repositories.BroadcastOutcomeSent, false)
	user = models.User{}
	if err := db.Where("user_id = ?", 42).First(&user).Error; err != nil {
		t.Fatal(err)
	}
	if user.BroadcastUnreachableAt == nil {
		t.Fatal("entrega em massa limpou a marca de inalcançável")
	}
	svc.RecordBroadcastJobOutcome(ctx, "job-direto", "", 999, 42, repositories.BroadcastOutcomeSent, true)
	user = models.User{}
	if err := db.Where("user_id = ?", 42).First(&user).Error; err != nil {
		t.Fatal(err)
	}
	if user.BroadcastUnreachableAt != nil {
		t.Fatal("marca de inalcançável não foi limpa na entrega")
	}

	// Listagem devolve o lote.
	batches, err := svc.ListBroadcastBatches(ctx, 20)
	if err != nil || len(batches) != 1 || batches[0].ID != "lote-1" {
		t.Fatalf("listagem = %+v err=%v", batches, err)
	}
}

// Lote com enqueued=0 (todos descartados no dispatch) fecha no
// próprio CompleteBroadcastDispatch.
func TestBroadcastBatchEmptyDispatchFinishes(t *testing.T) {
	db, _, svc := setupAdminPanelTest(t)
	ctx := context.Background()
	if err := svc.StartBroadcastBatch(ctx, &models.BroadcastBatch{
		ID: "lote-vazio", ActorID: 999, Target: "users",
	}); err != nil {
		t.Fatal(err)
	}
	if err := svc.CompleteBroadcastDispatch(ctx, "lote-vazio", 999, 3, 0, 3); err != nil {
		t.Fatal(err)
	}
	var got models.BroadcastBatch
	if err := db.Where("id = ?", "lote-vazio").First(&got).Error; err != nil {
		t.Fatal(err)
	}
	if got.Status != "finished" || got.FinishedAt == nil || got.Pending() != 0 {
		t.Fatalf("lote vazio não fechou: %+v", got)
	}
}
