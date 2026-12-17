package main

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/leirbagxis/FreddyBot/internal/core/services"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Ensaio de restore local: gera o pacote essencial de um banco
// semeado, importa num banco novo e confere as contagens — o
// caminho completo que docs/BACKUP-RESTORE.md manda ensaiar.
func TestEssentialBackupRestoreRoundTrip(t *testing.T) {
	open := func(name string) *gorm.DB {
		dsn := fmt.Sprintf("file:%s-%d?mode=memory&cache=shared", name, time.Now().UnixNano())
		db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
		if err != nil {
			t.Fatal(err)
		}
		sqlDB, _ := db.DB()
		sqlDB.SetMaxOpenConns(1)
		return db
	}
	src := open("restore-src")
	if err := src.AutoMigrate(
		&models.User{}, &models.Channel{}, &models.ChannelEvent{}, &models.Button{},
		&models.DefaultCaption{}, &models.MessagePermission{}, &models.ButtonsPermission{},
		&models.Separator{}, &models.CustomCaption{}, &models.CustomCaptionButton{},
		&models.UserPostTemplate{}, &models.UserCaptionTemplate{}, &models.UserCaptionTemplateButton{},
		&models.ServerConfig{}, &models.AdminAlertConfig{}, &models.AdminAlertState{},
		&models.AdminBackupRecord{}, &models.BroadcastBatch{}, &models.AutoDeletePost{},
		&models.ScheduledPost{}, &models.Vote{}, &models.UserEmojiAccess{}, &models.CustomEmoji{},
		&models.ChannelEventDailySummary{},
	); err != nil {
		t.Fatal(err)
	}
	seed := []any{
		&models.User{UserId: 42, FirstName: "Gabriel"},
		&models.Channel{ID: -1001, Title: "Canal", OwnerID: 42},
		&models.DefaultCaption{CaptionID: "cap1", OwnerChannelID: -1001, Caption: "legenda"},
		&models.MessagePermission{MessagePermissionID: "mp1", OwnerCaptionID: "cap1"},
		&models.ButtonsPermission{ButtonsPermissionID: "bp1", OwnerCaptionID: "cap1"},
		&models.ScheduledPost{ID: "sch1", OwnerID: 42, ChannelID: -1001, Status: "processing", NextRunAt: time.Now()},
		&models.AutoDeletePost{ChannelID: -1001, MessageID: 7, Status: "pending", DeleteAt: time.Now().Add(time.Hour)},
		&models.Vote{ChatID: -1001, MessageID: 7, UserID: 42, Emoji: "🔥"},
		&models.UserEmojiAccess{UserID: 42, EmojiID: "123456"},
	}
	for _, row := range seed {
		if err := src.Create(row).Error; err != nil {
			t.Fatalf("seed %T: %v", row, err)
		}
	}

	svc := services.NewAdminPanelService(repositories.NewAdminPanelRepository(src), nil, nil)
	_, content, releaseBackup, err := svc.BuildEssentialBackup(context.Background())
	if err != nil {
		t.Fatalf("build backup: %v", err)
	}
	defer releaseBackup()
	if version, err := services.VerifyEssentialBackup(content); err != nil || version != 2 {
		t.Fatalf("verify: version=%d err=%v", version, err)
	}
	// Adulteração quebra o checksum.
	tampered := append([]byte(nil), content...)
	for i, b := range tampered {
		if b == 'G' { // Gabriel -> Xabriel
			tampered[i] = 'X'
			break
		}
	}
	if _, err := services.VerifyEssentialBackup(tampered); err == nil {
		t.Fatal("pacote adulterado passou na verificação")
	}

	var pkg essentialPackage
	if err := json.Unmarshal(content, &pkg); err != nil {
		t.Fatal(err)
	}
	dst := open("restore-dst")
	if err := importPackage(dst, &pkg); err != nil {
		t.Fatalf("import: %v", err)
	}
	counts := map[string]any{
		"users": &models.User{}, "channels": &models.Channel{},
		"message_permissions": &models.MessagePermission{},
		"buttons_permissions": &models.ButtonsPermission{},
		"scheduled_posts":     &models.ScheduledPost{},
		"auto_delete_posts":   &models.AutoDeletePost{},
		"votes":               &models.Vote{},
		"user_emoji_access":   &models.UserEmojiAccess{},
	}
	for name, model := range counts {
		var n int64
		if err := dst.Model(model).Count(&n).Error; err != nil || n != 1 {
			t.Errorf("%s: count=%d err=%v, quer 1", name, n, err)
		}
	}
	// processing volta para pending no restore.
	var sch models.ScheduledPost
	if err := dst.First(&sch, "id = ?", "sch1").Error; err != nil {
		t.Fatal(err)
	}
	if sch.Status != "pending" {
		t.Errorf("scheduled status = %q, quer pending", sch.Status)
	}
	// Segundo import no mesmo banco é recusado (não vazio).
	if err := importPackage(dst, &pkg); err == nil {
		t.Fatal("import em banco não-vazio deveria recusar")
	}
}
