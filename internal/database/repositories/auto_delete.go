package repositories

import (
	"context"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"gorm.io/gorm"
)

type AutoDeleteRepository struct {
	db *gorm.DB
}

func NewAutoDeleteRepository(db *gorm.DB) *AutoDeleteRepository {
	return &AutoDeleteRepository{db: db}
}

func (r *AutoDeleteRepository) Create(ctx context.Context, item *models.AutoDeletePost) error {
	return r.db.WithContext(ctx).Create(item).Error
}

func (r *AutoDeleteRepository) GetAllPending(ctx context.Context) ([]models.AutoDeletePost, error) {
	var posts []models.AutoDeletePost
	err := r.db.WithContext(ctx).
		Where("status = ?", "pending").
		Order("delete_at ASC").
		Find(&posts).Error
	return posts, err
}

func (r *AutoDeleteRepository) GetByID(ctx context.Context, id uint) (*models.AutoDeletePost, error) {
	var item models.AutoDeletePost
	err := r.db.WithContext(ctx).
		Where("id = ?", id).
		First(&item).Error
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (r *AutoDeleteRepository) GetDuePosts(ctx context.Context, now time.Time) ([]models.AutoDeletePost, error) {
	var posts []models.AutoDeletePost
	err := r.db.WithContext(ctx).
		Where("status = 'pending' AND delete_at <= ?", now).
		Order("delete_at ASC").
		Limit(50).
		Find(&posts).Error
	return posts, err
}

// ClaimSingle tenta o claim atômico de um auto-delete (pending →
// processing), mesmo padrão do ScheduledPostRepository.ClaimSingle:
// com 2+ instâncias, só quem afetar 1 linha apaga a mensagem. O
// updated_at explícito marca o início do claim para a recuperação de
// claims presos (RecoverStaleClaims) — a tabela não tem processing_at.
func (r *AutoDeleteRepository) ClaimSingle(ctx context.Context, id uint, now time.Time) (bool, error) {
	result := r.db.WithContext(ctx).Model(&models.AutoDeletePost{}).
		Where("id = ? AND status = ?", id, "pending").
		Updates(map[string]interface{}{"status": "processing", "updated_at": now})
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

// RecoverStaleClaims devolve a pending auto-deletes reivindicados por
// uma instância que morreu antes de concluir a exclusão.
func (r *AutoDeleteRepository) RecoverStaleClaims(ctx context.Context, before time.Time) error {
	return r.db.WithContext(ctx).Model(&models.AutoDeletePost{}).
		Where("status = ? AND updated_at < ?", "processing", before).
		Update("status", "pending").Error
}

func (r *AutoDeleteRepository) MarkDeleted(ctx context.Context, id uint, deletedAt time.Time) error {
	return r.db.WithContext(ctx).
		Model(&models.AutoDeletePost{}).
		Where("id = ? AND status IN ?", id, []string{"pending", "processing"}).
		Updates(map[string]interface{}{
			"status":     "deleted",
			"deleted_at": deletedAt,
		}).Error
}

func (r *AutoDeleteRepository) MarkFailed(ctx context.Context, id uint, lastError string) error {
	return r.db.WithContext(ctx).
		Model(&models.AutoDeletePost{}).
		Where("id = ? AND status IN ?", id, []string{"pending", "processing"}).
		Updates(map[string]interface{}{
			"status":     "failed",
			"last_error": lastError,
		}).Error
}
