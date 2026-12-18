package repositories

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// AdminPanelRepository concentra as consultas do Painel Admin
// (monitoramento, alertas, backup essencial, lotes de broadcast).
// Só leitura/agregação sobre channel_events — o /metrics Prometheus
// continua sendo a fonte de séries, aqui é o retrato do dia.
type AdminPanelRepository struct {
	db *gorm.DB
}

func NewAdminPanelRepository(db *gorm.DB) *AdminPanelRepository {
	return &AdminPanelRepository{db: db}
}

// DayAggregates é o retrato de um dia em channel_events.
type DayAggregates struct {
	Posts          int64
	Errors         int64
	ActiveChannels int64
}

// DayAggregates conta, em [from, to): posts processados com sucesso
// (post_processed/postbuilder_sent_to_channel), eventos de erro e
// canais distintos com atividade. Auditoria admin fica fora: não é
// post nem erro operacional do pipeline.
func (r *AdminPanelRepository) DayAggregates(ctx context.Context, from, to time.Time) (DayAggregates, error) {
	var out DayAggregates
	base := func() *gorm.DB {
		return r.db.WithContext(ctx).Model(&models.ChannelEvent{}).
			Where("created_at >= ? AND created_at < ?", from, to).
			Where("source <> ?", "admin_audit")
	}
	if err := base().
		Where("status = ? AND event_type IN ?", "success", []string{"post_processed", "postbuilder_sent_to_channel"}).
		Count(&out.Posts).Error; err != nil {
		return out, err
	}
	if err := base().Where("status = ?", "error").Count(&out.Errors).Error; err != nil {
		return out, err
	}
	if err := base().Where("channel_id <> 0").
		Distinct("channel_id").Count(&out.ActiveChannels).Error; err != nil {
		return out, err
	}
	return out, nil
}

// ChannelErrorCount é a contagem de erros recentes de um canal.
type ChannelErrorCount struct {
	ChannelID    int64
	ChannelTitle string
	Errors       int64
	LastError    string
}

// RecentChannelErrors agrupa eventos de erro desde `since` por
// canal, só os com pelo menos minErrors (alerta de erros seguidos).
func (r *AdminPanelRepository) RecentChannelErrors(ctx context.Context, since time.Time, minErrors int) ([]ChannelErrorCount, error) {
	var rows []ChannelErrorCount
	err := r.db.WithContext(ctx).Model(&models.ChannelEvent{}).
		Select("channel_id, COUNT(*) AS errors").
		Where("created_at >= ? AND status = ? AND channel_id <> 0 AND source <> ?", since, "error", "admin_audit").
		Group("channel_id").
		Having("COUNT(*) >= ?", minErrors).
		Order("errors DESC, channel_id ASC").
		Limit(50).
		Scan(&rows).Error
	if err != nil {
		return rows, err
	}
	// Título e último erro do evento mais RECENTE de cada canal
	// (MAX(error_message) era o maior lexicográfico, não o último).
	for i := range rows {
		var ev models.ChannelEvent
		if err := r.db.WithContext(ctx).
			Where("created_at >= ? AND status = ? AND channel_id = ? AND source <> ?", since, "error", rows[i].ChannelID, "admin_audit").
			Order("created_at DESC, id DESC").First(&ev).Error; err == nil {
			rows[i].ChannelTitle = ev.ChannelTitle
			rows[i].LastError = ev.ErrorMessage
		}
	}
	return rows, nil
}

// PermissionErrorChannels lista canais com erro de permissão
// repetido (bot perdeu admin / sem direitos) desde `since`.
func (r *AdminPanelRepository) PermissionErrorChannels(ctx context.Context, since time.Time, minErrors int) ([]ChannelErrorCount, error) {
	var rows []ChannelErrorCount
	err := r.db.WithContext(ctx).Model(&models.ChannelEvent{}).
		Select("channel_id, COUNT(*) AS errors").
		Where("created_at >= ? AND channel_id <> 0", since).
		Where("event_type = ? OR LOWER(error_message) LIKE ? OR LOWER(error_message) LIKE ? OR LOWER(error_message) LIKE ?",
			"permission_missing", "%not enough rights%", "%chat_admin_required%", "%bot was kicked%").
		Group("channel_id").
		Having("COUNT(*) >= ?", minErrors).
		Order("errors DESC, channel_id ASC").
		Limit(50).
		Scan(&rows).Error
	if err != nil {
		return rows, err
	}
	for i := range rows {
		var ev models.ChannelEvent
		if err := r.db.WithContext(ctx).
			Where("created_at >= ? AND channel_id = ?", since, rows[i].ChannelID).
			Where("event_type = ? OR LOWER(error_message) LIKE ? OR LOWER(error_message) LIKE ? OR LOWER(error_message) LIKE ?",
				"permission_missing", "%not enough rights%", "%chat_admin_required%", "%bot was kicked%").
			Order("created_at DESC, id DESC").First(&ev).Error; err == nil {
			rows[i].ChannelTitle = ev.ChannelTitle
			rows[i].LastError = ev.ErrorMessage
		}
	}
	return rows, nil
}

// RecentBotMembershipEvents devolve eventos de bot removido/perdeu
// admin/voltou gravados pelo middleware de MyChatMember desde
// `since`, mais recentes primeiro: o vigia olha só o último evento
// de cada canal (bot que voltou não re-alerta a remoção antiga).
func (r *AdminPanelRepository) RecentBotMembershipEvents(ctx context.Context, since time.Time) ([]models.ChannelEvent, error) {
	var events []models.ChannelEvent
	err := r.db.WithContext(ctx).
		Where("created_at >= ? AND event_type IN ?", since, []string{"bot_removed", "bot_lost_admin", "bot_restored"}).
		Order("created_at DESC, id DESC").
		Limit(50).
		Find(&events).Error
	return events, err
}

// StaleChannel é um canal que postava e parou.
type StaleChannel struct {
	ChannelID    int64
	ChannelTitle string
	LastPostAt   time.Time
}

// StaleChannels lista canais cujo último post com sucesso é
// anterior a `staleBefore`, mas que postaram depois de
// `postedAfter` (ou seja: postavam antes, pararam agora — canal
// morto há meses não alerta para sempre).
func (r *AdminPanelRepository) StaleChannels(ctx context.Context, postedAfter, staleBefore time.Time) ([]StaleChannel, error) {
	var rows []StaleChannel
	err := r.db.WithContext(ctx).Model(&models.ChannelEvent{}).
		Select("channel_id, MAX(channel_title) AS channel_title, MAX(created_at) AS last_post_at").
		Where("status = ? AND event_type IN ? AND channel_id <> 0",
			"success", []string{"post_processed", "postbuilder_sent_to_channel"}).
		Group("channel_id").
		Having("MAX(created_at) >= ? AND MAX(created_at) < ?", postedAfter, staleBefore).
		Order("last_post_at ASC, channel_id ASC").
		Limit(50).
		Scan(&rows).Error
	return rows, err
}

// RecentBroadcastAutoDeleteFailures soma falhas dos eventos
// broadcast_auto_delete desde `since` (metadata JSON com "failed").
// O parse fica no service; aqui devolvemos os eventos crus (poucos).
func (r *AdminPanelRepository) RecentBroadcastAutoDeleteEvents(ctx context.Context, since time.Time) ([]models.ChannelEvent, error) {
	var events []models.ChannelEvent
	err := r.db.WithContext(ctx).
		Where("created_at >= ? AND source = ? AND event_type = ?", since, "admin_audit", "broadcast_auto_delete").
		Order("created_at DESC, id DESC").
		Limit(100).
		Find(&events).Error
	return events, err
}

// NewChannelsBetween conta canais criados em [from, to) (resumo diário).
func (r *AdminPanelRepository) NewChannelsBetween(ctx context.Context, from, to time.Time) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&models.Channel{}).
		Where("created_at >= ? AND created_at < ?", from, to).Count(&n).Error
	return n, err
}

// --- Alertas: config singleton + cooldown ---

// GetAlertConfig devolve a config (ID=1), criando com defaults na
// primeira leitura.
func (r *AdminPanelRepository) GetAlertConfig(ctx context.Context) (*models.AdminAlertConfig, error) {
	var cfg models.AdminAlertConfig
	err := r.db.WithContext(ctx).First(&cfg, 1).Error
	if err == nil {
		return &cfg, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	cfg = DefaultAlertConfig()
	if err := r.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&cfg).Error; err != nil {
		return nil, err
	}
	if err := r.db.WithContext(ctx).First(&cfg, 1).Error; err != nil {
		return nil, err
	}
	return &cfg, nil
}

// DefaultAlertConfig são os defaults exibidos no mock aprovado.
func DefaultAlertConfig() models.AdminAlertConfig {
	return models.AdminAlertConfig{
		ID:                        1,
		EnabledErrosSeguidos:      true,
		EnabledBotRemovido:        true,
		EnabledDeadLetter:         true,
		EnabledCanalParado:        true,
		EnabledBroadcastFalhas:    true,
		LimiarErros:               5,
		LimiarBroadcastFalhas:     10,
		LimiarBroadcastPercentual: 20,
		LimiarMinutos:             30,
		SilencioMinutos:           360,
		ResumoDiario:              true,
		ResumoHorario:             "08:00",
	}
}

// SaveAlertConfig grava a config singleton (ID=1). Updates com mapa
// explícito: upsert UpdateAll do GORM ignora zero-values e um
// toggle desligado (false) nunca gravaria.
func (r *AdminPanelRepository) SaveAlertConfig(ctx context.Context, cfg *models.AdminAlertConfig) error {
	if _, err := r.GetAlertConfig(ctx); err != nil {
		return err
	}
	cfg.ID = 1
	return r.db.WithContext(ctx).Model(&models.AdminAlertConfig{}).
		Where("id = ?", 1).
		Updates(map[string]any{
			"enabled_erros_seguidos":      cfg.EnabledErrosSeguidos,
			"enabled_bot_removido":        cfg.EnabledBotRemovido,
			"enabled_dead_letter":         cfg.EnabledDeadLetter,
			"enabled_canal_parado":        cfg.EnabledCanalParado,
			"enabled_broadcast_falhas":    cfg.EnabledBroadcastFalhas,
			"limiar_erros":                cfg.LimiarErros,
			"limiar_broadcast_falhas":     cfg.LimiarBroadcastFalhas,
			"limiar_broadcast_percentual": cfg.LimiarBroadcastPercentual,
			"limiar_minutos":              cfg.LimiarMinutos,
			"silencio_minutos":            cfg.SilencioMinutos,
			"resumo_diario":               cfg.ResumoDiario,
			"resumo_horario":              cfg.ResumoHorario,
			"updated_at":                  time.Now().UTC(),
		}).Error
}

// ClaimAlert tenta reivindicar o envio de um alerta: só vence quem
// reservar quando a linha não existe ou o último envio confirmado
// é anterior a `notBefore` (cooldown vencido).
func (r *AdminPanelRepository) ClaimAlert(ctx context.Context, key string, now, notBefore time.Time) (bool, error) {
	claimed, _, err := r.ReserveAlert(ctx, key, now, notBefore, 0)
	return claimed, err
}

// ReserveAlert é o claim em duas fases do vigia: grava o lease em
// lease_until (coluna própria, migration 0017) só para quem vencer
// o cooldown; o vencedor envia e depois ConfirmAlert grava o envio
// de verdade ou ReleaseAlert devolve a chave para a próxima rodada.
// Antes o lease morava em last_sent_at (futuro): crash entre
// reserva e envio perdia o resumo do dia, porque a próxima rodada
// via last_sent_at > notBefore para sempre naquela chave. Com o
// lease separado, lease expirado é reivindicável de novo
// (at-least-once) e last_sent_at só guarda envio confirmado.
// Devolve o lease gravado, que é o token da confirmação —
// truncado em microssegundos, a precisão do timestamptz, para a
// igualdade do confirm/release não falhar por nanossegundos que
// o banco descartou.
func (r *AdminPanelRepository) ReserveAlert(ctx context.Context, key string, now, notBefore time.Time, lease time.Duration) (bool, time.Time, error) {
	now = now.UTC().Truncate(time.Microsecond)
	notBefore = notBefore.UTC().Truncate(time.Microsecond)
	leaseUntil := now.Add(lease).Truncate(time.Microsecond)
	res := r.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).
		Create(&models.AdminAlertState{Key: key, LastSentAt: notBefore, LeaseUntil: &leaseUntil})
	if res.Error != nil {
		return false, time.Time{}, res.Error
	}
	if res.RowsAffected == 1 {
		return true, leaseUntil, nil
	}
	res = r.db.WithContext(ctx).Model(&models.AdminAlertState{}).
		Where("key = ? AND last_sent_at <= ? AND (lease_until IS NULL OR lease_until <= ?)", key, notBefore, now).
		Updates(map[string]any{"lease_until": leaseUntil, "updated_at": now})
	if res.Error != nil {
		return false, time.Time{}, res.Error
	}
	return res.RowsAffected == 1, leaseUntil, nil
}

// ConfirmAlert grava o envio confirmado (cooldown conta daqui) e
// limpa o lease, só se o lease ainda for o nosso.
func (r *AdminPanelRepository) ConfirmAlert(ctx context.Context, key string, leaseUntil, sentAt time.Time) error {
	leaseUntil = leaseUntil.UTC().Truncate(time.Microsecond)
	sentAt = sentAt.UTC().Truncate(time.Microsecond)
	return r.db.WithContext(ctx).Model(&models.AdminAlertState{}).
		Where("key = ? AND lease_until = ?", key, leaseUntil).
		Updates(map[string]any{"last_sent_at": sentAt, "lease_until": nil, "updated_at": sentAt}).Error
}

// ReleaseAlert devolve a chave após falha de envio: limpa o lease
// sem tocar no último envio confirmado, então a próxima rodada
// tenta de novo em vez de perder o alerta. notBefore fica por
// compatibilidade da assinatura (o cooldown já estava vencido
// quando a reserva venceu).
func (r *AdminPanelRepository) ReleaseAlert(ctx context.Context, key string, leaseUntil, notBefore time.Time) error {
	leaseUntil = leaseUntil.UTC().Truncate(time.Microsecond)
	return r.db.WithContext(ctx).Model(&models.AdminAlertState{}).
		Where("key = ? AND lease_until = ?", key, leaseUntil).
		Updates(map[string]any{"lease_until": nil, "updated_at": time.Now().UTC().Truncate(time.Microsecond)}).Error
}

// --- Broadcast batches ---

// CreateBroadcastBatch cria o lote; retentativa com a mesma
// Idempotency-Key reusa o lote existente (ID determinístico) em
// vez de falhar ou criar lote novo órfão das exclusões já feitas.
// Lote novo nasce OutcomesTracked (desfechos com claim por job,
// migration 0021); o existente mantém fingerprint/contadores —
// quem chama confere o fingerprint com GetBroadcastBatch.
func (r *AdminPanelRepository) CreateBroadcastBatch(ctx context.Context, batch *models.BroadcastBatch) error {
	batch.OutcomesTracked = true
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(batch).Error
}

// GetBroadcastBatch devolve o lote (nil, nil se não existe).
func (r *AdminPanelRepository) GetBroadcastBatch(ctx context.Context, id string) (*models.BroadcastBatch, error) {
	var batch models.BroadcastBatch
	err := r.db.WithContext(ctx).Where("id = ?", id).First(&batch).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &batch, nil
}

// SetBroadcastBatchDispatch grava o resultado final do dispatch
// (total/enqueued/descartados no dispatch) e tira o lote do
// estado dispatching. Valores absolutos: retentativa com a mesma
// Idempotency-Key regrava a mesma conta sem somar de novo. Lote já
// finished (retry depois do fechamento) não volta para running.
func (r *AdminPanelRepository) SetBroadcastBatchDispatch(ctx context.Context, id string, total, enqueued, dispatchDiscarded int) error {
	return r.db.WithContext(ctx).Model(&models.BroadcastBatch{}).
		Where("id = ? AND status <> 'finished'", id).
		Updates(map[string]any{
			"total":              total,
			"enqueued":           enqueued,
			"dispatch_discarded": dispatchDiscarded,
			"status":             gorm.Expr("CASE WHEN status = 'finished' THEN status ELSE 'running' END"),
			"updated_at":         time.Now().UTC(),
		}).Error
}

// BroadcastOutcome é o desfecho final de um job de broadcast.
type BroadcastOutcome string

const (
	BroadcastOutcomeSent        BroadcastOutcome = "sent"
	BroadcastOutcomeFailed      BroadcastOutcome = "failed"
	BroadcastOutcomeUnreachable BroadcastOutcome = "unreachable"
	BroadcastOutcomeDiscarded   BroadcastOutcome = "discarded"
)

// IncrementBroadcastBatchOutcome soma 1 no contador do desfecho
// (UPDATE atômico). Mantido para chamadores sem job_id (legado);
// o caminho normal é RecordBroadcastJobOutcome, idempotente.
func (r *AdminPanelRepository) IncrementBroadcastBatchOutcome(ctx context.Context, id string, outcome BroadcastOutcome) error {
	column, err := broadcastOutcomeColumn(outcome)
	if err != nil {
		return err
	}
	return r.db.WithContext(ctx).Model(&models.BroadcastBatch{}).
		Where("id = ?", id).
		Updates(map[string]any{
			column:       gorm.Expr(column + " + 1"),
			"updated_at": time.Now().UTC(),
		}).Error
}

func broadcastOutcomeColumn(outcome BroadcastOutcome) (string, error) {
	switch outcome {
	case BroadcastOutcomeSent, BroadcastOutcomeFailed, BroadcastOutcomeUnreachable, BroadcastOutcomeDiscarded:
		return string(outcome), nil
	default:
		return "", errors.New("desfecho de broadcast inválido: " + string(outcome))
	}
}

// RecordBroadcastJobOutcome grava o desfecho final de UM job de
// forma idempotente (migration 0021): insert do claim (PK job_id)
// e incremento do contador do lote na MESMA transação. Ack falho
// + reprocessamento, hook repetido ou retry do chamador encontram
// o claim e devolvem claimed=false sem contar de novo; erro no
// meio desfaz os dois e o retry refaz inteiro. Job sem ID (legado
// sem como dedupar) só incrementa. Lote inexistente (legado/
// retenção) ainda grava o claim: a marca de inalcançável e o
// auto-delete não duplicam por causa dele.
func (r *AdminPanelRepository) RecordBroadcastJobOutcome(ctx context.Context, jobID, broadcastID string, chatID int64, outcome BroadcastOutcome, now time.Time) (bool, error) {
	column, err := broadcastOutcomeColumn(outcome)
	if err != nil {
		return false, err
	}
	if jobID == "" {
		if broadcastID == "" {
			return true, nil
		}
		return true, r.IncrementBroadcastBatchOutcome(ctx, broadcastID, outcome)
	}
	claimed := false
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&models.BroadcastJobOutcomeRecord{
			JobID: jobID, BroadcastID: broadcastID, ChatID: chatID,
			Outcome: string(outcome), CreatedAt: now.UTC(),
		})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return nil // já contado: claim de outra execução
		}
		claimed = true
		if broadcastID == "" {
			return nil
		}
		return tx.Model(&models.BroadcastBatch{}).
			Where("id = ?", broadcastID).
			Updates(map[string]any{
				column:       gorm.Expr(column + " + 1"),
				"updated_at": now.UTC(),
			}).Error
	})
	if err != nil {
		return false, err
	}
	return claimed, nil
}

// ReconcileBroadcastBatchCounters recomputa sent/failed/
// unreachable/discarded de um lote rastreado a partir dos claims
// por job (fonte da verdade) — conserta contador que divergiu por
// erro antigo sem tocar em lote legado (sem claims, recomputar
// zeraria o histórico). Devolve se algum contador mudou.
func (r *AdminPanelRepository) ReconcileBroadcastBatchCounters(ctx context.Context, id string) (bool, error) {
	var batch models.BroadcastBatch
	if err := r.db.WithContext(ctx).Where("id = ?", id).First(&batch).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, err
	}
	if !batch.OutcomesTracked {
		return false, nil
	}
	var rows []struct {
		Outcome string
		Total   int
	}
	if err := r.db.WithContext(ctx).Model(&models.BroadcastJobOutcomeRecord{}).
		Select("outcome, COUNT(*) AS total").
		Where("broadcast_id = ?", id).
		Group("outcome").Scan(&rows).Error; err != nil {
		return false, err
	}
	counts := map[string]int{}
	for _, row := range rows {
		counts[row.Outcome] = row.Total
	}
	if counts["sent"] == batch.Sent && counts["failed"] == batch.Failed &&
		counts["unreachable"] == batch.Unreachable && counts["discarded"] == batch.Discarded {
		return false, nil
	}
	err := r.db.WithContext(ctx).Model(&models.BroadcastBatch{}).
		Where("id = ?", id).
		Updates(map[string]any{
			"sent": counts["sent"], "failed": counts["failed"],
			"unreachable": counts["unreachable"], "discarded": counts["discarded"],
			"updated_at": time.Now().UTC(),
		}).Error
	return err == nil, err
}

// UnfinishedBroadcastBatches lista lotes ainda abertos (dispatching
// ou running), mais antigos primeiro, para a reconciliação
// periódica fechar o que ficou para trás (incremento perdido,
// dispatch interrompido sem retry, job só-em-memória perdido).
func (r *AdminPanelRepository) UnfinishedBroadcastBatches(ctx context.Context, limit int) ([]models.BroadcastBatch, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var batches []models.BroadcastBatch
	err := r.db.WithContext(ctx).
		Where("status <> 'finished'").
		Order("updated_at ASC, id ASC").
		Limit(limit).
		Find(&batches).Error
	return batches, err
}

// CloseStaleBroadcastBatch fecha um lote aberto e parado há muito
// tempo (reconciliação): dispatching sem retry vira enqueued =
// desfechos conhecidos; running com pendente perdido soma o
// restante em failed. Só afeta lote ainda aberto e sem atualização
// desde `staleBefore` (claim condicional: lote que voltou a andar
// não é fechado por baixo do dispatch/worker).
func (r *AdminPanelRepository) CloseStaleBroadcastBatch(ctx context.Context, id string, staleBefore, now time.Time) (bool, error) {
	var batch models.BroadcastBatch
	if err := r.db.WithContext(ctx).Where("id = ?", id).First(&batch).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, err
	}
	if batch.Status == "finished" || batch.UpdatedAt.After(staleBefore) {
		return false, nil
	}
	updates := map[string]any{
		"status": "finished", "finished_at": now.UTC(), "updated_at": now.UTC(),
	}
	if batch.Enqueued < 0 {
		enqueued := batch.Completed()
		updates["enqueued"] = enqueued
		if batch.Total < enqueued+batch.DispatchDiscarded {
			updates["total"] = enqueued + batch.DispatchDiscarded
		}
	} else if pending := batch.Enqueued - batch.Completed(); pending > 0 {
		updates["failed"] = batch.Failed + pending
	}
	res := r.db.WithContext(ctx).Model(&models.BroadcastBatch{}).
		Where("id = ? AND status <> 'finished' AND updated_at <= ?", id, staleBefore).
		Updates(updates)
	return res.RowsAffected == 1, res.Error
}

// TryFinishBroadcastBatch fecha o lote se todos os jobs
// enfileirados já têm desfecho final (enqueued >= 0 e
// sent+failed+unreachable+discarded >= enqueued). O UPDATE
// condicional é o claim: só quem afetar 1 linha registra o evento
// de fechamento, mesmo com 2+ instâncias terminando juntas.
// Devolve o lote (nil se não existe) e se este chamador fechou.
func (r *AdminPanelRepository) TryFinishBroadcastBatch(ctx context.Context, id string, now time.Time) (*models.BroadcastBatch, bool, error) {
	now = now.UTC()
	res := r.db.WithContext(ctx).Model(&models.BroadcastBatch{}).
		Where("id = ? AND finished_at IS NULL AND enqueued >= 0 AND sent + failed + unreachable + discarded >= enqueued", id).
		Updates(map[string]any{
			"status":      "finished",
			"finished_at": now,
			"updated_at":  now,
		})
	if res.Error != nil {
		return nil, false, res.Error
	}
	var batch models.BroadcastBatch
	err := r.db.WithContext(ctx).Where("id = ?", id).First(&batch).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &batch, res.RowsAffected == 1, nil
}

// ListBroadcastBatches devolve os lotes mais recentes primeiro
// (GET /api/admin/broadcasts).
func (r *AdminPanelRepository) ListBroadcastBatches(ctx context.Context, limit int) ([]models.BroadcastBatch, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	var batches []models.BroadcastBatch
	err := r.db.WithContext(ctx).
		Order("created_at DESC, id DESC").
		Limit(limit).
		Find(&batches).Error
	return batches, err
}

// BroadcastBatchesForAlert devolve os lotes que entram na conta do
// alerta de falhas finais: concluídos desde `finishedSince` ou
// ainda em andamento criados desde `unfinishedSince`, SÓ os com
// falha final ainda não alertada (delta sobre alerted_failures).
// Ordenados pelo delta (maior primeiro) com teto generoso: o
// Limit(100) por data antiga excluía lote relevante atrás de cem
// lotes pequenos recentes.
func (r *AdminPanelRepository) BroadcastBatchesForAlert(ctx context.Context, finishedSince, unfinishedSince time.Time) ([]models.BroadcastBatch, error) {
	var batches []models.BroadcastBatch
	err := r.db.WithContext(ctx).
		Where("((finished_at IS NOT NULL AND finished_at >= ?) OR (finished_at IS NULL AND created_at >= ?)) AND failed + unreachable > alerted_failures",
			finishedSince, unfinishedSince).
		Order("(failed + unreachable - alerted_failures) DESC, created_at DESC").
		Limit(1000).
		Find(&batches).Error
	return batches, err
}

// MarkBroadcastBatchAlerted grava a marca d'água do alerta: as
// falhas até `failures` deste lote já foram alertadas e não
// disparam de novo (só delta novo acima do limiar re-alerta).
func (r *AdminPanelRepository) MarkBroadcastBatchAlerted(ctx context.Context, id string, failures int) error {
	return r.db.WithContext(ctx).Model(&models.BroadcastBatch{}).
		Where("id = ? AND alerted_failures < ?", id, failures).
		Update("alerted_failures", failures).Error
}

// RecentBroadcastDeleteFailures conta exclusões automáticas de
// broadcast que falharam de verdade desde `since` (linha failed
// COM message_id: a mensagem existiu e a exclusão não aconteceu).
// Falha de envio (message_id=0) não entra: não é falha de exclusão.
func (r *AdminPanelRepository) RecentBroadcastDeleteFailures(ctx context.Context, since time.Time) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&models.AutoDeletePost{}).
		Where("broadcast_id <> '' AND status = 'failed' AND message_id > 0 AND updated_at >= ?", since).
		Count(&n).Error
	return n, err
}

// MarkUserBroadcastUnreachable marca o usuário como inalcançável
// para broadcast (erro permanente). Só grava a primeira marca:
// a data original é a que importa.
func (r *AdminPanelRepository) MarkUserBroadcastUnreachable(ctx context.Context, userID int64, at time.Time) error {
	return r.db.WithContext(ctx).Model(&models.User{}).
		Where("user_id = ? AND broadcast_unreachable_at IS NULL", userID).
		Update("broadcast_unreachable_at", at.UTC()).Error
}

// ClearUserBroadcastUnreachable limpa a marca (envio direto
// entregue: o usuário voltou a ser alcançável).
func (r *AdminPanelRepository) ClearUserBroadcastUnreachable(ctx context.Context, userID int64) error {
	return r.db.WithContext(ctx).Model(&models.User{}).
		Where("user_id = ? AND broadcast_unreachable_at IS NOT NULL", userID).
		Updates(map[string]any{"broadcast_unreachable_at": nil}).Error
}

// MarkChannelBroadcastUnreachable marca o canal como inalcançável
// para broadcast (erro permanente: bot removido/sem direitos/chat
// inexistente). Só a primeira marca.
func (r *AdminPanelRepository) MarkChannelBroadcastUnreachable(ctx context.Context, channelID int64, at time.Time) error {
	return r.db.WithContext(ctx).Model(&models.Channel{}).
		Where("id = ? AND broadcast_unreachable_at IS NULL", channelID).
		Update("broadcast_unreachable_at", at.UTC()).Error
}

// ClearChannelBroadcastUnreachable limpa a marca do canal (bot
// voltou a ser admin ou envio direto entregue).
func (r *AdminPanelRepository) ClearChannelBroadcastUnreachable(ctx context.Context, channelID int64) error {
	return r.db.WithContext(ctx).Model(&models.Channel{}).
		Where("id = ? AND broadcast_unreachable_at IS NOT NULL", channelID).
		Updates(map[string]any{"broadcast_unreachable_at": nil}).Error
}

// --- Backup essencial ---

func (r *AdminPanelRepository) CreateBackupRecord(ctx context.Context, rec *models.AdminBackupRecord) error {
	return r.db.WithContext(ctx).Create(rec).Error
}

// LastBackupRecord devolve o backup essencial mais recente (nil, nil
// se nunca houve).
func (r *AdminPanelRepository) LastBackupRecord(ctx context.Context) (*models.AdminBackupRecord, error) {
	var rec models.AdminBackupRecord
	err := r.db.WithContext(ctx).Order("created_at DESC, id DESC").First(&rec).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

// EssentialBackupData é tudo que entra no pacote essencial. Note o
// que NÃO está aqui: channel_events brutos (só a auditoria
// admin_audit) e métricas vivas do Prometheus.
type EssentialBackupData struct {
	Users                  []models.User
	Channels               []models.Channel
	Buttons                []models.Button
	DefaultCaptions        []models.DefaultCaption
	Separators             []models.Separator
	CustomCaptions         []models.CustomCaption
	CustomCaptionButtons   []models.CustomCaptionButton
	MessagePermissions     []models.MessagePermission
	ButtonsPermissions     []models.ButtonsPermission
	PostTemplates          []models.UserPostTemplate
	CaptionTemplates       []models.UserCaptionTemplate
	CaptionTemplateButtons []models.UserCaptionTemplateButton
	ScheduledPosts         []models.ScheduledPost
	AutoDeletePosts        []models.AutoDeletePost
	Votes                  []models.Vote
	BroadcastBatches       []models.BroadcastBatch
	UserEmojiAccess        []models.UserEmojiAccess
	ServerConfig           []models.ServerConfig
	AlertConfig            []models.AdminAlertConfig
	AuditEvents            []models.ChannelEvent
	DailySummaries         []DailySummaryRow
}

// LoadEssentialBackupData carrega as tabelas essenciais num
// snapshot consistente (transação repeatable-read no Postgres):
// sem isso, canal criado no meio da leitura entrava sem os botões
// (ou template sem dono) e o restore nascia inconsistente.
// Relações não são preloadadas: cada tabela vai plana, como num
// dump. Auto-delete só pendente/processing (finalizado é
// histórico); custom_emojis (bytes) fica fora — acesso vai e o
// emoji baixa de novo sob demanda.
func (r *AdminPanelRepository) LoadEssentialBackupData(ctx context.Context, summarySince time.Time) (*EssentialBackupData, error) {
	data := &EssentialBackupData{}
	opts := &sql.TxOptions{ReadOnly: true}
	if r.db.Dialector.Name() == "postgres" {
		opts.Isolation = sql.LevelRepeatableRead
	}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		loads := []struct {
			dest  any
			where string
			args  []any
		}{
			{&data.Users, "", nil},
			{&data.Channels, "", nil},
			{&data.Buttons, "", nil},
			{&data.DefaultCaptions, "", nil},
			{&data.Separators, "", nil},
			{&data.CustomCaptions, "", nil},
			{&data.CustomCaptionButtons, "", nil},
			{&data.MessagePermissions, "", nil},
			{&data.ButtonsPermissions, "", nil},
			{&data.PostTemplates, "", nil},
			{&data.CaptionTemplates, "", nil},
			{&data.CaptionTemplateButtons, "", nil},
			{&data.ScheduledPosts, "status IN ?", []any{[]string{"pending", "paused", "processing"}}},
			{&data.AutoDeletePosts, "status IN ?", []any{[]string{"pending", "processing"}}},
			{&data.Votes, "", nil},
			{&data.BroadcastBatches, "", nil},
			{&data.UserEmojiAccess, "", nil},
			{&data.ServerConfig, "", nil},
			{&data.AlertConfig, "", nil},
			{&data.AuditEvents, "source = ?", []any{"admin_audit"}},
		}
		for _, load := range loads {
			q := tx
			if load.where != "" {
				q = q.Where(load.where, load.args...)
			}
			if err := q.Find(load.dest).Error; err != nil {
				return err
			}
		}
		summaries, err := dailySummaries(tx, summarySince)
		if err != nil {
			return err
		}
		data.DailySummaries = summaries
		return nil
	}, opts)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// DailySummaryRow é uma linha do resumo diário agregado do backup.
type DailySummaryRow struct {
	Day            string
	Posts          int64
	Errors         int64
	ActiveChannels int64
}

// DailySummaries devolve o resumo por dia desde `since`: agregado
// persistido (rollup da retenção, migration 0015) mesclado com os
// eventos ainda vivos. Assim os 90 dias do backup essencial não
// dependem da retenção configurada dos logs. Dia presente nos
// dois lados fica com o maior valor de cada métrica (persistido é
// o dia inteiro; vivo pode ser parcial após delete em lotes).
// O dia é calculado em America/Sao_Paulo no Postgres; no SQLite
// (dev) vale a data UTC gravada.
func (r *AdminPanelRepository) DailySummaries(ctx context.Context, since time.Time) ([]DailySummaryRow, error) {
	return dailySummaries(r.db.WithContext(ctx), since)
}

func dailySummaries(db *gorm.DB, since time.Time) ([]DailySummaryRow, error) {
	dayExpr := "DATE(created_at)"
	if db.Dialector.Name() == "postgres" {
		dayExpr = "DATE(created_at AT TIME ZONE 'America/Sao_Paulo')"
	}
	var live []DailySummaryRow
	err := db.Model(&models.ChannelEvent{}).
		Select(dayExpr+` AS day,
			SUM(CASE WHEN status = 'success' AND event_type IN ('post_processed','postbuilder_sent_to_channel') THEN 1 ELSE 0 END) AS posts,
			SUM(CASE WHEN status = 'error' THEN 1 ELSE 0 END) AS errors,
			COUNT(DISTINCT CASE WHEN channel_id <> 0 THEN channel_id END) AS active_channels`).
		Where("created_at >= ? AND source <> ?", since, "admin_audit").
		Group(dayExpr).
		Order("day ASC").
		Scan(&live).Error
	if err != nil {
		return nil, err
	}

	byDay := make(map[string]*DailySummaryRow, len(live))
	for i := range live {
		// DATE() no SQLite devolve "2006-01-02"; no Postgres pode
		// vir com hora zerada dependendo do driver — normaliza.
		live[i].Day = normalizeDay(live[i].Day)
		byDay[live[i].Day] = &live[i]
	}
	var persisted []models.ChannelEventDailySummary
	perr := db.Where("day >= ?", since.Format("2006-01-02")).
		Order("day ASC").Find(&persisted).Error
	if perr != nil {
		// Banco pré-0015/teste sem a tabela: resumo só dos vivos.
		if isMissingTable(perr) {
			return live, nil
		}
		return nil, perr
	}
	rows := live
	for _, p := range persisted {
		day := normalizeDay(p.Day)
		if existing, ok := byDay[day]; ok {
			existing.Posts = max(existing.Posts, p.Posts)
			existing.Errors = max(existing.Errors, p.Errors)
			existing.ActiveChannels = max(existing.ActiveChannels, p.ActiveChannels)
			continue
		}
		rows = append(rows, DailySummaryRow{
			Day: day, Posts: p.Posts, Errors: p.Errors, ActiveChannels: p.ActiveChannels,
		})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Day < rows[j].Day })
	return rows, nil
}

func normalizeDay(day string) string {
	if len(day) > 10 {
		return day[:10]
	}
	return day
}

func isMissingTable(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "no such table") ||
		strings.Contains(msg, "does not exist") ||
		strings.Contains(msg, "undefined_table")
}
