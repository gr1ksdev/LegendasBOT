package models_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var counter int

func openDB(t *testing.T) *gorm.DB {
	t.Helper()
	counter++
	dsn := fmt.Sprintf("file:models-json-%d?mode=memory&cache=shared", counter)
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("abrir sqlite: %v", err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&models.User{}, &models.Channel{}, &models.DefaultCaption{},
		&models.Separator{}, &models.ChannelEvent{}, &models.ScheduledPost{}, &models.ServerConfig{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return db
}

// Reproduz o bug do Postgres pós-0007: insert com JSON vazio estourava
// 22P02. O hook normaliza para o default de cada coluna.
func TestEmptyJSONNormalizedOnCreate(t *testing.T) {
	db := openDB(t)

	ev := &models.ChannelEvent{ID: "evt-1", ChannelID: -100, Metadata: ""}
	if err := db.Create(ev).Error; err != nil {
		t.Fatalf("criar ChannelEvent vazio: %v", err)
	}
	if ev.Metadata != "{}" {
		t.Fatalf("metadata = %q, quer {}", ev.Metadata)
	}

	ch := &models.Channel{
		ID: -100, Title: "Canal", OwnerID: 42,
		DefaultCaption: &models.DefaultCaption{CaptionID: "cap-1", Entities: ""},
		Separator:      &models.Separator{ID: "sep-1", EmojiEntitiesJSON: "quebrado"},
	}
	if err := db.Create(ch).Error; err != nil {
		t.Fatalf("criar Channel com cascade vazio: %v", err)
	}
	if ch.DefaultCaption.Entities != "[]" || ch.Separator.EmojiEntitiesJSON != "[]" {
		t.Fatalf("cascade não normalizou: entities=%q emoji=%q",
			ch.DefaultCaption.Entities, ch.Separator.EmojiEntitiesJSON)
	}

	sp := &models.ScheduledPost{ID: "sch-1", OwnerID: 42, ChannelID: -100,
		NextRunAt: time.Now(), Status: "pending"}
	if err := db.Create(sp).Error; err != nil {
		t.Fatalf("criar ScheduledPost vazio: %v", err)
	}
	if sp.PostData != "{}" || sp.ScheduleDays != "[]" {
		t.Fatalf("scheduled não normalizou: post_data=%q days=%q", sp.PostData, sp.ScheduleDays)
	}

	cfg := &models.ServerConfig{ID: 1}
	if err := db.Create(cfg).Error; err != nil {
		t.Fatalf("criar ServerConfig vazio: %v", err)
	}
	if cfg.FixedPostBuilderPayload != "{}" {
		t.Fatalf("payload = %q, quer {}", cfg.FixedPostBuilderPayload)
	}
}

func TestValidJSONUntouchedAndUpdateNormalized(t *testing.T) {
	db := openDB(t)
	ev := &models.ChannelEvent{ID: "evt-2", ChannelID: -100, Metadata: `{"a":1}`}
	if err := db.Create(ev).Error; err != nil {
		t.Fatalf("criar válido: %v", err)
	}
	if ev.Metadata != `{"a":1}` {
		t.Fatalf("válido alterado: %q", ev.Metadata)
	}
	ev.Metadata = ""
	if err := db.Save(ev).Error; err != nil {
		t.Fatalf("update vazio: %v", err)
	}
	var got models.ChannelEvent
	if err := db.First(&got, "id = ?", "evt-2").Error; err != nil {
		t.Fatalf("relêr: %v", err)
	}
	if got.Metadata != "{}" {
		t.Fatalf("metadata após update = %q, quer {}", got.Metadata)
	}
}
