package services

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/mymmrac/telego"
)

// Start inicia o loop de processamento event-driven do scheduler.
func (s *SchedulerService) Start(ctx context.Context) {
	logger.Info("SCHEDULER", "Scheduler iniciado (event-driven com Redis ZSET)")

	for {
		select {
		case <-ctx.Done():
			logger.Info("SCHEDULER", "Scheduler encerrado")
			return
		default:
		}

		if s.queue == nil {
			logger.Error("SCHEDULER", "Fila do scheduler não inicializada")
			select {
			case <-ctx.Done():
				return
			case <-time.After(1 * time.Minute):
				continue
			}
		}

		// 1. Consultar o próximo item na fila Redis
		next, err := s.queue.Next(ctx)
		if err != nil {
			logger.Error("SCHEDULER", "Erro ao consultar próximo agendamento no Redis: %v", err)
			// Degradação graciosa: aguarda 3 minutos ou wake/shutdown antes de tentar reconectar/rebuild
			select {
			case <-ctx.Done():
				return
			case <-s.wakeCh:
				continue
			case <-time.After(3 * time.Minute):
				_ = s.RebuildQueue(ctx)
				continue
			}
		}

		now := time.Now().UTC()

		// 2. Se a fila estiver vazia, aguardar evento (wake) ou shutdown
		if next == nil {
			select {
			case <-ctx.Done():
				logger.Info("SCHEDULER", "Scheduler encerrado")
				return
			case <-s.wakeCh:
				continue
			}
		}

		// 3. Se o próximo item for no futuro, aguardar até a hora ou wake/shutdown
		delay := next.ScheduledAt.Sub(now)
		if delay > 0 {
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				logger.Info("SCHEDULER", "Scheduler encerrado")
				return
			case <-s.wakeCh:
				timer.Stop()
				continue
			case <-timer.C:
				// Hora chegou!
			}
		}

		// 4. Buscar todos os agendamentos vencidos até o momento
		dueItems, err := s.queue.Due(ctx, time.Now().UTC(), 20)
		if err != nil {
			logger.Error("SCHEDULER", "Erro ao buscar itens vencidos no Redis: %v", err)
			continue
		}

		if len(dueItems) == 0 {
			continue
		}

		var wg sync.WaitGroup
		for _, item := range dueItems {
			scheduleID := item.ScheduleID
			// Remover da fila temporariamente para evitar reprocessamento imediato
			if s.queue != nil {
				_ = s.queue.Remove(ctx, scheduleID)
			}

			// Tentar claim atômico no PostgreSQL
			claimed, claimErr := s.repo.ClaimSingle(ctx, scheduleID, time.Now())
			if claimErr != nil {
				logger.Error("SCHEDULER", "Erro ao tentar claim do post %s: %v", scheduleID, claimErr)
				continue
			}
			if !claimed {
				// Outro worker reivindicou ou o status não é mais pending
				logger.Bot("⏭️ Post %s não pôde ser reivindicado (não está mais pending ou claim já realizado)", scheduleID)
				continue
			}

			// Carregar o post atualizado do PostgreSQL
			post, getErr := s.repo.GetByID(ctx, scheduleID)
			if getErr != nil || post == nil {
				logger.Error("SCHEDULER", "Erro ao carregar post reivindicado %s: %v", scheduleID, getErr)
				continue
			}

			wg.Add(1)
			p := post
			go func() {
				defer wg.Done()
				s.sendScheduledPost(ctx, p)
			}()
		}
		wg.Wait()
	}
}

func (s *SchedulerService) sendScheduledPost(ctx context.Context, post *models.ScheduledPost) {
	defer func() {
		if r := recover(); r != nil {
			logger.Error("SCHEDULER", "Panic recuperado em sendScheduledPost (post %s): %v", post.ID, r)
		}
	}()
	logger.Info("SCHEDULER", "Enviando post agendado %s no canal %d", post.ID, post.ChannelID)

	var state cache.PostBuilderState
	if err := json.Unmarshal([]byte(post.PostData), &state); err != nil {
		logger.Error("SCHEDULER", "Erro ao desserializar PostData: %v", err)
		s.repo.UpdateError(ctx, post.ID, err.Error(), post.RetryCount+1)
		return
	}

	msgID, err := s.buildAndSend(ctx, post.ChannelID, &state)
	if err != nil {
		logger.Error("SCHEDULER", "Erro ao enviar post %s: %v", post.ID, err)
		s.repo.UpdateError(ctx, post.ID, err.Error(), post.RetryCount+1)
		return
	}

	// Fixar mensagem se configurado
	if post.PinMessage && msgID > 0 {
		_ = s.bot.PinChatMessage(ctx, &telego.PinChatMessageParams{
			ChatID:    telego.ChatID{ID: post.ChannelID},
			MessageID: msgID,
		})
	}

	// Auto-destruição se configurada
	autoDelMin := post.AutoDeleteMin
	if autoDelMin <= 0 {
		autoDelMin = state.AutoDeleteMin
	}
	if autoDelMin > 0 && msgID > 0 && s.autoDeleteService != nil {
		_ = s.autoDeleteService.ScheduleAutoDelete(ctx, post.ChannelID, msgID, autoDelMin)
	}

	sentAt := time.Now()
	s.repo.MarkSent(ctx, post.ID, sentAt)

	switch post.ScheduleType {
	case "once":
		logger.Info("SCHEDULER", "Post one-shot %s enviado com sucesso", post.ID)
	case "daily":
		nextRun := s.calculateNextDaily(post)
		if nextRun != nil && (post.RepeatUntil == nil || nextRun.Before(*post.RepeatUntil)) {
			s.repo.UpdateStatus(ctx, post.ID, "pending")
			s.repo.UpdateNextRunAt(ctx, post.ID, *nextRun)
			if s.queue != nil {
				_ = s.queue.Add(ctx, post.ID, *nextRun)
			}
			s.Wake()
			logger.Info("SCHEDULER", "Post diário %s: próximo envio %s", post.ID, nextRun.Format("02/01 15:04"))
		} else {
			logger.Info("SCHEDULER", "Post diário %s finalizado (repeat_until atingido)", post.ID)
		}
	case "weekly":
		nextRun := s.calculateNextWeekly(post)
		if nextRun != nil && (post.RepeatUntil == nil || nextRun.Before(*post.RepeatUntil)) {
			s.repo.UpdateStatus(ctx, post.ID, "pending")
			s.repo.UpdateNextRunAt(ctx, post.ID, *nextRun)
			if s.queue != nil {
				_ = s.queue.Add(ctx, post.ID, *nextRun)
			}
			s.Wake()
			logger.Info("SCHEDULER", "Post semanal %s: próximo envio %s", post.ID, nextRun.Format("02/01 15:04"))
		} else {
			logger.Info("SCHEDULER", "Post semanal %s finalizado", post.ID)
		}
	case "interval":
		nextRun := s.calculateNextInterval(post, sentAt)
		if nextRun != nil && (post.RepeatUntil == nil || nextRun.Before(*post.RepeatUntil)) {
			s.repo.UpdateStatus(ctx, post.ID, "pending")
			s.repo.UpdateNextRunAt(ctx, post.ID, *nextRun)
			if s.queue != nil {
				_ = s.queue.Add(ctx, post.ID, *nextRun)
			}
			s.Wake()
			logger.Info("SCHEDULER", "Post intervalo %s: próximo envio %s (cada %dmin)", post.ID, nextRun.Format("02/01 15:04"), post.IntervalMin)
		} else {
			logger.Info("SCHEDULER", "Post intervalo %s finalizado (repeat_until atingido)", post.ID)
		}
	case "queue":
		s.advanceQueue(ctx, post)
	}
}

func (s *SchedulerService) buildAndSend(ctx context.Context, chatID int64, state *cache.PostBuilderState) (int, error) {
	var sb strings.Builder
	if state.Title != "" {
		sb.WriteString(state.Title + "\n\n")
	}
	if state.Body != "" {
		sb.WriteString(state.Body + "\n\n")
	}
	if state.Footer != "" {
		sb.WriteString(state.Footer)
	}
	caption := sb.String()

	if strings.TrimSpace(caption) == "" && state.MediaType == "" {
		return 0, fmt.Errorf("post vazio (sem mídia e sem texto)")
	}

	var kb telego.ReplyMarkup
	if len(state.Buttons) > 0 || state.Reactions != "" {
		ikb := &telego.InlineKeyboardMarkup{}
		for _, btn := range state.Buttons {
			ikb.InlineKeyboard = append(ikb.InlineKeyboard, []telego.InlineKeyboardButton{
				{Text: btn.Text, URL: btn.URL},
			})
		}
		if state.Reactions != "" {
			reactions := strings.Split(state.Reactions, ",")
			var reactionRow []telego.InlineKeyboardButton
			for _, r := range reactions {
				val := strings.TrimSpace(r)
				if val != "" {
					reactionRow = append(reactionRow, telego.InlineKeyboardButton{
						CallbackData: "vote:" + val,
						Text:         val,
					})
				}
			}
			if len(reactionRow) > 0 {
				ikb.InlineKeyboard = append(ikb.InlineKeyboard, reactionRow)
			}
		}
		kb = ikb
	}

	switch state.MediaType {
	case "photo":
		params := &telego.SendPhotoParams{
			ChatID:    telego.ChatID{ID: chatID},
			Photo:     telego.InputFile{FileID: state.MediaFileID},
			Caption:   caption,
			ParseMode: telego.ModeHTML,
		}
		if kb != nil {
			params.ReplyMarkup = kb
		}
		msg, err := s.bot.SendPhoto(ctx, params)
		if err != nil {
			return 0, err
		}
		return msg.MessageID, nil
	case "video":
		params := &telego.SendVideoParams{
			ChatID:    telego.ChatID{ID: chatID},
			Video:     telego.InputFile{FileID: state.MediaFileID},
			Caption:   caption,
			ParseMode: telego.ModeHTML,
		}
		if kb != nil {
			params.ReplyMarkup = kb
		}
		msg, err := s.bot.SendVideo(ctx, params)
		if err != nil {
			return 0, err
		}
		return msg.MessageID, nil
	case "animation":
		params := &telego.SendAnimationParams{
			ChatID:    telego.ChatID{ID: chatID},
			Animation: telego.InputFile{FileID: state.MediaFileID},
			Caption:   caption,
			ParseMode: telego.ModeHTML,
		}
		if kb != nil {
			params.ReplyMarkup = kb
		}
		msg, err := s.bot.SendAnimation(ctx, params)
		if err != nil {
			return 0, err
		}
		return msg.MessageID, nil
	case "audio":
		params := &telego.SendAudioParams{
			ChatID:    telego.ChatID{ID: chatID},
			Audio:     telego.InputFile{FileID: state.MediaFileID},
			Caption:   caption,
			ParseMode: telego.ModeHTML,
		}
		if kb != nil {
			params.ReplyMarkup = kb
		}
		msg, err := s.bot.SendAudio(ctx, params)
		if err != nil {
			return 0, err
		}
		return msg.MessageID, nil
	case "document":
		params := &telego.SendDocumentParams{
			ChatID:    telego.ChatID{ID: chatID},
			Document:  telego.InputFile{FileID: state.MediaFileID},
			Caption:   caption,
			ParseMode: telego.ModeHTML,
		}
		if kb != nil {
			params.ReplyMarkup = kb
		}
		msg, err := s.bot.SendDocument(ctx, params)
		if err != nil {
			return 0, err
		}
		return msg.MessageID, nil
	default:
		params := &telego.SendMessageParams{
			ChatID:    telego.ChatID{ID: chatID},
			Text:      caption,
			ParseMode: telego.ModeHTML,
		}
		if kb != nil {
			params.ReplyMarkup = kb
		}
		msg, err := s.bot.SendMessage(ctx, params)
		if err != nil {
			return 0, err
		}
		return msg.MessageID, nil
	}
}
