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
	} else if opts.ScheduleType == "daily" || opts.ScheduleType == "weekly" {
		brazilTZ := utils.BrazilTZ()
		now := time.Now().In(brazilTZ)
		hour, min := parseHHMM(opts.ScheduleTime)
		nextRun := time.Date(now.Year(), now.Month(), now.Day(), hour, min, 0, 0, brazilTZ).UTC()
		if nextRun.Before(time.Now().UTC()) {
			nextRun = time.Date(now.Year(), now.Month(), now.Day()+1, hour, min, 0, 0, brazilTZ).UTC()
		}
		nextRunAt = nextRun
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
	post, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if post.OwnerID != ownerID {
		return fmt.Errorf("não autorizado")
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
	post, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if post.OwnerID != ownerID {
		return fmt.Errorf("não autorizado")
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
	post, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if post.OwnerID != ownerID {
		return fmt.Errorf("não autorizado")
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
	post, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if post.OwnerID != ownerID {
		return fmt.Errorf("não autorizado")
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
	post, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if post.OwnerID != ownerID {
		return fmt.Errorf("não autorizado")
	}
	if scheduleTime != "" {
		if _, _, err := validateScheduleTime(scheduleTime); err != nil {
			return apperrors.BadRequest(err.Error())
		}
		if nextRunAt == nil {
			switch post.ScheduleType {
			case "daily":
				hour, min := parseHHMM(scheduleTime)
				now := time.Now().In(utils.BrazilTZ())
				next := time.Date(now.Year(), now.Month(), now.Day(), hour, min, 0, 0, utils.BrazilTZ()).UTC()
				if !next.After(time.Now().UTC()) {
					next = next.AddDate(0, 0, 1)
				}
				nextRunAt = &next
			case "weekly":
				copyPost := *post
				copyPost.ScheduleTime = scheduleTime
				if next := s.calculateNextWeekly(&copyPost); next != nil {
					nextRunAt = next
				}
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
	post, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if post.OwnerID != ownerID {
		return fmt.Errorf("não autorizado")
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
	post, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if post.OwnerID != ownerID {
		return fmt.Errorf("não autorizado")
	}
	return s.repo.UpdatePinMessage(ctx, id, pinMessage)
}

func (s *SchedulerService) UpdateScheduleAutoDelete(ctx context.Context, id string, ownerID int64, autoDeleteMin int) error {
	post, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if post.OwnerID != ownerID {
		return fmt.Errorf("não autorizado")
	}
	return s.repo.UpdateAutoDelete(ctx, id, autoDeleteMin)
}

func (s *SchedulerService) GetScheduleByID(ctx context.Context, id string) (*models.ScheduledPost, error) {
	return s.repo.GetByID(ctx, id)
}
