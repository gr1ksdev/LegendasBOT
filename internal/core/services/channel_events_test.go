package services

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/glebarez/sqlite"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
	"github.com/leirbagxis/FreddyBot/internal/metrics"
	"gorm.io/gorm"
)

func TestChannelEventService_DeleteAll(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to connect database: %v", err)
	}

	if err := db.AutoMigrate(&models.ChannelEvent{}, &models.ChannelEventDailySummary{}); err != nil {
		t.Fatalf("failed to migrate: %v", err)
	}

	repo := repositories.NewChannelEventRepository(db)
	svc := NewChannelEventService(repo)
	ctx := context.Background()

	// Insert events via Record
	svc.Record(ctx, ChannelEventRecordInput{
		ChannelID: 1001,
		Source:    ChannelEventSourceChannelPost,
		EventType: "post_received",
		Status:    ChannelEventStatusSuccess,
	})
	svc.Record(ctx, ChannelEventRecordInput{
		ChannelID: 1002,
		Source:    ChannelEventSourcePostBuilder,
		EventType: "postbuilder_saved",
		Status:    ChannelEventStatusSuccess,
	})

	svc.Flush() // Record é assíncrono: espera o worker gravar

	// Verify events exist
	list, err := svc.ListAdmin(ctx, ChannelEventListFilters{})
	if err != nil {
		t.Fatalf("failed to list events: %v", err)
	}
	if list.Total != 2 {
		t.Fatalf("expected 2 events, got %d", list.Total)
	}

	// Delete all
	deleted, err := svc.DeleteAll(ctx)
	if err != nil {
		t.Fatalf("failed to delete all: %v", err)
	}
	if deleted != 2 {
		t.Errorf("expected 2 deleted rows, got %d", deleted)
	}

	// Verify list is empty
	listAfter, err := svc.ListAdmin(ctx, ChannelEventListFilters{})
	if err != nil {
		t.Fatalf("failed to list after delete: %v", err)
	}
	if listAfter.Total != 0 {
		t.Errorf("expected 0 events, got %d", listAfter.Total)
	}
}

func TestChannelEventService_CleanupOld(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to connect database: %v", err)
	}

	if err := db.AutoMigrate(&models.ChannelEvent{}, &models.ChannelEventDailySummary{}); err != nil {
		t.Fatalf("failed to migrate: %v", err)
	}

	repo := repositories.NewChannelEventRepository(db)
	svc := NewChannelEventService(repo)
	ctx := context.Background()

	// Insert old event directly into db
	oldEvent := &models.ChannelEvent{
		ID:        "evt-old",
		ChannelID: 1001,
		Source:    "channel_post",
		EventType: "post_received",
		Status:    "success",
		CreatedAt: time.Now().AddDate(0, 0, -45),
	}
	db.Create(oldEvent)

	// Insert recent event
	svc.Record(ctx, ChannelEventRecordInput{
		ChannelID: 1002,
		Source:    ChannelEventSourceChannelPost,
		EventType: "post_received",
		Status:    ChannelEventStatusSuccess,
	})

	svc.Flush()

	// Cleanup with 30 days retention
	svc.CleanupOld(ctx, 30)

	// Verify only recent remains
	list, err := svc.ListAdmin(ctx, ChannelEventListFilters{})
	if err != nil {
		t.Fatalf("failed to list: %v", err)
	}
	if list.Total != 1 {
		t.Errorf("expected 1 event, got %d", list.Total)
	}
}

func TestChannelEventService_LogsDisabled(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to connect database: %v", err)
	}

	if err := db.AutoMigrate(&models.ChannelEvent{}); err != nil {
		t.Fatalf("failed to migrate: %v", err)
	}

	repo := repositories.NewChannelEventRepository(db)
	enabled := false
	svc := NewChannelEventService(repo, func(context.Context) bool { return enabled })
	ctx := context.Background()

	// Tentativa de registro com logs desativados
	svc.Record(ctx, ChannelEventRecordInput{
		ChannelID: 1001,
		Source:    ChannelEventSourceChannelPost,
		EventType: "post_received",
		Status:    ChannelEventStatusSuccess,
	})

	svc.Flush()
	list, err := svc.ListAdmin(ctx, ChannelEventListFilters{})
	if err != nil {
		t.Fatalf("failed to list: %v", err)
	}
	if list.Total != 0 {
		t.Errorf("expected 0 events when logs disabled, got %d", list.Total)
	}

	// Ativa logs dinamicamente
	enabled = true
	svc.Record(ctx, ChannelEventRecordInput{
		ChannelID: 1001,
		Source:    ChannelEventSourceChannelPost,
		EventType: "post_received",
		Status:    ChannelEventStatusSuccess,
	})

	svc.Flush()
	list, err = svc.ListAdmin(ctx, ChannelEventListFilters{})
	if err != nil {
		t.Fatalf("failed to list: %v", err)
	}
	if list.Total != 1 {
		t.Errorf("expected 1 event when logs enabled, got %d", list.Total)
	}
}

// Record não pode bloquear o job: com o worker ocupado e a fila
// cheia, o evento excedente é descartado (com métrica) e o Record
// retorna na hora; os demais são gravados pelo worker.
func TestChannelEventService_RecordAsyncDropWhenFull(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to connect database: %v", err)
	}
	if err := db.AutoMigrate(&models.ChannelEvent{}); err != nil {
		t.Fatalf("failed to migrate: %v", err)
	}

	release := make(chan struct{})
	entered := make(chan struct{}, 1)
	var once sync.Once
	svc := NewChannelEventService(repositories.NewChannelEventRepository(db),
		func(context.Context) bool {
			once.Do(func() {
				entered <- struct{}{}
				<-release // segura o worker na primeira gravação
			})
			return true
		})
	svc.queue = make(chan queuedChannelEvent, 1) // fila mínima p/ o teste
	ctx := context.Background()
	input := ChannelEventRecordInput{
		ChannelID: 1001,
		Source:    ChannelEventSourceChannelPost,
		EventType: "post_received",
		Status:    ChannelEventStatusInfo,
	}

	svc.Record(ctx, input) // worker pega e bloqueia
	<-entered
	svc.Record(ctx, input) // enche o buffer (1)

	done := make(chan struct{})
	go func() {
		svc.Record(ctx, input) // fila cheia: drop, sem bloquear
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Record bloqueou com a fila cheia")
	}

	close(release)
	svc.Flush()

	list, err := svc.ListAdmin(ctx, ChannelEventListFilters{})
	if err != nil {
		t.Fatalf("failed to list: %v", err)
	}
	if list.Total != 2 {
		t.Fatalf("expected 2 events written by worker (1 dropped), got %d", list.Total)
	}
	if out := metrics.Default.Render(); !strings.Contains(out, `channel_events_dropped_total{reason="queue_full"}`) {
		t.Errorf("métrica de drop ausente:\n%s", out)
	}
}

// Auditoria é síncrona (não passa pela fila) e o Shutdown drena os
// eventos assíncronos pendentes antes de fechar.
func TestChannelEventService_AuditSyncAndShutdownDrains(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to connect database: %v", err)
	}
	if err := db.AutoMigrate(&models.ChannelEvent{}); err != nil {
		t.Fatalf("failed to migrate: %v", err)
	}
	svc := NewChannelEventService(repositories.NewChannelEventRepository(db))
	ctx := context.Background()

	svc.RecordAdminAudit(ctx, 777, "test_action", "user:1", nil)
	list, err := svc.ListAdmin(ctx, ChannelEventListFilters{})
	if err != nil {
		t.Fatalf("failed to list: %v", err)
	}
	if list.Total != 1 {
		t.Fatalf("auditoria deveria estar gravada na hora (síncrona), total=%d", list.Total)
	}

	svc.Record(ctx, ChannelEventRecordInput{
		ChannelID: 1001,
		Source:    ChannelEventSourceChannelPost,
		EventType: "post_processed",
		Status:    ChannelEventStatusSuccess,
	})
	shutdownCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	svc.Shutdown(shutdownCtx)

	list, err = svc.ListAdmin(ctx, ChannelEventListFilters{})
	if err != nil {
		t.Fatalf("failed to list after shutdown: %v", err)
	}
	if list.Total != 2 {
		t.Fatalf("Shutdown deveria drenar a fila, total=%d", list.Total)
	}

	// Depois do shutdown, Record descarta sem bloquear nem gravar.
	svc.Record(ctx, ChannelEventRecordInput{
		ChannelID: 1001,
		Source:    ChannelEventSourceChannelPost,
		EventType: "post_processed",
		Status:    ChannelEventStatusSuccess,
	})
	list, _ = svc.ListAdmin(ctx, ChannelEventListFilters{})
	if list.Total != 2 {
		t.Fatalf("Record pós-shutdown não deveria gravar, total=%d", list.Total)
	}
}

func TestTruncateMetadataJSONValid(t *testing.T) {
	big := `{"texto":"` + strings.Repeat("áé🎉", 5000) + `"}`
	out := truncateMetadataJSON(big, maxChannelEventMetadataLen)
	if len(out) > maxChannelEventMetadataLen {
		t.Fatalf("metadata acima do teto: %d bytes", len(out))
	}
	if !json.Valid([]byte(out)) {
		t.Fatalf("metadata truncada não é JSON válido: %.80q", out)
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["truncated"] != true {
		t.Fatalf("sem marca de truncamento: %v", decoded["truncated"])
	}
	if got := truncateMetadataJSON(`{"a":1}`, 100); got != `{"a":1}` {
		t.Fatalf("metadata curta alterada: %s", got)
	}
	if got := truncateUTF8(strings.Repeat("á", 10), 5); len(got) > 5 || !utf8.ValidString(got) {
		t.Fatalf("truncateUTF8 partiu rune: %q", got)
	}
}
