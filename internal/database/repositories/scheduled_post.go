package repositories

import (
	"context"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"gorm.io/gorm"
)

type ScheduledPostRepository struct {
	db *gorm.DB
}

func NewScheduledPostRepository(db *gorm.DB) *ScheduledPostRepository {
	return &ScheduledPostRepository{db: db}
}

func (r *ScheduledPostRepository) Create(ctx context.Context, post *models.ScheduledPost) error {
	return r.db.WithContext(ctx).Create(post).Error
}

func (r *ScheduledPostRepository) GetByID(ctx context.Context, id string) (*models.ScheduledPost, error) {
	var post models.ScheduledPost
	err := r.db.WithContext(ctx).Where("id = ?", id).First(&post).Error
	if err != nil {
		return nil, err
	}
	return &post, nil
}

func (r *ScheduledPostRepository) GetByOwner(ctx context.Context, ownerID int64) ([]models.ScheduledPost, error) {
	var posts []models.ScheduledPost
	err := r.db.WithContext(ctx).
		Where("owner_id = ? AND status IN ('pending', 'paused')", ownerID).
		Order("next_run_at ASC").
		Find(&posts).Error
	return posts, err
}

func (r *ScheduledPostRepository) GetDuePosts(ctx context.Context, now time.Time) ([]models.ScheduledPost, error) {
	var posts []models.ScheduledPost
	err := r.db.WithContext(ctx).
		Where("status = 'pending' AND next_run_at <= ?", now).
		Order("next_run_at ASC, queue_position ASC, created_at ASC, id ASC").
		Limit(10).
		Find(&posts).Error
	return posts, err
}

// GetAllPending retorna apenas ID e NextRunAt de todos os agendamentos pendentes (usado para reconstruir a fila Redis no startup).
func (r *ScheduledPostRepository) GetAllPending(ctx context.Context) ([]models.ScheduledPost, error) {
	var posts []models.ScheduledPost
	err := r.db.WithContext(ctx).
		Select("id, next_run_at").
		Where("status = ?", "pending").
		Order("next_run_at ASC").
		Find(&posts).Error
	return posts, err
}

// claimableWhere é a guarda do claim atômico: só pending vencido
// (next_run_at <= now — item adiado/editado não dispara pela entrada
// velha na fila Redis). Tipo queue não tem guarda de cabeça: cada
// post envia no horário agendado dele e item pausado é pulado sem
// travar os seguintes (decisão de Gabriel, 2026-12-17). A ordem
// entre ativos vencidos juntos vem de GetDuePosts
// (next_run_at, queue_position).
const claimableWhere = "id = ? AND status = 'pending' AND next_run_at <= ?"

// ClaimSingle tenta fazer o claim atômico de um agendamento específico mudando status de pending para processing.
// Retorna true somente se 1 linha foi afetada.
func (r *ScheduledPostRepository) ClaimSingle(ctx context.Context, id string, now time.Time) (bool, error) {
	result := r.db.WithContext(ctx).Model(&models.ScheduledPost{}).
		Where(claimableWhere, id, now).
		Updates(map[string]interface{}{"status": "processing", "processing_at": now})
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

// ClaimDuePosts troca pending por processing com uma atualizacao condicional.
// A comparacao de status no WHERE torna a operacao segura entre processos.
func (r *ScheduledPostRepository) ClaimDuePosts(ctx context.Context, now time.Time) ([]models.ScheduledPost, error) {
	candidates, err := r.GetDuePosts(ctx, now)
	if err != nil {
		return nil, err
	}

	claimed := make([]models.ScheduledPost, 0, len(candidates))
	for _, post := range candidates {
		result := r.db.WithContext(ctx).Model(&models.ScheduledPost{}).
			Where(claimableWhere, post.ID, now).
			Updates(map[string]interface{}{"status": "processing", "processing_at": now})
		if result.Error != nil {
			return nil, result.Error
		}
		if result.RowsAffected == 1 {
			post.Status = "processing"
			post.ProcessingAt = &now
			claimed = append(claimed, post)
		}
	}
	return claimed, nil
}

// RecoverStaleClaims devolve ao queue tarefas cujo worker morreu antes de
// concluir o envio. O timeout e deliberadamente maior que uma tentativa normal.
func (r *ScheduledPostRepository) RecoverStaleClaims(ctx context.Context, before time.Time) error {
	return r.db.WithContext(ctx).Model(&models.ScheduledPost{}).
		Where("status = ? AND processing_at < ?", "processing", before).
		Updates(map[string]interface{}{"status": "pending", "processing_at": nil}).Error
}

// GetQueueGroup devolve os itens vivos/encerrados do grupo de fila
// em ordem de posição. Pausado entra na listagem, mas é pulado no
// disparo: não bloqueia os seguintes.
func (r *ScheduledPostRepository) GetQueueGroup(ctx context.Context, queueGroupID string) ([]models.ScheduledPost, error) {
	var posts []models.ScheduledPost
	err := r.db.WithContext(ctx).
		Where("queue_group_id = ? AND schedule_type = 'queue' AND status IN ('pending', 'paused', 'processing', 'sent')", queueGroupID).
		Order("queue_position ASC, created_at ASC, id ASC").
		Find(&posts).Error
	return posts, err
}

// GetQueueGroupFor devolve o grupo incluindo itens legados sem
// queue_group_id do mesmo dono+canal (grupo estável implícito):
// sem isto a cabeça legada nunca era promovida e o claim e a
// promoção enxergavam filas diferentes.
func (r *ScheduledPostRepository) GetQueueGroupFor(ctx context.Context, queueGroupID string, ownerID, channelID int64) ([]models.ScheduledPost, error) {
	var posts []models.ScheduledPost
	err := r.db.WithContext(ctx).
		Where("schedule_type = 'queue' AND status IN ('pending', 'paused', 'processing', 'sent') AND (queue_group_id = ? OR (queue_group_id = '' AND owner_id = ? AND channel_id = ?))",
			queueGroupID, ownerID, channelID).
		Order("queue_position ASC, created_at ASC, id ASC").
		Find(&posts).Error
	return posts, err
}

// WithTransaction expõe transação p/ posição de fila + criação
// atômicos no service (advisory lock por grupo).
func (r *ScheduledPostRepository) WithTransaction(ctx context.Context, fn func(tx *gorm.DB) error) error {
	return r.db.WithContext(ctx).Transaction(fn)
}

// TransitionStatus muda o status só a partir dos estados de origem
// permitidos (auditoria A2): resume não ressuscita sent/failed/
// cancelled, pausar/cancelar durante processing não é sobrescrito
// pelo executor. Retorna false (RowsAffected=0) quando a transição
// não é válida no estado atual — o chamador responde 409.
func (r *ScheduledPostRepository) TransitionStatus(ctx context.Context, id string, from []string, to string) (bool, error) {
	result := r.db.WithContext(ctx).
		Model(&models.ScheduledPost{}).
		Where("id = ? AND status IN ?", id, from).
		Updates(map[string]interface{}{"status": to, "processing_at": nil})
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

// UpdateNextRunAtIfPending move o próximo disparo só de item ainda
// pending (promoção da cabeça da fila): item pausado/cancelado/
// enviado no meio do caminho não é reativado pela promoção.
func (r *ScheduledPostRepository) UpdateNextRunAtIfPending(ctx context.Context, id string, nextRunAt time.Time) (bool, error) {
	result := r.db.WithContext(ctx).
		Model(&models.ScheduledPost{}).
		Where("id = ? AND status = 'pending'", id).
		Update("next_run_at", nextRunAt)
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

// MarkSentAndScheduleNext fecha a ocorrência enviada e agenda a
// próxima NUMA escrita só (auditoria A3): antes eram MarkSent +
// UpdateStatus(pending) + UpdateNextRunAt separados, e a falha da
// última deixava o post pending vencido — a reconciliação reenviava
// em loop. nextRunAt nil = terminal (one-shot/fila/RepeatUntil
// atingido): status sent. Com próxima ocorrência: status pending
// com o novo next_run_at. Só a partir de processing (ou pending via
// recuperação de claim stale com o envio já feito): status terminal
// mudado por fora não é sobrescrito.
func (r *ScheduledPostRepository) MarkSentAndScheduleNext(ctx context.Context, id string, sentAt time.Time, nextRunAt *time.Time) (bool, error) {
	updates := map[string]interface{}{
		"sent_at":       sentAt,
		"sent_count":    gorm.Expr("sent_count + 1"),
		"processing_at": nil,
		// Sucesso zera o contador de retry (B4): a próxima
		// ocorrência de um recorrente começa limpa.
		"retry_count": 0,
		"last_error":  "",
	}
	if nextRunAt != nil {
		updates["status"] = "pending"
		updates["next_run_at"] = *nextRunAt
	} else {
		updates["status"] = "sent"
	}
	result := r.db.WithContext(ctx).
		Model(&models.ScheduledPost{}).
		Where("id = ? AND status IN ('processing', 'pending')", id).
		Updates(updates)
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

// ScheduleRetry devolve o post a pending com próximo disparo no
// futuro (backoff), registrando o erro e a tentativa (auditoria B4).
// É o caminho de falha transitória: antes qualquer erro era
// status=failed terminal. Guarda de status como em
// MarkSentAndScheduleNext.
func (r *ScheduledPostRepository) ScheduleRetry(ctx context.Context, id string, lastError string, retryCount int, nextRunAt time.Time) (bool, error) {
	result := r.db.WithContext(ctx).
		Model(&models.ScheduledPost{}).
		Where("id = ? AND status IN ('processing', 'pending')", id).
		Updates(map[string]interface{}{
			"status":        "pending",
			"last_error":    lastError,
			"retry_count":   retryCount,
			"next_run_at":   nextRunAt,
			"processing_at": nil,
		})
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

// UpdateError marca failed terminal só a partir de
// processing/pending (ver MarkSentAndScheduleNext).
func (r *ScheduledPostRepository) UpdateError(ctx context.Context, id string, lastError string, retryCount int) (bool, error) {
	result := r.db.WithContext(ctx).
		Model(&models.ScheduledPost{}).
		Where("id = ? AND status IN ('processing', 'pending')", id).
		Updates(map[string]interface{}{
			"status":        "failed",
			"last_error":    lastError,
			"retry_count":   retryCount,
			"processing_at": nil,
		})
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

// Delete remove o agendamento, exceto em processing (envio em
// andamento: apagar agora não desfaz o envio e o executor
// escreveria sobre linha sumida). False = não apagou (409).
func (r *ScheduledPostRepository) Delete(ctx context.Context, id string) (bool, error) {
	result := r.db.WithContext(ctx).
		Where("id = ? AND status <> 'processing'", id).
		Delete(&models.ScheduledPost{})
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

// editableWhere: edição (horário/tipo/intervalo/pin/auto-delete) só
// em pending/paused — editar sent/failed/cancelled/processing
// ressuscitaria ou atropelaria o executor (auditoria A2).
const editableWhere = "id = ? AND status IN ('pending', 'paused')"

func (r *ScheduledPostRepository) UpdateScheduleTime(ctx context.Context, id string, nextRunAt *time.Time, scheduleTime string) (bool, error) {
	updates := map[string]interface{}{}
	if nextRunAt != nil {
		updates["next_run_at"] = *nextRunAt
	}
	if scheduleTime != "" {
		updates["schedule_time"] = scheduleTime
	}
	if len(updates) == 0 {
		return true, nil
	}
	result := r.db.WithContext(ctx).
		Model(&models.ScheduledPost{}).
		Where(editableWhere, id).
		Updates(updates)
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

func (r *ScheduledPostRepository) UpdateScheduleInterval(ctx context.Context, id string, intervalMin int, windowStart, windowEnd string) (bool, error) {
	updates := map[string]interface{}{
		"interval_min": intervalMin,
		"window_start": windowStart,
		"window_end":   windowEnd,
	}
	result := r.db.WithContext(ctx).
		Model(&models.ScheduledPost{}).
		Where(editableWhere, id).
		Updates(updates)
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

func (r *ScheduledPostRepository) UpdatePinMessage(ctx context.Context, id string, pinMessage bool) (bool, error) {
	result := r.db.WithContext(ctx).
		Model(&models.ScheduledPost{}).
		Where(editableWhere, id).
		Update("pin_message", pinMessage)
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

func (r *ScheduledPostRepository) UpdateAutoDelete(ctx context.Context, id string, autoDeleteMin int) (bool, error) {
	result := r.db.WithContext(ctx).
		Model(&models.ScheduledPost{}).
		Where(editableWhere, id).
		Update("auto_delete_min", autoDeleteMin)
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

func (r *ScheduledPostRepository) GetByOwnerAndChannel(ctx context.Context, ownerID, channelID int64) ([]models.ScheduledPost, error) {
	var posts []models.ScheduledPost
	err := r.db.WithContext(ctx).
		Where("owner_id = ? AND channel_id = ? AND status IN ('pending', 'paused')", ownerID, channelID).
		Order("next_run_at ASC").
		Find(&posts).Error
	return posts, err
}

func (r *ScheduledPostRepository) CountByOwner(ctx context.Context, ownerID int64) (int64, error) {
	var count int64
	err := r.db.WithContext(ctx).
		Model(&models.ScheduledPost{}).
		Where("owner_id = ? AND status IN ('pending', 'paused')", ownerID).
		Count(&count).Error
	return count, err
}

// UpdateFields aplica um conjunto de colunas de uma vez (edição de
// tipo/data/hora do agendamento), só em pending/paused.
func (r *ScheduledPostRepository) UpdateFields(ctx context.Context, id string, updates map[string]interface{}) (bool, error) {
	if len(updates) == 0 {
		return true, nil
	}
	result := r.db.WithContext(ctx).
		Model(&models.ScheduledPost{}).
		Where(editableWhere, id).
		Updates(updates)
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}
