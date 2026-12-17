package repositories

import (
	"context"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"gorm.io/gorm"
)

func TestChannelEventRepository_DeleteAll(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to connect database: %v", err)
	}

	if err := db.AutoMigrate(&models.ChannelEvent{}); err != nil {
		t.Fatalf("failed to migrate: %v", err)
	}

	repo := NewChannelEventRepository(db)
	ctx := context.Background()

	// Insert 3 test events
	for i := 1; i <= 3; i++ {
		event := &models.ChannelEvent{
			ID:        string(rune('a' + i)),
			ChannelID: int64(100 + i),
			Source:    "channel_post",
			EventType: "post_received",
			Status:    "success",
		}
		if err := repo.Create(ctx, event); err != nil {
			t.Fatalf("failed to create event: %v", err)
		}
	}

	// Verify count is 3
	events, total, err := repo.List(ctx, ChannelEventFilters{})
	if err != nil {
		t.Fatalf("failed to list events: %v", err)
	}
	if total != 3 || len(events) != 3 {
		t.Fatalf("expected 3 events, got total=%d len=%d", total, len(events))
	}

	// Delete all
	deleted, err := repo.DeleteAll(ctx)
	if err != nil {
		t.Fatalf("failed to delete all events: %v", err)
	}
	if deleted != 3 {
		t.Errorf("expected 3 deleted rows, got %d", deleted)
	}

	// Verify count is 0
	_, totalAfter, err := repo.List(ctx, ChannelEventFilters{})
	if err != nil {
		t.Fatalf("failed to list events after delete: %v", err)
	}
	if totalAfter != 0 {
		t.Errorf("expected 0 events, got %d", totalAfter)
	}
}

func TestChannelEventRepository_DeleteOlderThan(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to connect database: %v", err)
	}

	if err := db.AutoMigrate(&models.ChannelEvent{}); err != nil {
		t.Fatalf("failed to migrate: %v", err)
	}

	repo := NewChannelEventRepository(db)
	ctx := context.Background()

	// Insert old event
	oldEvent := &models.ChannelEvent{
		ID:        "old-1",
		ChannelID: 101,
		Source:    "channel_post",
		EventType: "post_received",
		Status:    "success",
		CreatedAt: time.Now().AddDate(0, 0, -40),
	}
	if err := db.Create(oldEvent).Error; err != nil {
		t.Fatalf("failed to create old event: %v", err)
	}

	// Insert recent event
	recentEvent := &models.ChannelEvent{
		ID:        "recent-1",
		ChannelID: 102,
		Source:    "channel_post",
		EventType: "post_received",
		Status:    "success",
		CreatedAt: time.Now(),
	}
	if err := db.Create(recentEvent).Error; err != nil {
		t.Fatalf("failed to create recent event: %v", err)
	}

	// Delete older than 30 days
	cutoff := time.Now().AddDate(0, 0, -30)
	deleted, err := repo.DeleteOlderThan(ctx, cutoff)
	if err != nil {
		t.Fatalf("failed to delete older events: %v", err)
	}
	if deleted != 1 {
		t.Errorf("expected 1 deleted row, got %d", deleted)
	}

	// Verify only recent event remains
	events, total, err := repo.List(ctx, ChannelEventFilters{})
	if err != nil {
		t.Fatalf("failed to list events: %v", err)
	}
	if total != 1 || len(events) != 1 || events[0].ID != "recent-1" {
		t.Errorf("expected only recent-1 event, got total=%d len=%d", total, len(events))
	}
}

// Filtros do Monitoramento: channelId/ownerId/actorId/eventType/
// source=admin_audit e busca textual numérica casando IDs.
func TestChannelEventRepository_AdminFilters(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.ChannelEvent{}); err != nil {
		t.Fatal(err)
	}
	repo := NewChannelEventRepository(db)
	ctx := context.Background()
	events := []models.ChannelEvent{
		{ID: "a", ChannelID: -1001, OwnerID: 42, ActorID: 7, Source: "channel_post", EventType: "post_failed", Status: "error"},
		{ID: "b", ChannelID: -1002, OwnerID: 43, ActorID: 7, Source: "admin_audit", EventType: "broadcast_auto_delete", Status: "info"},
		{ID: "c", ChannelID: -1001, OwnerID: 42, ActorID: 8, Source: "admin_audit", EventType: "update_alerts", Status: "info"},
	}
	for i := range events {
		if err := repo.Create(ctx, &events[i]); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		name    string
		filters ChannelEventFilters
		want    int64
	}{
		{"channelId", ChannelEventFilters{ChannelID: -1001}, 2},
		{"ownerId", ChannelEventFilters{OwnerID: 43}, 1},
		{"actorId", ChannelEventFilters{ActorID: 7}, 2},
		{"source admin_audit", ChannelEventFilters{Source: "admin_audit"}, 2},
		{"eventType", ChannelEventFilters{EventType: "broadcast_auto_delete"}, 1},
		{"q numérico = channel_id", ChannelEventFilters{Query: "-1002"}, 1},
		{"q numérico = owner_id", ChannelEventFilters{Query: "42"}, 2},
	}
	for _, tc := range cases {
		_, total, err := repo.List(ctx, tc.filters)
		if err != nil || total != tc.want {
			t.Errorf("%s: total=%d err=%v, quer %d", tc.name, total, err, tc.want)
		}
	}
}

// Rollup persiste o dia completo; depois do delete dos brutos, o
// resumo continua vindo do agregado (independente da retenção).
func TestDailySummaryRollupSurvivesRetention(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:rollup-"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&models.ChannelEvent{}, &models.ChannelEventDailySummary{}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	old := time.Now().UTC().AddDate(0, 0, -45)
	events := []models.ChannelEvent{
		{ID: "r1", ChannelID: -1001, Source: "channel_post", EventType: "post_processed", Status: "success"},
		{ID: "r2", ChannelID: -1002, Source: "channel_post", EventType: "post_processed", Status: "success"},
		{ID: "r3", ChannelID: -1001, Source: "channel_post", EventType: "post_failed", Status: "error"},
		{ID: "r4", ChannelID: 0, Source: "admin_audit", EventType: "backup", Status: "info"},
	}
	for i := range events {
		if err := db.Create(&events[i]).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Model(&models.ChannelEvent{}).Where("id = ?", events[i].ID).
			Update("created_at", old).Error; err != nil {
			t.Fatal(err)
		}
	}
	repo := NewChannelEventRepository(db)
	cutoff := time.Now().AddDate(0, 0, -30)
	if _, err := repo.RollupDailySummaries(ctx, cutoff); err != nil {
		t.Fatalf("rollup: %v", err)
	}
	// Segunda passada não sobrescreve com parcial.
	if _, err := repo.DeleteOlderThan(ctx, cutoff); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.RollupDailySummaries(ctx, cutoff); err != nil {
		t.Fatal(err)
	}
	adminRepo := NewAdminPanelRepository(db)
	rows, err := adminRepo.DailySummaries(ctx, time.Now().AddDate(0, 0, -90))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Posts != 2 || rows[0].Errors != 1 || rows[0].ActiveChannels != 2 {
		t.Fatalf("resumo após retenção = %+v, quer posts=2 errors=1 canais=2", rows)
	}
}

// Busca textual trata %/_ como literal, não curinga.
func TestChannelEventSearchEscapesLike(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:like-"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&models.ChannelEvent{}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, ev := range []models.ChannelEvent{
		{ID: "l1", ChannelID: -1, ChannelTitle: "Promo 100% real", Source: "channel_post", EventType: "x", Status: "success"},
		{ID: "l2", ChannelID: -2, ChannelTitle: "Promo 1000 real", Source: "channel_post", EventType: "x", Status: "success"},
	} {
		ev := ev
		if err := db.Create(&ev).Error; err != nil {
			t.Fatal(err)
		}
	}
	repo := NewChannelEventRepository(db)
	events, total, err := repo.List(ctx, ChannelEventFilters{Query: "100%"})
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(events) != 1 || events[0].ID != "l1" {
		t.Fatalf("busca 100%% = %d/%+v, quer só l1", total, events)
	}
}
