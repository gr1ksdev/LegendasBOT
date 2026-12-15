package services

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/utils"
	apperrors "github.com/leirbagxis/FreddyBot/pkg/errors"
)

// CRUD methods

func (s *SchedulerService) CreateScheduledPost(ctx context.Context, ownerID, channelID int64, postData string, opts ScheduleOptions) (*models.ScheduledPost, error) {
	channel, err := s.channelRepo.GetChannelByIDLight(ctx, channelID)
	if err != nil || channel.OwnerID != ownerID {
		return nil, apperrors.ErrForbidden
	}
	switch opts.ScheduleType {
	case "once", "daily", "weekly", "queue", "interval":
	default:
		return nil, apperrors.BadRequest("tipo de agendamento inválido")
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

	limit, _ := s.repo.CountByOwner(ctx, ownerID)
	if limit >= 50 {
		return nil, fmt.Errorf("limite de 50 agendamentos ativos atingido")
	}

	id := fmt.Sprintf("sch_%d_%d", time.Now().UnixNano(), ownerID)

	nextRunAt := time.Now().UTC()
	if opts.ScheduleType == "once" && opts.ScheduledAt != nil {
		nextRunAt = *opts.ScheduledAt
	} else if opts.ScheduleType == "daily" {
		nextRunAt = nextDailyWeeklyRun(opts.ScheduleTime, nil, time.Now())
	} else if opts.ScheduleType == "weekly" {
		nextRunAt = nextDailyWeeklyRun(opts.ScheduleTime, opts.ScheduleDays, time.Now())
	} else if opts.ScheduleType == "interval" {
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

	post := &models.ScheduledPost{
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

	if err := s.repo.Create(ctx, post); err != nil {
		return nil, err
	}

	if s.queue != nil {
		_ = s.queue.Add(ctx, post.ID, post.NextRunAt)
	}
	s.Wake()

	return post, nil
}

func (s *SchedulerService) CancelScheduledPost(ctx context.Context, id string, ownerID int64) error {
	_, err := s.getOwnedSchedule(ctx, id, ownerID)
	if err != nil {
		return err
	}
	if err := s.repo.UpdateStatus(ctx, id, "cancelled"); err != nil {
		return err
	}

	if s.queue != nil {
		_ = s.queue.Remove(ctx, id)
	}
	s.Wake()

	return nil
}

func (s *SchedulerService) PauseScheduledPost(ctx context.Context, id string, ownerID int64) error {
	_, err := s.getOwnedSchedule(ctx, id, ownerID)
	if err != nil {
		return err
	}
	if err := s.repo.UpdateStatus(ctx, id, "paused"); err != nil {
		return err
	}

	if s.queue != nil {
		_ = s.queue.Remove(ctx, id)
	}
	s.Wake()

	return nil
}

func (s *SchedulerService) ResumeScheduledPost(ctx context.Context, id string, ownerID int64) error {
	post, err := s.getOwnedSchedule(ctx, id, ownerID)
	if err != nil {
		return err
	}
	if err := s.repo.UpdateStatus(ctx, id, "pending"); err != nil {
		return err
	}

	if s.queue != nil {
		_ = s.queue.Add(ctx, post.ID, post.NextRunAt)
	}
	s.Wake()

	return nil
}

func (s *SchedulerService) GetUserSchedules(ctx context.Context, ownerID int64) ([]models.ScheduledPost, error) {
	return s.repo.GetByOwner(ctx, ownerID)
}

func (s *SchedulerService) DeleteScheduledPost(ctx context.Context, id string, ownerID int64) error {
	_, err := s.getOwnedSchedule(ctx, id, ownerID)
	if err != nil {
		return err
	}
	if err := s.repo.Delete(ctx, id); err != nil {
		return err
	}

	if s.queue != nil {
		_ = s.queue.Remove(ctx, id)
	}
	s.Wake()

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
	if err := s.repo.UpdateScheduleTime(ctx, id, nextRunAt, scheduleTime); err != nil {
		return err
	}

	if nextRunAt != nil && s.queue != nil {
		_ = s.queue.Add(ctx, id, *nextRunAt)
	}
	s.Wake()

	return nil
}

func (s *SchedulerService) UpdateScheduleInterval(ctx context.Context, id string, ownerID int64, intervalMin int, windowStart, windowEnd string) error {
	_, err := s.getOwnedSchedule(ctx, id, ownerID)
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
	}

	return s.repo.UpdateScheduleInterval(ctx, id, intervalMin, normStart, normEnd)
}

func (s *SchedulerService) UpdateSchedulePinMessage(ctx context.Context, id string, ownerID int64, pinMessage bool) error {
	_, err := s.getOwnedSchedule(ctx, id, ownerID)
	if err != nil {
		return err
	}
	return s.repo.UpdatePinMessage(ctx, id, pinMessage)
}

func (s *SchedulerService) UpdateScheduleAutoDelete(ctx context.Context, id string, ownerID int64, autoDeleteMin int) error {
	_, err := s.getOwnedSchedule(ctx, id, ownerID)
	if err != nil {
		return err
	}
	return s.repo.UpdateAutoDelete(ctx, id, autoDeleteMin)
}

func (s *SchedulerService) GetScheduleByID(ctx context.Context, id string) (*models.ScheduledPost, error) {
	return s.repo.GetByID(ctx, id)
}

// getOwnedSchedule carrega o agendamento conferindo a posse:
// inexistente é 404, de outro dono é 403 (nunca 500 genérico).
func (s *SchedulerService) getOwnedSchedule(ctx context.Context, id string, ownerID int64) (*models.ScheduledPost, error) {
	post, err := s.repo.GetByID(ctx, id)
	if err != nil || post == nil {
		return nil, apperrors.ErrNotFound
	}
	if post.OwnerID != ownerID {
		return nil, apperrors.ErrForbidden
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
	default:
		return apperrors.BadRequest("tipo de agendamento inválido para edição")
	}

	updates["next_run_at"] = nextRunAt
	if err := s.repo.UpdateFields(ctx, id, updates); err != nil {
		return err
	}
	if s.queue != nil {
		if post.Status == "pending" {
			_ = s.queue.Add(ctx, id, nextRunAt)
		} else {
			_ = s.queue.Remove(ctx, id)
		}
	}
	s.Wake()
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
