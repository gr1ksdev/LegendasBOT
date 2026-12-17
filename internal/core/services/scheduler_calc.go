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

// nextOccurrenceBase é a referência da próxima ocorrência: o maior
// entre o envio e o horário que estava agendado. Envio atrasado mais
// de um dia não pula o slot de hoje (antes calculateNextDaily era
// sempre "amanhã"); envio adiantado não repete o slot de hoje.
func nextOccurrenceBase(post *models.ScheduledPost, sentAt time.Time) time.Time {
	if post.NextRunAt.After(sentAt) {
		return post.NextRunAt
	}
	return sentAt
}

func (s *SchedulerService) calculateNextDaily(post *models.ScheduledPost, sentAt time.Time) *time.Time {
	next := nextDailyWeeklyRun(post.ScheduleTime, nil, nextOccurrenceBase(post, sentAt))
	return &next
}

func (s *SchedulerService) calculateNextWeekly(post *models.ScheduledPost, sentAt time.Time) *time.Time {
	var days []int
	if post.ScheduleDays != "" {
		_ = json.Unmarshal([]byte(post.ScheduleDays), &days)
	}
	next := nextDailyWeeklyRun(post.ScheduleTime, days, nextOccurrenceBase(post, sentAt))
	return &next
}

func (s *SchedulerService) calculateNextInterval(post *models.ScheduledPost, sentAt time.Time) *time.Time {
	intervalMin := post.IntervalMin
	if intervalMin < 5 {
		intervalMin = 5
	}
	next := nextOccurrenceBase(post, sentAt).Add(time.Duration(intervalMin) * time.Minute)

	if post.WindowStart != "" && post.WindowEnd != "" {
		next = adjustToWindow(next, post.WindowStart, post.WindowEnd)
	}

	result := next.UTC()
	return &result
}

// promoteQueueHead mantém o nome histórico, mas não há mais
// promoção de cabeça: cada item da fila envia no horário agendado
// dele e pausado é pulado sem travar os seguintes (Gabriel,
// 2026-12-17). O que resta é o LoopQueue: quando nenhum item vivo
// resta (pending/paused/processing) e algum pede loop, os enviados
// voltam a pending, cada um na próxima ocorrência do horário dele.
// allowLoop só no avanço pós-envio: cancelar/excluir não ressuscita
// os já enviados de uma fila em loop.
func (s *SchedulerService) promoteQueueHead(ctx context.Context, changed *models.ScheduledPost, allowLoop bool) {
	if changed == nil || !allowLoop {
		return
	}
	queueGroupID := changed.QueueGroupID
	if queueGroupID == "" {
		queueGroupID = stableQueueGroupID(changed.OwnerID, changed.ChannelID)
	}
	posts, err := s.repo.GetQueueGroupFor(ctx, queueGroupID, changed.OwnerID, changed.ChannelID)
	if err != nil {
		logger.ErrorCtx(ctx, "SCHEDULER", "Erro ao buscar fila %s: %v", queueGroupID, err)
		return
	}
	loop := false
	for i := range posts {
		switch posts[i].Status {
		case "pending", "paused", "processing":
			return // ainda há item vivo (pausado inclusive)
		}
		if posts[i].LoopQueue {
			loop = true
		}
	}
	if !loop || len(posts) == 0 {
		logger.InfoCtx(ctx, "SCHEDULER", "Fila %s concluída", queueGroupID)
		return
	}
	s.resetQueue(ctx, queueGroupID, posts)
}

// resetQueue reinicia uma fila com LoopQueue: enviados voltam a
// pending (transição guardada a partir de sent), cada um na próxima
// ocorrência do ScheduleTime dele (ou do horário do ScheduledAt).
func (s *SchedulerService) resetQueue(ctx context.Context, queueGroupID string, posts []models.ScheduledPost) {
	now := time.Now()
	for i := range posts {
		if posts[i].Status != "sent" {
			continue
		}
		if ok, err := s.repo.TransitionStatus(ctx, posts[i].ID, []string{"sent"}, "pending"); err != nil || !ok {
			logger.ErrorCtx(ctx, "SCHEDULER", "Erro ao reiniciar item %s da fila %s (ok=%v): %v", posts[i].ID, queueGroupID, ok, err)
			continue
		}
		slot := posts[i].ScheduleTime
		if slot == "" && posts[i].ScheduledAt != nil {
			slot = posts[i].ScheduledAt.In(utils.BrazilTZ()).Format("15:04")
		}
		if slot == "" {
			slot = posts[i].NextRunAt.In(utils.BrazilTZ()).Format("15:04")
		}
		nextRun := nextDailyWeeklyRun(slot, nil, now)
		if updated, err := s.repo.UpdateNextRunAtIfPending(ctx, posts[i].ID, nextRun); err == nil && updated && s.queue != nil {
			_ = s.queue.Add(ctx, posts[i].ID, nextRun)
		}
	}
	s.Wake()
	logger.InfoCtx(ctx, "SCHEDULER", "Fila %s reiniciada (loop)", queueGroupID)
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
