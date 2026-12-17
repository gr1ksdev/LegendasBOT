package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// EmojiRepository gerencia acesso aos dados de emoji customizado.
type EmojiRepository struct {
	db *gorm.DB
}

func NewEmojiRepository(db *gorm.DB) *EmojiRepository {
	return &EmojiRepository{db: db}
}

// ── CustomEmoji ──

// GetEmoji busca um emoji pelo ID do Telegram.
func (r *EmojiRepository) GetEmoji(ctx context.Context, emojiID string) (*models.CustomEmoji, error) {
	var emoji models.CustomEmoji
	err := r.db.WithContext(ctx).Where("emoji_id = ?", emojiID).First(&emoji).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &emoji, nil
}

// UpsertEmoji insere ou atualiza o arquivo do emoji.
func (r *EmojiRepository) UpsertEmoji(ctx context.Context, emoji *models.CustomEmoji) error {
	return r.db.WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "emoji_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"file_data", "file_type", "updated_at"}),
		}).
		Create(emoji).Error
}

// DeleteEmoji remove um emoji do cache.
func (r *EmojiRepository) DeleteEmoji(ctx context.Context, emojiID string) error {
	return r.db.WithContext(ctx).Delete(&models.CustomEmoji{EmojiID: emojiID}).Error
}

// ── UserEmojiAccess ──

// GrantAccess concede acesso de um usuário a um emoji.
func (r *EmojiRepository) GrantAccess(ctx context.Context, userID int64, emojiID string) error {
	access := models.UserEmojiAccess{
		UserID:  userID,
		EmojiID: emojiID,
	}
	return r.db.WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "user_id"}, {Name: "emoji_id"}},
			DoNothing: true, // se já existe, ignora
		}).
		Create(&access).Error
}

// HasAccess verifica se um usuário tem acesso a um emoji.
func (r *EmojiRepository) HasAccess(ctx context.Context, userID int64, emojiID string) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).
		Model(&models.UserEmojiAccess{}).
		Where("user_id = ? AND emoji_id = ?", userID, emojiID).
		Count(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// RevokeAccess remove acesso de um usuário a um emoji.
func (r *EmojiRepository) RevokeAccess(ctx context.Context, userID int64, emojiID string) error {
	return r.db.WithContext(ctx).
		Where("user_id = ? AND emoji_id = ?", userID, emojiID).
		Delete(&models.UserEmojiAccess{}).Error
}

// RevokeAllAccess remove todo acesso de um usuário (útil se desativar conta).
func (r *EmojiRepository) RevokeAllAccess(ctx context.Context, userID int64) error {
	return r.db.WithContext(ctx).
		Where("user_id = ?", userID).
		Delete(&models.UserEmojiAccess{}).Error
}

// GetAccessedEmojiIDs retorna todos os emoji-ids que um usuário tem acesso.
func (r *EmojiRepository) GetAccessedEmojiIDs(ctx context.Context, userID int64) ([]string, error) {
	var ids []string
	err := r.db.WithContext(ctx).
		Model(&models.UserEmojiAccess{}).
		Where("user_id = ?", userID).
		Pluck("emoji_id", &ids).Error
	if err != nil {
		return nil, err
	}
	return ids, nil
}

// CountUserEmojiAccess conta quantos emojis o usuário já acessou
// (teto por usuário no service).
func (r *EmojiRepository) CountUserEmojiAccess(ctx context.Context, userID int64) (int64, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&models.UserEmojiAccess{}).
		Where("user_id = ?", userID).Count(&count).Error
	return count, err
}

// TouchEmoji marca o último acesso (LRU da eviction). Best-effort:
// erro aqui não pode derrubar a entrega do emoji.
func (r *EmojiRepository) TouchEmoji(ctx context.Context, emojiID string, now time.Time) {
	_ = r.db.WithContext(ctx).Model(&models.CustomEmoji{}).
		Where("emoji_id = ?", emojiID).
		Update("last_accessed_at", now).Error
}

// GrantAccessIfUnderLimit concede acesso respeitando o teto por
// usuário atomicamente: advisory lock por usuário + contagem +
// inserção na mesma transação. O count-then-grant solto no
// service estourava o teto sob concorrência (duas requisições
// contavam 499 e ambas concediam). Acesso já existente devolve
// true sem contar de novo; teto atingido devolve false.
func (r *EmojiRepository) GrantAccessIfUnderLimit(ctx context.Context, userID int64, emojiID string, limit int) (bool, error) {
	granted := false
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := AdvisoryLock(tx, fmt.Sprintf("emoji-access:user:%d", userID)); err != nil {
			return err
		}
		var existing int64
		if err := tx.Model(&models.UserEmojiAccess{}).
			Where("user_id = ? AND emoji_id = ?", userID, emojiID).Count(&existing).Error; err != nil {
			return err
		}
		if existing > 0 {
			granted = true
			return nil
		}
		var count int64
		if err := tx.Model(&models.UserEmojiAccess{}).
			Where("user_id = ?", userID).Count(&count).Error; err != nil {
			return err
		}
		if count >= int64(limit) {
			return nil
		}
		access := models.UserEmojiAccess{UserID: userID, EmojiID: emojiID}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "user_id"}, {Name: "emoji_id"}},
			DoNothing: true,
		}).Create(&access).Error; err != nil {
			return err
		}
		granted = true
		return nil
	})
	return granted, err
}
