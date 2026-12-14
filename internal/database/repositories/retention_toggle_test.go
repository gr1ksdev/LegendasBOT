package repositories

import (
	"context"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"gorm.io/gorm"
)

func retentionTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:retention-"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := db.AutoMigrate(&models.User{}, &models.AutoDeletePost{}, &models.ScheduledPost{},
		&models.Vote{}, &models.CustomEmoji{}, &models.UserEmojiAccess{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

// Toggle atômico devolve o novo valor e revoga sessões (tv+1).
func TestToggleUserFlagAtomicAndRevokes(t *testing.T) {
	db := retentionTestDB(t)
	repo := NewUserRepository(db)
	ctx := context.Background()
	if err := db.Create(&models.User{UserId: 7, TokenVersion: 1}).Error; err != nil {
		t.Fatalf("create: %v", err)
	}
	isAdmin, err := repo.UpdateUserAdmin(ctx, 7)
	if err != nil || !isAdmin {
		t.Fatalf("toggle admin: %v %v", isAdmin, err)
	}
	user, err := repo.GetUserById(ctx, 7)
	if err != nil || !user.IsAdmin || user.TokenVersion != 2 {
		t.Fatalf("após toggle: %+v err=%v", user, err)
	}
	isBlacklisted, err := repo.UpdateUserBlacklist(ctx, 7)
	if err != nil || !isBlacklisted {
		t.Fatalf("toggle blacklist: %v %v", isBlacklisted, err)
	}
	user, _ = repo.GetUserById(ctx, 7)
	if user.TokenVersion != 3 {
		t.Fatalf("tv esperado 3, got %d", user.TokenVersion)
	}
	if _, err := repo.BumpTokenVersion(ctx, 999999); err == nil {
		t.Fatal("bump em usuário inexistente precisa falhar")
	}
}

func TestRetentionDeletesOnlyOldFinished(t *testing.T) {
	db := retentionTestDB(t)
	repo := NewRetentionRepository(db)
	ctx := context.Background()
	old := time.Now().AddDate(0, 0, -100)
	recent := time.Now()

	rows := []models.AutoDeletePost{
		{ChannelID: 1, MessageID: 1, Status: "deleted"},
		{ChannelID: 1, MessageID: 2, Status: "pending"},
		{ChannelID: 1, MessageID: 3, Status: "deleted"},
	}
	for i := range rows {
		if err := db.Create(&rows[i]).Error; err != nil {
			t.Fatalf("create auto_delete: %v", err)
		}
	}
	db.Model(&models.AutoDeletePost{}).Where("message_id IN ?", []int{1, 2}).
		Update("updated_at", old)
	db.Model(&models.AutoDeletePost{}).Where("message_id = ?", 3).Update("updated_at", recent)

	deleted, err := repo.DeleteFinishedAutoDelete(ctx, time.Now().AddDate(0, 0, -90))
	if err != nil || deleted != 1 {
		t.Fatalf("DeleteFinishedAutoDelete: %d %v", deleted, err)
	}
	var remaining int64
	db.Model(&models.AutoDeletePost{}).Count(&remaining)
	if remaining != 2 {
		t.Fatalf("restaram %d, esperado 2 (pending antigo + deleted recente)", remaining)
	}

	// Votes antigos saem, recentes ficam.
	db.Create(&models.Vote{ChatID: 1, MessageID: 1, UserID: 1, Emoji: "a", CreatedAt: old})
	db.Create(&models.Vote{ChatID: 1, MessageID: 2, UserID: 1, Emoji: "a", CreatedAt: recent})
	deleted, err = repo.DeleteOldVotes(ctx, time.Now().AddDate(0, 0, -90))
	if err != nil || deleted != 1 {
		t.Fatalf("DeleteOldVotes: %d %v", deleted, err)
	}
}

func TestEvictCustomEmojisLRU(t *testing.T) {
	db := retentionTestDB(t)
	repo := NewRetentionRepository(db)
	ctx := context.Background()
	now := time.Now()
	oldAccess := now.Add(-time.Hour)
	emojis := []models.CustomEmoji{
		{EmojiID: "legado-sem-acesso"}, // NULL sai primeiro
		{EmojiID: "antigo", LastAccessedAt: &oldAccess},
		{EmojiID: "recente", LastAccessedAt: &now},
	}
	for i := range emojis {
		if err := db.Create(&emojis[i]).Error; err != nil {
			t.Fatalf("create emoji: %v", err)
		}
	}
	db.Create(&models.UserEmojiAccess{UserID: 1, EmojiID: "legado-sem-acesso"})

	evicted, err := repo.EvictCustomEmojis(ctx, 1)
	if err != nil || evicted != 2 {
		t.Fatalf("EvictCustomEmojis: %d %v", evicted, err)
	}
	var left []models.CustomEmoji
	db.Find(&left)
	if len(left) != 1 || left[0].EmojiID != "recente" {
		t.Fatalf("sobrou %+v, esperado só 'recente'", left)
	}
	var accesses int64
	db.Model(&models.UserEmojiAccess{}).Count(&accesses)
	if accesses != 0 {
		t.Fatalf("acessos do emoji evictado restaram: %d", accesses)
	}
}
