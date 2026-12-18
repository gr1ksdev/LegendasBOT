package repositories

import (
	"context"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"gorm.io/gorm"
)

// RetentionRepository apaga histórico finalizado acima da retenção
// (auditoria Pacote 2, M3/médios de memória). Só status terminais e
// idade: nada pendente/processing é tocado.
type RetentionRepository struct {
	db *gorm.DB
}

func NewRetentionRepository(db *gorm.DB) *RetentionRepository {
	return &RetentionRepository{db: db}
}

// DeleteFinishedAutoDelete apaga auto_delete_posts deleted/failed
// antigos (por updated_at).
func (r *RetentionRepository) DeleteFinishedAutoDelete(ctx context.Context, cutoff time.Time) (int64, error) {
	return deleteInBatches(ctx, r.db, &models.AutoDeletePost{},
		"status IN ? AND updated_at < ?", []string{"deleted", "failed"}, cutoff)
}

// DeleteFinishedScheduled apaga scheduled_posts sent/cancelled/failed
// antigos. Recorrente ativo volta para pending após enviar, então
// sent antigo é histórico de verdade.
func (r *RetentionRepository) DeleteFinishedScheduled(ctx context.Context, cutoff time.Time) (int64, error) {
	return deleteInBatches(ctx, r.db, &models.ScheduledPost{},
		"status IN ? AND updated_at < ?", []string{"sent", "cancelled", "failed"}, cutoff)
}

// DeleteOldVotes apaga votos antigos (1 linha por voto, sem uso após
// a mensagem sair de circulação).
func (r *RetentionRepository) DeleteOldVotes(ctx context.Context, cutoff time.Time) (int64, error) {
	return deleteInBatches(ctx, r.db, &models.Vote{}, "created_at < ?", cutoff)
}

// DeleteOldBroadcastBatches apaga lotes de broadcast antigos já
// fechados (evento de exclusão registrado ou sem exclusão
// automática): tabela nova sem retenção crescia para sempre.
func (r *RetentionRepository) DeleteOldBroadcastBatches(ctx context.Context, cutoff time.Time) (int64, error) {
	// id é text (uuid): lote por IDs via deleteInBatches serve igual.
	return deleteInBatches(ctx, r.db, &models.BroadcastBatch{}, "created_at < ?", cutoff)
}

// DeleteOldBroadcastJobOutcomes apaga claims de desfecho antigos
// (mesma retenção dos lotes: depois disso nenhum ack/replay volta).
func (r *RetentionRepository) DeleteOldBroadcastJobOutcomes(ctx context.Context, cutoff time.Time) (int64, error) {
	return deleteInBatches(ctx, r.db, &models.BroadcastJobOutcomeRecord{}, "created_at < ?", cutoff)
}

// DeleteOldAlertStates apaga estados de alerta vencidos (cooldown
// máximo é de horas; chave de resumo é por dia).
func (r *RetentionRepository) DeleteOldAlertStates(ctx context.Context, cutoff time.Time) (int64, error) {
	res := r.db.WithContext(ctx).Where("last_sent_at < ?", cutoff).Delete(&models.AdminAlertState{})
	return res.RowsAffected, res.Error
}

// EvictCustomEmojis mantém no máximo maxCount emojis no cache do
// banco, apagando os menos acessados (last_accessed_at NULL = legado,
// sai primeiro). Acessos de usuário aos apagados também saem; o emoji
// pode ser baixado de novo sob demanda. Retorna quantos saíram.
func (r *RetentionRepository) EvictCustomEmojis(ctx context.Context, maxCount int) (int64, error) {
	if maxCount <= 0 {
		return 0, nil
	}
	var total int64
	if err := r.db.WithContext(ctx).Model(&models.CustomEmoji{}).Count(&total).Error; err != nil {
		return 0, err
	}
	excess := total - int64(maxCount)
	if excess <= 0 {
		return 0, nil
	}
	var ids []string
	err := r.db.WithContext(ctx).Model(&models.CustomEmoji{}).
		Order("last_accessed_at ASC NULLS FIRST, created_at ASC").
		Limit(int(excess)).
		Pluck("emoji_id", &ids).Error
	if err != nil {
		// SQLite antigo sem NULLS FIRST: NULL ordena primeiro no ASC
		// por padrão nos dois dialetos.
		err = r.db.WithContext(ctx).Model(&models.CustomEmoji{}).
			Order("last_accessed_at ASC, created_at ASC").
			Limit(int(excess)).
			Pluck("emoji_id", &ids).Error
		if err != nil {
			return 0, err
		}
	}
	if len(ids) == 0 {
		return 0, nil
	}
	var deleted int64
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("emoji_id IN ?", ids).Delete(&models.UserEmojiAccess{}).Error; err != nil {
			return err
		}
		res := tx.Where("emoji_id IN ?", ids).Delete(&models.CustomEmoji{})
		deleted = res.RowsAffected
		return res.Error
	})
	return deleted, err
}
