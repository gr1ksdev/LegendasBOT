package services

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
	"gorm.io/gorm"

	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/utils"
	apperrors "github.com/leirbagxis/FreddyBot/pkg/errors"
)

// CRUD methods

// MaxAutoDeleteMin é o teto da auto-destruição de post agendado
// (30 dias, mesmo teto do broadcast): sem teto, valor gigante
// transbordava o time.Duration e virava exclusão imediata.
const MaxAutoDeleteMin = 43200

func validateAutoDeleteMin(min int) error {
	if min < 0 || min > MaxAutoDeleteMin {
		return apperrors.BadRequest(fmt.Sprintf("autoDeleteMin deve estar entre 0 e %d minutos (30 dias)", MaxAutoDeleteMin))
	}
	return nil
}

// conflictTransition é o 409 de transição inválida no estado atual
// (auditoria A2).
func conflictTransition(action, status string) error {
	return apperrors.New(409, fmt.Sprintf("não é possível %s agendamento em status %q", action, status))
}

// stableQueueGroupID é o grupo da fila de um dono+canal: estável
// entre criações (antes o PostBuilder gerava grupo novo por segundo
// e cada post de fila era uma fila de um item só — disparava na hora).
func stableQueueGroupID(ownerID, channelID int64) string {
	return fmt.Sprintf("queue_%d_%d", ownerID, channelID)
}

func (s *SchedulerService) CreateScheduledPost(ctx context.Context, ownerID, channelID int64, postData string, opts ScheduleOptions) (*models.ScheduledPost, error) {
	channel, err := s.channelRepo.GetChannelByIDLight(ctx, channelID)
	if err != nil {
		return nil, notFoundOrInternal(err)
	}
	if channel.OwnerID != ownerID {
		// Canal alheio = 404, igual a inexistente (sem oráculo).
		return nil, apperrors.ErrNotFound
	}
	switch opts.ScheduleType {
	case "once", "daily", "weekly", "queue", "interval":
	default:
		return nil, apperrors.BadRequest("tipo de agendamento inválido")
	}
	if err := validateAutoDeleteMin(opts.AutoDeleteMin); err != nil {
		return nil, err
	}
	if opts.ScheduleType == "once" {
		if opts.ScheduledAt == nil {
			return nil, apperrors.BadRequest("informe a data e hora do agendamento")
		}
		if !opts.ScheduledAt.After(time.Now()) {
			return nil, apperrors.BadRequest("horário no passado: escolha uma data e hora futuras")
		}
	}
	if opts.ScheduleType == "daily" || opts.ScheduleType == "weekly" {
		h, m, err := validateScheduleTime(opts.ScheduleTime)
		if err != nil {
			return nil, apperrors.BadRequest(err.Error())
		}
		opts.ScheduleTime = fmt.Sprintf("%02d:%02d", h, m)
	}
	if opts.ScheduleType == "weekly" {
		if len(opts.ScheduleDays) == 0 {
			return nil, apperrors.BadRequest("selecione ao menos um dia da semana")
		}
		for _, day := range opts.ScheduleDays {
			if day < 0 || day > 6 {
				return nil, apperrors.BadRequest("dia da semana inválido")
			}
		}
	}
	if opts.ScheduleType == "interval" {
		if opts.IntervalMin < 5 {
			return nil, apperrors.BadRequest("intervalo mínimo é 5 minutos")
		}
		if opts.IntervalMin > 1440 {
			return nil, apperrors.BadRequest("para intervalos de 24h ou mais, use o tipo 'daily'")
		}
		if (opts.WindowStart != "" && opts.WindowEnd == "") || (opts.WindowStart == "" && opts.WindowEnd != "") {
			return nil, apperrors.BadRequest("informe início e fim da janela de horário, ou deixe ambos vazios")
		}
		if opts.WindowStart != "" {
			sh, sm, err := validateScheduleTime(opts.WindowStart)
			if err != nil {
				return nil, apperrors.BadRequest("horário de início da janela inválido")
			}
			eh, em, err := validateScheduleTime(opts.WindowEnd)
			if err != nil {
				return nil, apperrors.BadRequest("horário de fim da janela inválido")
			}
			opts.WindowStart = fmt.Sprintf("%02d:%02d", sh, sm)
			opts.WindowEnd = fmt.Sprintf("%02d:%02d", eh, em)
			if opts.WindowStart == opts.WindowEnd {
				return nil, apperrors.BadRequest("início e fim da janela não podem ser iguais")
			}
		}
	}

	if opts.ScheduleType == "queue" {
		if opts.QueuePosition < 0 {
			return nil, apperrors.BadRequest("posição na fila inválida")
		}
		if opts.ScheduleTime != "" {
			h, m, err := validateScheduleTime(opts.ScheduleTime)
			if err != nil {
				return nil, apperrors.BadRequest(err.Error())
			}
			opts.ScheduleTime = fmt.Sprintf("%02d:%02d", h, m)
		}
		if opts.ScheduledAt != nil && !opts.ScheduledAt.After(time.Now()) {
			return nil, apperrors.BadRequest("horário no passado: escolha uma data e hora futuras")
		}
		// Grupo sempre o estável do dono+canal: QueueGroupID vindo
		// do cliente não entra na fila de outro dono/canal.
		opts.QueueGroupID = stableQueueGroupID(ownerID, channelID)
	}

	limit, _ := s.repo.CountByOwner(ctx, ownerID)
	if limit >= 50 {
		return nil, fmt.Errorf("limite de 50 agendamentos ativos atingido")
	}

	id := fmt.Sprintf("sch_%d_%d", time.Now().UnixNano(), ownerID)

	nextRunAt := time.Now().UTC()
	switch {
	case opts.ScheduleType == "once" && opts.ScheduledAt != nil:
		nextRunAt = *opts.ScheduledAt
	case opts.ScheduleType == "daily":
		nextRunAt = nextDailyWeeklyRun(opts.ScheduleTime, nil, time.Now())
	case opts.ScheduleType == "weekly":
		nextRunAt = nextDailyWeeklyRun(opts.ScheduleTime, opts.ScheduleDays, time.Now())
	case opts.ScheduleType == "interval":
		nextRunAt = time.Now().Add(time.Duration(opts.IntervalMin) * time.Minute).UTC()
		if opts.WindowStart != "" {
			// Primeira execução também respeita a janela (inclusive
			// overnight), não só as seguintes.
			nextRunAt = adjustToWindow(nextRunAt, opts.WindowStart, opts.WindowEnd).UTC()
		}
	}

	var scheduleDaysStr string
	if len(opts.ScheduleDays) > 0 {
		b, _ := json.Marshal(opts.ScheduleDays)
		scheduleDaysStr = string(b)
	}

	buildPost := func() *models.ScheduledPost {
		return &models.ScheduledPost{
			ID:            id,
			OwnerID:       ownerID,
			ChannelID:     channelID,
			ChannelTitle:  channel.Title,
			PostData:      postData,
			ScheduleType:  opts.ScheduleType,
			ScheduleTime:  opts.ScheduleTime,
			ScheduledAt:   opts.ScheduledAt,
			ScheduleDays:  scheduleDaysStr,
			NextRunAt:     nextRunAt,
			RepeatUntil:   opts.RepeatUntil,
			IntervalMin:   opts.IntervalMin,
			WindowStart:   opts.WindowStart,
			WindowEnd:     opts.WindowEnd,
			QueueGroupID:  opts.QueueGroupID,
			QueuePosition: opts.QueuePosition,
			LoopQueue:     opts.LoopQueue,
			PinMessage:    opts.PinMessage,
			AutoDeleteMin: opts.AutoDeleteMin,
			Status:        "pending",
			SentCount:     0,
		}
	}
	checkRepeatUntil := func() error {
		// RepeatUntil não barrava nem o primeiro envio (médio):
		// limite antes/no primeiro disparo é pedido inválido, não
		// agendamento que nasce morto ou dispara fora do limite.
		if opts.RepeatUntil != nil && !opts.RepeatUntil.After(nextRunAt) {
			return apperrors.BadRequest("repeatUntil deve ser depois do primeiro envio")
		}
		return nil
	}

	var post *models.ScheduledPost
	if opts.ScheduleType != "queue" {
		if err := checkRepeatUntil(); err != nil {
			return nil, err
		}
		post = buildPost()
		if err := s.repo.Create(ctx, post); err != nil {
			return nil, err
		}
	} else {
		// Fila: grupo estável, posição única entre os vivos e cada
		// item com o horário agendado dele — ScheduledAt explícito
		// vale para qualquer posição, ScheduleTime é a próxima
		// ocorrência daquele HH:MM. Pausado é pulado no disparo.
		// Nunca "agora" sem horário explícito.
		// Leitura do grupo + posição + criação na mesma transação
		// com advisory lock por grupo (e mutex local p/ SQLite):
		// duas criações concorrentes não pegam a mesma posição.
		// O índice único parcial (migration 0018) é o backstop.
		s.queueCreateMu.Lock()
		defer s.queueCreateMu.Unlock()
		err := s.repo.WithTransaction(ctx, func(tx *gorm.DB) error {
			if err := repositories.AdvisoryLock(tx, "queue:"+opts.QueueGroupID); err != nil {
				return err
			}
			var group []models.ScheduledPost
			if err := tx.Where("schedule_type = 'queue' AND status IN ('pending', 'paused', 'processing', 'sent') AND (queue_group_id = ? OR (queue_group_id = '' AND owner_id = ? AND channel_id = ?))",
				opts.QueueGroupID, ownerID, channelID).
				Order("queue_position ASC, created_at ASC, id ASC").
				Find(&group).Error; err != nil {
				return err
			}
			maxPos := 0
			for i := range group {
				item := &group[i]
				if item.Status != "pending" && item.Status != "paused" && item.Status != "processing" {
					continue
				}
				if item.QueuePosition > maxPos {
					maxPos = item.QueuePosition
				}
				if opts.QueuePosition > 0 && item.QueuePosition == opts.QueuePosition {
					return apperrors.New(409, fmt.Sprintf("posição %d já ocupada na fila", opts.QueuePosition))
				}
			}
			if opts.QueuePosition == 0 {
				opts.QueuePosition = maxPos + 1
			}
			slot := opts.ScheduleTime
			if slot == "" && opts.ScheduledAt != nil {
				slot = opts.ScheduledAt.In(utils.BrazilTZ()).Format("15:04")
			}
			if slot == "" {
				// Sem horário explícito (PostBuilder): slot no
				// horário da criação, próxima ocorrência (amanhã
				// neste horário), nunca na hora.
				slot = time.Now().In(utils.BrazilTZ()).Format("15:04")
			}
			opts.ScheduleTime = slot
			if opts.ScheduledAt != nil {
				// Horário explícito do item, em qualquer posição:
				// envia nele, sem estimativa por posição.
				nextRunAt = opts.ScheduledAt.UTC()
				scheduledAt := nextRunAt
				opts.ScheduledAt = &scheduledAt
			} else {
				nextRunAt = nextDailyWeeklyRun(slot, nil, time.Now())
			}
			if err := checkRepeatUntil(); err != nil {
				return err
			}
			post = buildPost()
			return tx.Create(post).Error
		})
		if err != nil {
			if isUniqueViolation(err) {
				return nil, apperrors.New(409, "posição já ocupada na fila")
			}
			return nil, appErrorOrInternal(err)
		}
	}

	if s.queue != nil {
		_ = s.queue.Add(ctx, post.ID, post.NextRunAt)
	}
	s.Wake()

	return post, nil
}

// isUniqueViolation reconhece violação de índice único nos dois
// dialetos (backstop da posição de fila).
func isUniqueViolation(err error) bool {
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique") || strings.Contains(msg, "duplicate key")
}

func (s *SchedulerService) CancelScheduledPost(ctx context.Context, id string, ownerID int64) error {
	post, err := s.getOwnedSchedule(ctx, id, ownerID)
	if err != nil {
		return err
	}
	ok, err := s.repo.TransitionStatus(ctx, id, []string{"pending", "paused", "cancelled"}, "cancelled")
	if err != nil {
		return err
	}
	if !ok {
		return conflictTransition("cancelar", post.Status)
	}

	if s.queue != nil {
		_ = s.queue.Remove(ctx, id)
	}
	s.Wake()
	if post.ScheduleType == "queue" {
		s.promoteQueueHead(ctx, post, false)
	}

	return nil
}

func (s *SchedulerService) PauseScheduledPost(ctx context.Context, id string, ownerID int64) error {
	post, err := s.getOwnedSchedule(ctx, id, ownerID)
	if err != nil {
		return err
	}
	ok, err := s.repo.TransitionStatus(ctx, id, []string{"pending", "paused"}, "paused")
	if err != nil {
		return err
	}
	if !ok {
		return conflictTransition("pausar", post.Status)
	}

	if s.queue != nil {
		_ = s.queue.Remove(ctx, id)
	}
	s.Wake()
	// Pausado é pulado: os seguintes seguem nos horários deles.

	return nil
}

func (s *SchedulerService) ResumeScheduledPost(ctx context.Context, id string, ownerID int64) error {
	post, err := s.getOwnedSchedule(ctx, id, ownerID)
	if err != nil {
		return err
	}
	ok, err := s.repo.TransitionStatus(ctx, id, []string{"paused", "pending"}, "pending")
	if err != nil {
		return err
	}
	if !ok {
		return conflictTransition("retomar", post.Status)
	}

	nextRunAt := post.NextRunAt
	// Retomar depois do horário: recorrente vai para a próxima
	// ocorrência futura em vez de disparar atrasado na hora (once
	// e fila vencidos disparam ao retomar: o horário deles já
	// passou enquanto estavam pausados/pulados).
	if post.Status == "paused" && !nextRunAt.After(time.Now()) {
		switch post.ScheduleType {
		case "daily":
			nextRunAt = nextDailyWeeklyRun(post.ScheduleTime, nil, time.Now())
		case "weekly":
			nextRunAt = nextDailyWeeklyRun(post.ScheduleTime, parseScheduleDays(post.ScheduleDays), time.Now())
		case "interval":
			intervalMin := post.IntervalMin
			if intervalMin < 5 {
				intervalMin = 5
			}
			nextRunAt = time.Now().Add(time.Duration(intervalMin) * time.Minute).UTC()
			if post.WindowStart != "" && post.WindowEnd != "" {
				nextRunAt = adjustToWindow(nextRunAt, post.WindowStart, post.WindowEnd).UTC()
			}
		}
		if !nextRunAt.Equal(post.NextRunAt) {
			if _, err := s.repo.UpdateNextRunAtIfPending(ctx, id, nextRunAt); err != nil {
				return err
			}
		}
	}

	if s.queue != nil {
		_ = s.queue.Add(ctx, post.ID, nextRunAt)
	}
	s.Wake()

	return nil
}

func (s *SchedulerService) GetUserSchedules(ctx context.Context, ownerID int64) ([]models.ScheduledPost, error) {
	return s.repo.GetByOwner(ctx, ownerID)
}

func (s *SchedulerService) DeleteScheduledPost(ctx context.Context, id string, ownerID int64) error {
	post, err := s.getOwnedSchedule(ctx, id, ownerID)
	if err != nil {
		return err
	}
	ok, err := s.repo.Delete(ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		return conflictTransition("excluir", post.Status)
	}

	if s.queue != nil {
		_ = s.queue.Remove(ctx, id)
	}
	s.Wake()
	if post.ScheduleType == "queue" {
		s.promoteQueueHead(ctx, post, false)
	}

	return nil
}

func (s *SchedulerService) UpdateScheduleTime(ctx context.Context, id string, ownerID int64, nextRunAt *time.Time, scheduleTime string) error {
	post, err := s.getOwnedSchedule(ctx, id, ownerID)
	if err != nil {
		return err
	}
	if scheduleTime != "" {
		if _, _, err := validateScheduleTime(scheduleTime); err != nil {
			return apperrors.BadRequest(err.Error())
		}
		if nextRunAt == nil {
			switch post.ScheduleType {
			case "daily":
				next := nextDailyWeeklyRun(scheduleTime, nil, time.Now())
				nextRunAt = &next
			case "weekly":
				next := nextDailyWeeklyRun(scheduleTime, parseScheduleDays(post.ScheduleDays), time.Now())
				nextRunAt = &next
			}
		}
	}
	ok, err := s.repo.UpdateScheduleTime(ctx, id, nextRunAt, scheduleTime)
	if err != nil {
		return err
	}
	if !ok {
		return conflictTransition("editar", post.Status)
	}

	if nextRunAt != nil && s.queue != nil {
		_ = s.queue.Add(ctx, id, *nextRunAt)
	}
	s.Wake()

	return nil
}

func (s *SchedulerService) UpdateScheduleInterval(ctx context.Context, id string, ownerID int64, intervalMin int, windowStart, windowEnd string) error {
	post, err := s.getOwnedSchedule(ctx, id, ownerID)
	if err != nil {
		return err
	}
	if intervalMin < 5 {
		return apperrors.BadRequest("intervalo mínimo é 5 minutos")
	}
	if intervalMin > 1440 {
		return apperrors.BadRequest("para intervalos de 24h ou mais, use o tipo 'daily'")
	}

	normStart := ""
	normEnd := ""
	if windowStart != "" || windowEnd != "" {
		if windowStart == "" || windowEnd == "" {
			return apperrors.BadRequest("informe início e fim da janela de horário, ou deixe ambos vazios")
		}
		sh, sm, err := validateScheduleTime(windowStart)
		if err != nil {
			return apperrors.BadRequest("horário de início da janela inválido")
		}
		eh, em, err := validateScheduleTime(windowEnd)
		if err != nil {
			return apperrors.BadRequest("horário de fim da janela inválido")
		}
		normStart = fmt.Sprintf("%02d:%02d", sh, sm)
		normEnd = fmt.Sprintf("%02d:%02d", eh, em)
		if normStart == normEnd {
			return apperrors.BadRequest("início e fim da janela não podem ser iguais")
		}
	}

	ok, err := s.repo.UpdateScheduleInterval(ctx, id, intervalMin, normStart, normEnd)
	if err != nil {
		return err
	}
	if !ok {
		return conflictTransition("editar", post.Status)
	}
	return nil
}

func (s *SchedulerService) UpdateSchedulePinMessage(ctx context.Context, id string, ownerID int64, pinMessage bool) error {
	post, err := s.getOwnedSchedule(ctx, id, ownerID)
	if err != nil {
		return err
	}
	ok, err := s.repo.UpdatePinMessage(ctx, id, pinMessage)
	if err != nil {
		return err
	}
	if !ok {
		return conflictTransition("editar", post.Status)
	}
	return nil
}

func (s *SchedulerService) UpdateScheduleAutoDelete(ctx context.Context, id string, ownerID int64, autoDeleteMin int) error {
	post, err := s.getOwnedSchedule(ctx, id, ownerID)
	if err != nil {
		return err
	}
	if err := validateAutoDeleteMin(autoDeleteMin); err != nil {
		return err
	}
	ok, err := s.repo.UpdateAutoDelete(ctx, id, autoDeleteMin)
	if err != nil {
		return err
	}
	if !ok {
		return conflictTransition("editar", post.Status)
	}
	return nil
}

func (s *SchedulerService) GetScheduleByID(ctx context.Context, id string) (*models.ScheduledPost, error) {
	return s.repo.GetByID(ctx, id)
}

// getOwnedSchedule carrega o agendamento conferindo a posse:
// inexistente e de outro dono são o mesmo 404 (sem oráculo de
// existência); erro de banco é 500, não 404.
func (s *SchedulerService) getOwnedSchedule(ctx context.Context, id string, ownerID int64) (*models.ScheduledPost, error) {
	post, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, notFoundOrInternal(err)
	}
	if post == nil || post.OwnerID != ownerID {
		return nil, apperrors.ErrNotFound
	}
	return post, nil
}

// ScheduleTimingEdit é a edição de tipo/data/hora de um
// agendamento (PATCH /api/schedule/:id). Campo nil = mantém o
// atual; os valores novos são combinados com os existentes antes
// de validar e recalcular o próximo disparo.
type ScheduleTimingEdit struct {
	ScheduleType *string
	ScheduledAt  *time.Time
	ScheduleTime *string
	ScheduleDays []int
	IntervalMin  *int
	WindowStart  *string
	WindowEnd    *string
}

// UpdateScheduleTiming edita tipo (once/daily/weekly/interval),
// data/hora e janela, recalculando nextRunAt e a fila. Horário
// único no passado é 400.
func (s *SchedulerService) UpdateScheduleTiming(ctx context.Context, id string, ownerID int64, edit ScheduleTimingEdit) error {
	post, err := s.getOwnedSchedule(ctx, id, ownerID)
	if err != nil {
		return err
	}

	scheduleType := post.ScheduleType
	if edit.ScheduleType != nil {
		scheduleType = *edit.ScheduleType
	}
	scheduleTime := post.ScheduleTime
	if edit.ScheduleTime != nil {
		scheduleTime = *edit.ScheduleTime
	}
	scheduleDays := parseScheduleDays(post.ScheduleDays)
	if len(edit.ScheduleDays) > 0 {
		scheduleDays = edit.ScheduleDays
	}
	intervalMin := post.IntervalMin
	if edit.IntervalMin != nil {
		intervalMin = *edit.IntervalMin
	}
	windowStart := post.WindowStart
	if edit.WindowStart != nil {
		windowStart = *edit.WindowStart
	}
	windowEnd := post.WindowEnd
	if edit.WindowEnd != nil {
		windowEnd = *edit.WindowEnd
	}

	updates := map[string]interface{}{"schedule_type": scheduleType}
	var nextRunAt time.Time

	switch scheduleType {
	case "once":
		scheduledAt := edit.ScheduledAt
		if scheduledAt == nil {
			scheduledAt = post.ScheduledAt
		}
		if scheduledAt == nil {
			return apperrors.BadRequest("informe a data e hora do agendamento")
		}
		if !scheduledAt.After(time.Now()) {
			return apperrors.BadRequest("horário no passado: escolha uma data e hora futuras")
		}
		nextRunAt = scheduledAt.UTC()
		updates["scheduled_at"] = nextRunAt
		updates["schedule_time"] = nextRunAt.In(utils.BrazilTZ()).Format("15:04")
		updates["schedule_days"] = ""
	case "daily", "weekly":
		h, m, err := validateScheduleTime(scheduleTime)
		if err != nil {
			return apperrors.BadRequest(err.Error())
		}
		scheduleTime = fmt.Sprintf("%02d:%02d", h, m)
		if scheduleType == "weekly" {
			if len(scheduleDays) == 0 {
				return apperrors.BadRequest("selecione ao menos um dia da semana")
			}
			for _, day := range scheduleDays {
				if day < 0 || day > 6 {
					return apperrors.BadRequest("dia da semana inválido")
				}
			}
			daysJSON, _ := json.Marshal(scheduleDays)
			updates["schedule_days"] = string(daysJSON)
			nextRunAt = nextDailyWeeklyRun(scheduleTime, scheduleDays, time.Now())
		} else {
			updates["schedule_days"] = ""
			nextRunAt = nextDailyWeeklyRun(scheduleTime, nil, time.Now())
		}
		updates["schedule_time"] = scheduleTime
		updates["scheduled_at"] = nil
	case "interval":
		if intervalMin < 5 {
			return apperrors.BadRequest("intervalo mínimo é 5 minutos")
		}
		if intervalMin > 1440 {
			return apperrors.BadRequest("para intervalos de 24h ou mais, use o tipo 'daily'")
		}
		if (windowStart != "" && windowEnd == "") || (windowStart == "" && windowEnd != "") {
			return apperrors.BadRequest("informe início e fim da janela de horário, ou deixe ambos vazios")
		}
		if windowStart != "" {
			sh, sm, err := validateScheduleTime(windowStart)
			if err != nil {
				return apperrors.BadRequest("horário de início da janela inválido")
			}
			eh, em, err := validateScheduleTime(windowEnd)
			if err != nil {
				return apperrors.BadRequest("horário de fim da janela inválido")
			}
			windowStart = fmt.Sprintf("%02d:%02d", sh, sm)
			windowEnd = fmt.Sprintf("%02d:%02d", eh, em)
			if windowStart == windowEnd {
				return apperrors.BadRequest("início e fim da janela não podem ser iguais")
			}
		}
		updates["interval_min"] = intervalMin
		updates["window_start"] = windowStart
		updates["window_end"] = windowEnd
		nextRunAt = time.Now().Add(time.Duration(intervalMin) * time.Minute).UTC()
		if windowStart != "" {
			nextRunAt = adjustToWindow(nextRunAt, windowStart, windowEnd).UTC()
		}
	case "queue":
		// Edição de item de fila (dashboard manda nextRunAt): o
		// horário vira o slot do item; grupo/posição existentes são
		// mantidos, conversão para fila entra no fim do grupo
		// estável do canal. A guarda de cabeça do claim continua
		// valendo: horário editado não fura a ordem.
		scheduledAt := edit.ScheduledAt
		if scheduledAt == nil {
			return apperrors.BadRequest("informe a data e hora do agendamento")
		}
		if !scheduledAt.After(time.Now()) {
			return apperrors.BadRequest("horário no passado: escolha uma data e hora futuras")
		}
		nextRunAt = scheduledAt.UTC()
		// Horário explícito gravado: promoção não antecipa.
		updates["scheduled_at"] = nextRunAt
		updates["schedule_time"] = nextRunAt.In(utils.BrazilTZ()).Format("15:04")
		updates["schedule_days"] = ""
		groupID := post.QueueGroupID
		if groupID == "" {
			groupID = stableQueueGroupID(ownerID, post.ChannelID)
		}
		updates["queue_group_id"] = groupID
		if post.ScheduleType != "queue" || post.QueuePosition <= 0 {
			group, err := s.repo.GetQueueGroup(ctx, groupID)
			if err != nil {
				return err
			}
			maxPos := 0
			for i := range group {
				if group[i].ID != id && group[i].QueuePosition > maxPos &&
					(group[i].Status == "pending" || group[i].Status == "paused" || group[i].Status == "processing") {
					maxPos = group[i].QueuePosition
				}
			}
			updates["queue_position"] = maxPos + 1
		}
	default:
		return apperrors.BadRequest("tipo de agendamento inválido para edição")
	}

	// Sair do tipo queue libera a vez no grupo antigo.
	if post.ScheduleType == "queue" && scheduleType != "queue" {
		updates["queue_group_id"] = ""
		updates["queue_position"] = 0
	}

	updates["next_run_at"] = nextRunAt
	ok, err := s.repo.UpdateFields(ctx, id, updates)
	if err != nil {
		return err
	}
	if !ok {
		return conflictTransition("editar", post.Status)
	}
	if s.queue != nil {
		if post.Status == "pending" {
			_ = s.queue.Add(ctx, id, nextRunAt)
		} else {
			_ = s.queue.Remove(ctx, id)
		}
	}
	s.Wake()
	if post.ScheduleType == "queue" && scheduleType != "queue" {
		s.promoteQueueHead(ctx, post, false)
	}
	return nil
}

func parseScheduleDays(raw string) []int {
	if raw == "" {
		return nil
	}
	var days []int
	if err := json.Unmarshal([]byte(raw), &days); err != nil {
		return nil
	}
	return days
}
