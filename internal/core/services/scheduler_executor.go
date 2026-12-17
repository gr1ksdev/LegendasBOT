package services

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/cache"
	coretypes "github.com/leirbagxis/FreddyBot/internal/core/types"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/metrics"
	"github.com/leirbagxis/FreddyBot/internal/utils"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/mymmrac/telego"
)

// Start inicia o loop de processamento event-driven do scheduler.
//
// Além do Wake local, o loop tem teto de sono (maxSleep) e
// reconciliação periódica com o banco (auditoria B5): item criado
// por outra instância, claim preso de instância morta e agendamento
// perdido num rebuild são recuperados sem restart.
func (s *SchedulerService) Start(ctx context.Context) {
	logger.InfoCtx(ctx, "SCHEDULER", "Scheduler iniciado (event-driven com Redis ZSET)")

	var lastReconcile time.Time
	for {
		metrics.Heartbeat("scheduler")
		select {
		case <-ctx.Done():
			logger.InfoCtx(ctx, "SCHEDULER", "Scheduler encerrado")
			return
		default:
		}

		if s.queue == nil {
			logger.ErrorCtx(ctx, "SCHEDULER", "Fila do scheduler não inicializada")
			select {
			case <-ctx.Done():
				return
			case <-time.After(1 * time.Minute):
				continue
			}
		}

		if time.Since(lastReconcile) >= s.reconcileEvery {
			if _, err := s.reconcileQueue(ctx); err != nil {
				metrics.Inc("scheduler_loop_errors_total", "Erros do loop do scheduler por etapa.", metrics.Labels{"stage": "reconcile"})
				logger.ErrorCtx(ctx, "SCHEDULER", "Erro na reconciliação periódica: %v", err)
			}
			lastReconcile = time.Now()
		}

		// 1. Consultar o próximo item na fila Redis
		next, err := s.queue.Next(ctx)
		if err != nil {
			metrics.Inc("scheduler_loop_errors_total", "Erros do loop do scheduler por etapa.", metrics.Labels{"stage": "next"})
			logger.ErrorCtx(ctx, "SCHEDULER", "Erro ao consultar próximo agendamento no Redis: %v", err)
			// Degradação graciosa: aguarda (com teto) ou wake/shutdown
			select {
			case <-ctx.Done():
				return
			case <-s.wakeCh:
				continue
			case <-time.After(s.maxSleep):
				lastReconcile = time.Time{} // força reconciliar ao voltar
				continue
			}
		}

		now := time.Now().UTC()

		// 2. Fila vazia: dorme no máximo maxSleep (outra instância
		// pode criar item sem Wake local chegar aqui).
		if next == nil {
			// Teto maxSleep na espera: heartbeat fresco no /metrics e
			// item criado por outra instância é visto sem wake local.
			select {
			case <-ctx.Done():
				logger.InfoCtx(ctx, "SCHEDULER", "Scheduler encerrado")
				return
			case <-s.wakeCh:
				continue
			case <-time.After(s.maxSleep):
				continue
			}
		}

		// 3. Item no futuro: aguarda até a hora, com teto de sono.
		delay := next.ScheduledAt.Sub(now)
		if delay > 0 {
			wait := delay
			if wait > s.maxSleep {
				wait = s.maxSleep
			}
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				logger.InfoCtx(ctx, "SCHEDULER", "Scheduler encerrado")
				return
			case <-s.wakeCh:
				timer.Stop()
				continue
			case <-timer.C:
				continue
			}
		}

		// 4. Buscar todos os agendamentos vencidos até o momento
		dueItems, err := s.queue.Due(ctx, time.Now().UTC(), 20)
		if err != nil {
			metrics.Inc("scheduler_loop_errors_total", "Erros do loop do scheduler por etapa.", metrics.Labels{"stage": "due"})
			logger.ErrorCtx(ctx, "SCHEDULER", "Erro ao buscar itens vencidos no Redis: %v", err)
			continue
		}

		if len(dueItems) == 0 {
			continue
		}

		var claimedPosts []*models.ScheduledPost
		for _, item := range dueItems {
			scheduleID := item.ScheduleID
			// Remover da fila temporariamente para evitar reprocessamento imediato
			if s.queue != nil {
				_ = s.queue.Remove(ctx, scheduleID)
			}

			// Tentar claim atômico no PostgreSQL
			claimed, claimErr := s.repo.ClaimSingle(ctx, scheduleID, time.Now())
			if claimErr != nil {
				metrics.Inc("scheduler_loop_errors_total", "Erros do loop do scheduler por etapa.", metrics.Labels{"stage": "claim"})
				logger.ErrorCtx(ctx, "SCHEDULER", "Erro ao tentar claim do post %s: %v", scheduleID, claimErr)
				continue
			}
			if !claimed {
				// Outro worker reivindicou ou o status não é mais pending
				logger.BotCtx(ctx, "⏭️ Post %s não pôde ser reivindicado (não está mais pending ou claim já realizado)", scheduleID)
				continue
			}

			// Carregar o post atualizado do PostgreSQL
			post, getErr := s.repo.GetByID(ctx, scheduleID)
			if getErr != nil || post == nil {
				metrics.Inc("scheduler_loop_errors_total", "Erros do loop do scheduler por etapa.", metrics.Labels{"stage": "load"})
				logger.ErrorCtx(ctx, "SCHEDULER", "Erro ao carregar post reivindicado %s: %v", scheduleID, getErr)
				continue
			}

			claimedPosts = append(claimedPosts, post)
		}
		// Ordem entre ativos: horário agendado, depois posição na
		// fila. Itens de fila vencidos juntos enviam em sequência
		// nessa ordem (pausado nem entra no claim); os demais tipos
		// seguem em paralelo.
		sort.SliceStable(claimedPosts, func(i, j int) bool {
			if !claimedPosts[i].NextRunAt.Equal(claimedPosts[j].NextRunAt) {
				return claimedPosts[i].NextRunAt.Before(claimedPosts[j].NextRunAt)
			}
			return claimedPosts[i].QueuePosition < claimedPosts[j].QueuePosition
		})
		var wg sync.WaitGroup
		for _, post := range claimedPosts {
			if post.ScheduleType == "queue" {
				s.sendScheduledPost(ctx, post)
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

// maxSchedulerRetries é quantas vezes uma ocorrência tenta de novo
// antes de desistir dela (B4). Recorrente que esgota os retries
// agenda a próxima ocorrência em vez de morrer.
const maxSchedulerRetries = 3

// schedulerRetryBackoff é a espera antes do retry n (1-based):
// 1min, 5min, 15min.
func schedulerRetryBackoff(retry int) time.Duration {
	switch {
	case retry <= 1:
		return time.Minute
	case retry == 2:
		return 5 * time.Minute
	default:
		return 15 * time.Minute
	}
}

// normalizeScheduleType limita a cardinalidade do label schedule_type
// das métricas do scheduler.
func normalizeScheduleType(t string) string {
	switch t {
	case "once", "daily", "weekly", "interval", "queue":
		return t
	default:
		return "other"
	}
}

func (s *SchedulerService) sendScheduledPost(ctx context.Context, post *models.ScheduledPost) {
	start := time.Now()
	result := "failed"
	defer func() {
		if r := recover(); r != nil {
			result = "panic"
			logger.ErrorCtx(ctx, "SCHEDULER", "Panic recuperado em sendScheduledPost (post %s): %v", post.ID, r)
			s.handleSendFailure(ctx, post, fmt.Errorf("panic ao enviar: %v", r))
		}
		labels := metrics.Labels{"result": result, "schedule_type": normalizeScheduleType(post.ScheduleType)}
		metrics.Inc("scheduler_executions_total", "Execucoes do scheduler por resultado e tipo.", labels)
		metrics.ObserveJob("scheduler_execution_duration_seconds", "Duracao da execucao de post agendado.", time.Since(start).Seconds(), labels)
		metrics.RecordPost("scheduler", result)
	}()
	if delay := time.Since(post.NextRunAt).Seconds(); delay > 0 {
		metrics.ObserveJob("scheduler_delay_seconds", "Atraso entre o horario agendado e o inicio da execucao.",
			delay, metrics.Labels{"schedule_type": normalizeScheduleType(post.ScheduleType)})
	}
	// RepeatUntil barra a ocorrência agendada para depois do limite
	// (legado/edição): não envia e encerra como cancelled.
	if post.RepeatUntil != nil && !post.NextRunAt.Before(*post.RepeatUntil) {
		logger.InfoCtx(ctx, "SCHEDULER", "Post %s além do RepeatUntil (%s), encerrando sem enviar",
			post.ID, post.RepeatUntil.Format("02/01 15:04"))
		if _, err := s.repo.TransitionStatus(ctx, post.ID, []string{"processing", "pending"}, "cancelled"); err != nil {
			logger.ErrorCtx(ctx, "SCHEDULER", "Erro ao encerrar post %s além do RepeatUntil: %v", post.ID, err)
		}
		if post.ScheduleType == "queue" {
			s.promoteQueueHead(ctx, post, false)
		}
		result = "sent" // ocorrência encerrada sem erro de envio
		return
	}
	logger.InfoCtx(ctx, "SCHEDULER", "Enviando post agendado %s no canal %d", post.ID, post.ChannelID)

	// Revalidação na execução (PostBuilder e dashboard): canal
	// transferido depois do agendamento não recebe post do dono
	// antigo e dono blacklistado não publica via agendamento.
	if err := s.validateScheduledOwner(ctx, post); err != nil {
		logger.ErrorCtx(ctx, "SCHEDULER", "Post %s barrado na revalidação: %v", post.ID, err)
		s.handleSendFailure(ctx, post, err)
		return
	}

	var state cache.PostBuilderState
	var msgID int
	var err error
	if snap, ok := coretypes.ParseDashboardPostSnapshot(post.PostData); ok {
		// Snapshot da janela do "+": mesma montagem da publicação
		// direta, legenda/botões do canal resolvidos agora.
		if s.dashboardSendFn == nil {
			err = fmt.Errorf("publicador de snapshot da dashboard não configurado")
		} else {
			msgID, err = s.dashboardSendFn(ctx, post, snap)
		}
	} else {
		if jsonErr := json.Unmarshal([]byte(post.PostData), &state); jsonErr != nil {
			// PostData corrompido não se conserta com retry.
			logger.ErrorCtx(ctx, "SCHEDULER", "Erro ao desserializar PostData: %v", jsonErr)
			if _, uerr := s.repo.UpdateError(ctx, post.ID, jsonErr.Error(), post.RetryCount+1); uerr != nil {
				logger.ErrorCtx(ctx, "SCHEDULER", "Erro ao marcar post %s como failed: %v", post.ID, uerr)
			}
			if post.ScheduleType == "queue" {
				s.promoteQueueHead(ctx, post, false)
			}
			return
		}
		if s.sendFn != nil {
			msgID, err = s.sendFn(ctx, post, &state)
		} else {
			msgID, err = s.buildAndSend(ctx, post.ChannelID, &state)
		}
	}
	if err != nil {
		logger.ErrorCtx(ctx, "SCHEDULER", "Erro ao enviar post %s: %v", post.ID, err)
		s.handleSendFailure(ctx, post, err)
		return
	}

	// Fixar mensagem se configurado
	if post.PinMessage && msgID > 0 {
		_ = s.bot.PinChatMessage(ctx, &telego.PinChatMessageParams{
			ChatID:    telego.ChatID{ID: post.ChannelID},
			MessageID: msgID,
		})
	}

	// Auto-destruição se configurada. O valor do PostBuilder
	// (state) não passa pela validação da criação: acima do teto
	// é grampeado no teto em vez de o ScheduleAutoDelete recusar
	// e o erro sumir — post sem exclusão e sem log.
	autoDelMin := post.AutoDeleteMin
	if autoDelMin <= 0 {
		autoDelMin = state.AutoDeleteMin
	}
	if autoDelMin > MaxAutoDeleteMin {
		logger.WarnCtx(ctx, "SCHEDULER", "Post %s com autoDeleteMin %d acima do teto, usando %d", post.ID, autoDelMin, MaxAutoDeleteMin)
		autoDelMin = MaxAutoDeleteMin
	}
	if autoDelMin > 0 && msgID > 0 {
		if s.autoDeleteService == nil {
			logger.ErrorCtx(ctx, "SCHEDULER", "Post %s sem serviço de auto-delete para agendar exclusão da mensagem %d", post.ID, msgID)
		} else if err := s.autoDeleteService.ScheduleAutoDelete(ctx, post.ChannelID, msgID, autoDelMin); err != nil {
			logger.ErrorCtx(ctx, "SCHEDULER", "Erro ao agendar auto-destruição do post %s (mensagem %d): %v", post.ID, msgID, err)
		}
	}

	sentAt := time.Now()
	result = "sent"
	post.RetryCount = 0
	s.finalizeSent(ctx, post, sentAt)
}

// finalizeSent fecha a ocorrência e agenda a próxima numa escrita
// só (auditoria A3). Fila: o item enviado é terminal e a cabeça
// seguinte é promovida (se a promoção falhar, o horário estimado
// dela + guarda de cabeça do claim mantêm a ordem).
func (s *SchedulerService) finalizeSent(ctx context.Context, post *models.ScheduledPost, sentAt time.Time) {
	var nextRun *time.Time
	switch post.ScheduleType {
	case "once", "queue":
		// terminal
	default:
		nextRun = s.nextOccurrenceTime(post, sentAt)
		if nextRun != nil && post.RepeatUntil != nil && !nextRun.Before(*post.RepeatUntil) {
			nextRun = nil
		}
	}
	updated, err := s.repo.MarkSentAndScheduleNext(ctx, post.ID, sentAt, nextRun)
	if err != nil {
		// Status fica processing: a recuperação de claim stale
		// reenvia (at-least-once) em vez de perder a ocorrência.
		logger.ErrorCtx(ctx, "SCHEDULER", "Erro ao fechar ocorrência do post %s: %v", post.ID, err)
		return
	}
	if !updated {
		logger.WarnCtx(ctx, "SCHEDULER", "Post %s já não estava processing/pending ao fechar a ocorrência", post.ID)
		return
	}
	if nextRun != nil {
		if s.queue != nil {
			_ = s.queue.Add(ctx, post.ID, *nextRun)
		}
		s.Wake()
		logger.InfoCtx(ctx, "SCHEDULER", "Post %s (%s): próximo envio %s", post.ID, post.ScheduleType, nextRun.Format("02/01 15:04"))
		return
	}
	logger.InfoCtx(ctx, "SCHEDULER", "Post %s (%s) enviado e finalizado", post.ID, post.ScheduleType)
	if post.ScheduleType == "queue" {
		s.promoteQueueHead(ctx, post, true)
	}
}

// handleSendFailure trata a falha de envio (auditoria B4): volta a
// pending com backoff até maxSchedulerRetries; esgotados os retries,
// recorrente agenda a próxima ocorrência (sobrevive à falha) e
// one-shot/queue viram failed terminal.
func (s *SchedulerService) handleSendFailure(ctx context.Context, post *models.ScheduledPost, sendErr error) {
	retry := post.RetryCount + 1
	if retry <= maxSchedulerRetries {
		nextRun := time.Now().Add(schedulerRetryBackoff(retry)).UTC()
		updated, err := s.repo.ScheduleRetry(ctx, post.ID, sendErr.Error(), retry, nextRun)
		if err != nil {
			logger.ErrorCtx(ctx, "SCHEDULER", "Erro ao agendar retry do post %s: %v", post.ID, err)
			return
		}
		if !updated {
			logger.WarnCtx(ctx, "SCHEDULER", "Post %s já não estava processing/pending ao agendar retry", post.ID)
			return
		}
		if s.queue != nil {
			_ = s.queue.Add(ctx, post.ID, nextRun)
		}
		s.Wake()
		logger.WarnCtx(ctx, "SCHEDULER", "Post %s falhou (tentativa %d/%d), retry em %s: %v",
			post.ID, retry, maxSchedulerRetries, nextRun.Format("02/01 15:04"), sendErr)
		return
	}

	logger.ErrorCtx(ctx, "SCHEDULER", "Post %s esgotou os retries (%d): %v", post.ID, maxSchedulerRetries, sendErr)
	switch post.ScheduleType {
	case "daily", "weekly", "interval":
		// Recorrente sobrevive: registra o erro, zera o contador e
		// agenda a próxima ocorrência normal numa escrita só.
		nextRun := s.nextOccurrenceTime(post, time.Now())
		if nextRun == nil || (post.RepeatUntil != nil && !nextRun.Before(*post.RepeatUntil)) {
			if _, uerr := s.repo.UpdateError(ctx, post.ID, sendErr.Error(), retry); uerr != nil {
				logger.ErrorCtx(ctx, "SCHEDULER", "Erro ao marcar post %s como failed: %v", post.ID, uerr)
			}
			return
		}
		updated, err := s.repo.ScheduleRetry(ctx, post.ID, sendErr.Error(), 0, *nextRun)
		if err != nil {
			logger.ErrorCtx(ctx, "SCHEDULER", "Erro ao reagendar post recorrente %s: %v", post.ID, err)
			return
		}
		if !updated {
			logger.WarnCtx(ctx, "SCHEDULER", "Post %s já não estava processing/pending ao reagendar", post.ID)
			return
		}
		if s.queue != nil {
			_ = s.queue.Add(ctx, post.ID, *nextRun)
		}
		s.Wake()
		logger.WarnCtx(ctx, "SCHEDULER", "Post recorrente %s: próxima ocorrência em %s apesar da falha",
			post.ID, nextRun.Format("02/01 15:04"))
	default:
		if _, uerr := s.repo.UpdateError(ctx, post.ID, sendErr.Error(), retry); uerr != nil {
			logger.ErrorCtx(ctx, "SCHEDULER", "Erro ao marcar post %s como failed: %v", post.ID, uerr)
		}
		if post.ScheduleType == "queue" {
			// Cabeça que falhou de vez não trava a fila inteira.
			s.promoteQueueHead(ctx, post, false)
		}
	}
}

// nextOccurrenceTime calcula a próxima ocorrência de um recorrente
// (nil para once/queue/desconhecido).
func (s *SchedulerService) nextOccurrenceTime(post *models.ScheduledPost, sentAt time.Time) *time.Time {
	switch post.ScheduleType {
	case "daily":
		return s.calculateNextDaily(post, sentAt)
	case "weekly":
		return s.calculateNextWeekly(post, sentAt)
	case "interval":
		return s.calculateNextInterval(post, sentAt)
	default:
		return nil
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
	// Mesmo parser do envio direto do PostBuilder (escape de HTML
	// cru, **bold**, links) e teto do Telegram no texto composto
	// final: acima do limite é erro claro, não retry até falhar
	// no Telegram.
	caption := utils.FormatPostBuilderText(sb.String())

	if strings.TrimSpace(caption) == "" && state.MediaType == "" {
		return 0, fmt.Errorf("post vazio (sem mídia e sem texto)")
	}
	hasMedia := state.MediaType != ""
	if !utils.FitsTelegramLimit(caption, hasMedia) {
		return 0, fmt.Errorf("texto agendado com %d caracteres visíveis acima do limite de %d do Telegram",
			utils.VisibleRunes(caption), utils.TelegramLimitRunes(hasMedia))
	}

	var kb telego.ReplyMarkup
	if len(state.Buttons) > 0 || state.Reactions != "" {
		ikb := &telego.InlineKeyboardMarkup{}
		var reactionRow []telego.InlineKeyboardButton
		for _, val := range utils.ReactionEmojis(state.Reactions) {
			btn := telego.InlineKeyboardButton{CallbackData: "vote:" + val, Text: val}
			if strings.HasPrefix(val, "eid:") {
				btn.IconCustomEmojiID = strings.TrimPrefix(val, "eid:")
				btn.Text = " "
			}
			reactionRow = append(reactionRow, btn)
		}
		buttonRows := state.ButtonRows()
		reactionInsert := state.ReactionInsertIndex(len(buttonRows))
		for rowIndex, row := range buttonRows {
			line := make([]telego.InlineKeyboardButton, 0, len(row))
			for _, btn := range row {
				line = append(line, telego.InlineKeyboardButton{
					Text: btn.Text, URL: btn.URL, Style: btn.Style,
				})
			}
			if len(reactionRow) > 0 && rowIndex == reactionInsert {
				ikb.InlineKeyboard = append(ikb.InlineKeyboard, reactionRow)
			}
			ikb.InlineKeyboard = append(ikb.InlineKeyboard, line)
		}
		if len(reactionRow) > 0 && reactionInsert >= len(buttonRows) {
			ikb.InlineKeyboard = append(ikb.InlineKeyboard, reactionRow)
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

// validateScheduledOwner confere posse atual do canal e blacklist
// do dono antes de publicar o agendamento.
func (s *SchedulerService) validateScheduledOwner(ctx context.Context, post *models.ScheduledPost) error {
	if s.channelRepo != nil {
		channel, err := s.channelRepo.GetChannelByIDLight(ctx, post.ChannelID)
		if err != nil || channel == nil {
			return fmt.Errorf("agendamento cancelado na execução: canal %d não encontrado", post.ChannelID)
		}
		if channel.OwnerID != post.OwnerID {
			return fmt.Errorf("agendamento cancelado na execução: canal %d mudou de dono", post.ChannelID)
		}
	}
	if s.ownerValidator != nil {
		return s.ownerValidator(ctx, post.OwnerID)
	}
	return nil
}
