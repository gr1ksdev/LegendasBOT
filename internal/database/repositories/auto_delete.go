package repositories

import (
	"context"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type AutoDeleteRepository struct {
	db *gorm.DB
}

func NewAutoDeleteRepository(db *gorm.DB) *AutoDeleteRepository {
	return &AutoDeleteRepository{db: db}
}

// Create grava a exclusão. Linha de broadcast é idempotente pelo
// índice único (broadcast_id, channel_id, message_id) da migration
// 0021: hook repetido/retry não duplica a linha nem a conta do
// lote — conflito devolve RowsAffected=0 sem erro e item.ID fica 0.
func (r *AutoDeleteRepository) Create(ctx context.Context, item *models.AutoDeletePost) error {
	if item.BroadcastID != "" {
		return r.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(item).Error
	}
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
// com 2+ instâncias, só quem afetar 1 linha apaga a mensagem. Só
// vencido (delete_at <= now): entrada velha na fila Redis não apaga
// antes da hora depois de um retry reagendar. O updated_at explícito
// marca o início do claim para a recuperação de claims presos
// (RecoverStaleClaims) — a tabela não tem processing_at.
func (r *AutoDeleteRepository) ClaimSingle(ctx context.Context, id uint, now time.Time) (bool, error) {
	result := r.db.WithContext(ctx).Model(&models.AutoDeletePost{}).
		Where("id = ? AND status = ? AND delete_at <= ?", id, "pending", now).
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

func (r *AutoDeleteRepository) MarkDeleted(ctx context.Context, id uint, deletedAt time.Time) (bool, error) {
	result := r.db.WithContext(ctx).
		Model(&models.AutoDeletePost{}).
		Where("id = ? AND status IN ?", id, []string{"pending", "processing"}).
		Updates(map[string]interface{}{
			"status":     "deleted",
			"deleted_at": deletedAt,
		})
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

func (r *AutoDeleteRepository) MarkFailed(ctx context.Context, id uint, lastError string) (bool, error) {
	result := r.db.WithContext(ctx).
		Model(&models.AutoDeletePost{}).
		Where("id = ? AND status IN ?", id, []string{"pending", "processing"}).
		Updates(map[string]interface{}{
			"status":     "failed",
			"last_error": lastError,
		})
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

// ScheduleRetry devolve a exclusão a pending com novo delete_at
// (backoff/retry_after) e a tentativa registrada (auditoria A4):
// falha transitória não é mais failed terminal.
func (r *AutoDeleteRepository) ScheduleRetry(ctx context.Context, id uint, lastError string, retryCount int, deleteAt time.Time) (bool, error) {
	result := r.db.WithContext(ctx).
		Model(&models.AutoDeletePost{}).
		Where("id = ? AND status IN ?", id, []string{"pending", "processing"}).
		Updates(map[string]interface{}{
			"status":      "pending",
			"last_error":  lastError,
			"retry_count": retryCount,
			"delete_at":   deleteAt,
		})
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

// BroadcastAutoDeleteCounts resume as exclusões de um lote de
// broadcast: quantas já fecharam (deleted/failed) e quantas ainda
// estão pendentes/processando.
type BroadcastAutoDeleteCounts struct {
	Deleted int64
	Failed  int64
	Pending int64
	// FailedDelete: failed COM message_id (mensagem existiu, a
	// exclusão falhou). FailedSend: failed sem mensagem (envio
	// morreu antes) — não é falha de exclusão.
	FailedDelete int64
	FailedSend   int64
}

func (r *AutoDeleteRepository) BroadcastAutoDeleteCounts(ctx context.Context, broadcastID string) (BroadcastAutoDeleteCounts, error) {
	var out BroadcastAutoDeleteCounts
	rows := []struct {
		Status string
		HasMsg bool
		Total  int64
	}{}
	err := r.db.WithContext(ctx).Model(&models.AutoDeletePost{}).
		Select("status, (message_id > 0) AS has_msg, COUNT(*) AS total").
		Where("broadcast_id = ?", broadcastID).
		Group("status, (message_id > 0)").
		Scan(&rows).Error
	if err != nil {
		return out, err
	}
	for _, row := range rows {
		switch row.Status {
		case "deleted":
			out.Deleted += row.Total
		case "failed":
			out.Failed += row.Total
			if row.HasMsg {
				out.FailedDelete += row.Total
			} else {
				out.FailedSend += row.Total
			}
		default: // pending | processing
			out.Pending += row.Total
		}
	}
	return out, nil
}

// ClaimBroadcastAutoDeleteEvent marca o lote como "evento agregado
// já registrado" atomicamente: só quem afetar 1 linha registra o
// broadcast_auto_delete (2+ instâncias fechando o lote juntas não
// duplicam o evento).
func (r *AutoDeleteRepository) ClaimBroadcastAutoDeleteEvent(ctx context.Context, broadcastID string, now time.Time) (bool, error) {
	result := r.db.WithContext(ctx).Model(&models.BroadcastBatch{}).
		Where("id = ? AND auto_delete_recorded_at IS NULL", broadcastID).
		Updates(map[string]interface{}{"auto_delete_recorded_at": now, "updated_at": now})
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

// GetBroadcastBatch devolve o lote (nil, nil se não existe — ex.:
// job legado ou lote já limpo pela retenção).
func (r *AutoDeleteRepository) GetBroadcastBatch(ctx context.Context, broadcastID string) (*models.BroadcastBatch, error) {
	var batch models.BroadcastBatch
	err := r.db.WithContext(ctx).Where("id = ?", broadcastID).First(&batch).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, err
	}
	return &batch, nil
}
