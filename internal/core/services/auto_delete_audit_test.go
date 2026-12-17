package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegoapi"
)

type auditDeleter struct{ err error }

func (d auditDeleter) DeleteMessage(context.Context, *telego.DeleteMessageParams) error {
	return d.err
}

func auditAutoDeleteItem(t *testing.T, svc *AutoDeleteService, repo *repositories.AutoDeleteRepository) *models.AutoDeletePost {
	t.Helper()
	item := &models.AutoDeletePost{
		ChannelID: -1001, MessageID: 55,
		DeleteAt: time.Now().Add(-time.Minute), Status: "processing",
	}
	if err := repo.Create(context.Background(), item); err != nil {
		t.Fatal(err)
	}
	return item
}

// A4: falha transitória reagenda com backoff, 429 respeita
// retry_after, "message not found" é sucesso e permanente falha.
func TestAutoDeleteRetryClassification(t *testing.T) {
	ctx := context.Background()

	t.Run("transient retries", func(t *testing.T) {
		mr, svc, repo, _, _ := setupAutoDeleteTest(t)
		defer mr.Close()
		svc.SetMessageDeleter(auditDeleter{err: errors.New("connection reset")})
		item := auditAutoDeleteItem(t, svc, repo)
		before := time.Now()
		svc.deleteSinglePost(ctx, item)
		got, _ := repo.GetByID(ctx, item.ID)
		if got.Status != "pending" || got.RetryCount != 1 || !got.DeleteAt.After(before.Add(30*time.Second)) {
			t.Fatalf("item = %q retry %d delete_at %v, quer pending/1/backoff futuro",
				got.Status, got.RetryCount, got.DeleteAt)
		}
	})

	t.Run("429 waits retry_after", func(t *testing.T) {
		mr, svc, repo, _, _ := setupAutoDeleteTest(t)
		defer mr.Close()
		svc.SetMessageDeleter(auditDeleter{err: &telegoapi.Error{
			ErrorCode:   429,
			Description: "Too Many Requests: retry after 42",
			Parameters:  &telegoapi.ResponseParameters{RetryAfter: 42},
		}})
		item := auditAutoDeleteItem(t, svc, repo)
		before := time.Now()
		svc.deleteSinglePost(ctx, item)
		got, _ := repo.GetByID(ctx, item.ID)
		wait := got.DeleteAt.Sub(before)
		if got.Status != "pending" || wait < 40*time.Second || wait > 50*time.Second {
			t.Fatalf("item = %q espera %v, quer pending com ~42s de retry_after", got.Status, wait)
		}
	})

	t.Run("not found is success", func(t *testing.T) {
		mr, svc, repo, _, _ := setupAutoDeleteTest(t)
		defer mr.Close()
		svc.SetMessageDeleter(auditDeleter{err: &telegoapi.Error{
			ErrorCode:   400,
			Description: "Bad Request: message to delete not found",
		}})
		item := auditAutoDeleteItem(t, svc, repo)
		svc.deleteSinglePost(ctx, item)
		got, _ := repo.GetByID(ctx, item.ID)
		if got.Status != "deleted" {
			t.Fatalf("status = %q, quer deleted (já apagada = sucesso)", got.Status)
		}
	})

	t.Run("permanent fails", func(t *testing.T) {
		mr, svc, repo, _, _ := setupAutoDeleteTest(t)
		defer mr.Close()
		svc.SetMessageDeleter(auditDeleter{err: &telegoapi.Error{
			ErrorCode:   400,
			Description: "Bad Request: message can't be deleted",
		}})
		item := auditAutoDeleteItem(t, svc, repo)
		svc.deleteSinglePost(ctx, item)
		got, _ := repo.GetByID(ctx, item.ID)
		if got.Status != "failed" {
			t.Fatalf("status = %q, quer failed terminal", got.Status)
		}
	})

	t.Run("retries exhausted fails", func(t *testing.T) {
		mr, svc, repo, _, _ := setupAutoDeleteTest(t)
		defer mr.Close()
		svc.SetMessageDeleter(auditDeleter{err: errors.New("connection reset")})
		item := auditAutoDeleteItem(t, svc, repo)
		item.RetryCount = maxAutoDeleteRetries
		svc.deleteSinglePost(ctx, item)
		got, _ := repo.GetByID(ctx, item.ID)
		if got.Status != "failed" {
			t.Fatalf("status = %q, quer failed após esgotar retries", got.Status)
		}
	})
}

// A5: lote só fecha com deleted+failed == enqueued (e enqueued
// final, não -1 de dispatch em andamento).
func TestBroadcastAutoDeleteBatchClosing(t *testing.T) {
	db, _, _ := setupAdminPanelTest(t)
	ctx := context.Background()
	repo := repositories.NewAutoDeleteRepository(db)
	events := NewChannelEventService(repositories.NewChannelEventRepository(db))
	svc := NewAutoDeleteService(repo, nil, nil)
	svc.SetMessageDeleter(auditDeleter{})
	svc.SetChannelEventService(events)

	if err := db.Create(&models.BroadcastBatch{
		ID: "batch-a5", ActorID: 999, Target: "channels", DeleteAfterMinutes: 60, Enqueued: -1,
	}).Error; err != nil {
		t.Fatal(err)
	}
	for _, msgID := range []int{201, 202} {
		if err := svc.ScheduleBroadcastAutoDelete(ctx, "batch-a5", 999, -1001, msgID, 60); err != nil {
			t.Fatal(err)
		}
	}
	var items []models.AutoDeletePost
	if err := db.Order("message_id ASC").Find(&items).Error; err != nil || len(items) != 2 {
		t.Fatalf("items = %d err=%v", len(items), err)
	}
	for i := range items {
		svc.deleteSinglePost(ctx, &items[i])
	}

	countEvents := func() int64 {
		var n int64
		db.Model(&models.ChannelEvent{}).
			Where("source = ? AND event_type = ?", "admin_audit", "broadcast_auto_delete").
			Count(&n)
		return n
	}
	// Dispatch em andamento (enqueued=-1): não fecha.
	if n := countEvents(); n != 0 {
		t.Fatalf("eventos = %d com dispatch em andamento, quer 0", n)
	}
	// Enqueued final maior que deleted+failed (3º job ainda na fila
	// de envio): não fecha.
	if err := db.Model(&models.BroadcastBatch{}).Where("id = ?", "batch-a5").
		Update("enqueued", 3).Error; err != nil {
		t.Fatal(err)
	}
	svc.MaybeRecordBroadcastAutoDelete(ctx, "batch-a5", 999)
	if n := countEvents(); n != 0 {
		t.Fatalf("eventos = %d com deleted+failed < enqueued, quer 0", n)
	}
	// 3º job morreu no envio: entra como failed e fecha a conta.
	if err := svc.RecordBroadcastAutoDeleteFailure(ctx, "batch-a5", 999, -1002, 0, "dead-letter"); err != nil {
		t.Fatal(err)
	}
	if n := countEvents(); n != 1 {
		t.Fatalf("eventos = %d com deleted+failed == enqueued, quer 1", n)
	}
	// Fechamento repetido não duplica o evento.
	svc.MaybeRecordBroadcastAutoDelete(ctx, "batch-a5", 999)
	if n := countEvents(); n != 1 {
		t.Fatalf("eventos = %d após refechar, quer 1", n)
	}
}
