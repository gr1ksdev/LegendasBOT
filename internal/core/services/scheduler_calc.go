package services

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/utils"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
)

// nextDailyWeeklyRun é a próxima ocorrência futura de um horário
// "HH:MM" (America/Sao_Paulo) nos dias da semana dados (vazio =
// todo dia), incluindo hoje se o horário ainda não passou. Usado na
// criação e na edição; calculateNextDaily/Weekly são a ocorrência
// seguinte depois de um envio.
func nextDailyWeeklyRun(scheduleTime string, days []int, from time.Time) time.Time {
	brazilTZ := utils.BrazilTZ()
	now := from.In(brazilTZ)
	hour, min := parseHHMM(scheduleTime)
	for i := 0; i <= 7; i++ {
		day := now.AddDate(0, 0, i)
		if len(days) > 0 {
			match := false
			for _, d := range days {
				if int(day.Weekday()) == d {
					match = true
					break
				}
			}
			if !match {
				continue
			}
		}
		candidate := time.Date(day.Year(), day.Month(), day.Day(), hour, min, 0, 0, brazilTZ).UTC()
		if candidate.After(from.UTC()) {
			return candidate
		}
	}
	// Inalcançável com days válidos; devolve amanhã por segurança.
	return time.Date(now.Year(), now.Month(), now.Day()+1, hour, min, 0, 0, brazilTZ).UTC()
}

func (s *SchedulerService) calculateNextDaily(post *models.ScheduledPost) *time.Time {
	brazilTZ := utils.BrazilTZ()
	now := time.Now().In(brazilTZ)
	hour, min := parseHHMM(post.ScheduleTime)
	next := time.Date(now.Year(), now.Month(), now.Day()+1, hour, min, 0, 0, brazilTZ).UTC()
	return &next
}

func (s *SchedulerService) calculateNextWeekly(post *models.ScheduledPost) *time.Time {
	brazilTZ := utils.BrazilTZ()
	now := time.Now().In(brazilTZ)
	hour, min := parseHHMM(post.ScheduleTime)

	var days []int
	if post.ScheduleDays != "" {
		_ = json.Unmarshal([]byte(post.ScheduleDays), &days)
	}
	if len(days) == 0 {
		days = []int{0, 1, 2, 3, 4, 5, 6}
	}

	for i := 1; i <= 7; i++ {
		nextDay := now.AddDate(0, 0, i)
		for _, d := range days {
			if int(nextDay.Weekday()) == d {
				result := time.Date(nextDay.Year(), nextDay.Month(), nextDay.Day(), hour, min, 0, 0, brazilTZ).UTC()
				return &result
			}
		}
	}
	return nil
}

func (s *SchedulerService) calculateNextInterval(post *models.ScheduledPost, sentAt time.Time) *time.Time {
	intervalMin := post.IntervalMin
	if intervalMin < 5 {
		intervalMin = 5
	}
	next := sentAt.Add(time.Duration(intervalMin) * time.Minute)

	if post.WindowStart != "" && post.WindowEnd != "" {
		next = adjustToWindow(next, post.WindowStart, post.WindowEnd)
	}

	result := next.UTC()
	return &result
}

func (s *SchedulerService) advanceQueue(ctx context.Context, sentPost *models.ScheduledPost) {
	if sentPost.QueueGroupID == "" {
		return
	}

	posts, err := s.repo.GetQueueGroup(ctx, sentPost.QueueGroupID)
	if err != nil {
		logger.ErrorCtx(ctx, "SCHEDULER", "Erro ao buscar fila %s: %v", sentPost.QueueGroupID, err)
		return
	}

	var nextPost *models.ScheduledPost
	for i := range posts {
		if posts[i].QueuePosition > sentPost.QueuePosition && posts[i].Status == "pending" {
			nextPost = &posts[i]
			break
		}
	}

	if nextPost != nil {
		brazilTZ := utils.BrazilTZ()
		now := time.Now().In(brazilTZ)
		hour, min := parseHHMM(sentPost.ScheduleTime)
		nextRun := time.Date(now.Year(), now.Month(), now.Day()+1, hour, min, 0, 0, brazilTZ).UTC()
		_ = s.repo.UpdateNextRunAt(ctx, nextPost.ID, nextRun)
		if s.queue != nil {
			_ = s.queue.Add(ctx, nextPost.ID, nextRun)
		}
		s.Wake()
		logger.InfoCtx(ctx, "SCHEDULER", "Fila %s: próximo post %s agendado para %s", sentPost.QueueGroupID, nextPost.ID, nextRun.Format("02/01 15:04"))
	} else if sentPost.LoopQueue {
		s.resetQueue(ctx, sentPost.QueueGroupID, posts, sentPost.ScheduleTime)
	} else {
		logger.InfoCtx(ctx, "SCHEDULER", "Fila %s concluída", sentPost.QueueGroupID)
	}
}

func (s *SchedulerService) resetQueue(ctx context.Context, queueGroupID string, posts []models.ScheduledPost, scheduleTime string) {
	brazilTZ := utils.BrazilTZ()
	now := time.Now().In(brazilTZ)
	hour, min := parseHHMM(scheduleTime)
	nextRun := time.Date(now.Year(), now.Month(), now.Day()+1, hour, min, 0, 0, brazilTZ).UTC()

	for i := range posts {
		if posts[i].Status == "sent" {
			_ = s.repo.UpdateStatus(ctx, posts[i].ID, "pending")
		}
	}

	if len(posts) > 0 {
		_ = s.repo.UpdateNextRunAt(ctx, posts[0].ID, nextRun)
		if s.queue != nil {
			_ = s.queue.Add(ctx, posts[0].ID, nextRun)
		}
		s.Wake()
	}
	logger.InfoCtx(ctx, "SCHEDULER", "Fila %s reiniciada, próximo: %s", queueGroupID, nextRun.Format("02/01 15:04"))
}

func parseHHMM(s string) (int, int) {
	hour, min, err := validateScheduleTime(s)
	if err != nil {
		return 12, 0
	}
	return hour, min
}

func validateScheduleTime(s string) (int, int, error) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) != 2 || len(parts[0]) != 2 || len(parts[1]) != 2 {
		return 0, 0, fmt.Errorf("horário inválido, use HH:MM")
	}
	hour, err := strconv.Atoi(parts[0])
	if err != nil || hour < 0 || hour > 23 {
		return 0, 0, fmt.Errorf("hora inválida, use HH:MM")
	}
	min, err := strconv.Atoi(parts[1])
	if err != nil || min < 0 || min > 59 {
		return 0, 0, fmt.Errorf("minuto inválido, use HH:MM")
	}
	return hour, min, nil
}

// adjustToWindow empurra o horário para dentro da janela diária,
// inclusive janela que cruza a meia-noite (ex.: 22:00–06:00, em que
// a comparação simples start<end empurrava tudo para o dia seguinte).
func adjustToWindow(next time.Time, windowStart, windowEnd string) time.Time {
	brazilTZ := utils.BrazilTZ()
	local := next.In(brazilTZ)
	startH, startM := parseHHMM(windowStart)
	endH, endM := parseHHMM(windowEnd)
	start := time.Date(local.Year(), local.Month(), local.Day(), startH, startM, 0, 0, brazilTZ)
	end := time.Date(local.Year(), local.Month(), local.Day(), endH, endM, 0, 0, brazilTZ)

	if start.Before(end) {
		// Janela normal no mesmo dia.
		if local.Before(start) {
			return start
		}
		if !local.Before(end) {
			return start.AddDate(0, 0, 1)
		}
		return next
	}
	// Janela overnight (start >= end): válido de start até meia-noite
	// e da meia-noite até end. Fora disso, próximo start é hoje.
	if !local.Before(start) || local.Before(end) {
		return next
	}
	return start
}
