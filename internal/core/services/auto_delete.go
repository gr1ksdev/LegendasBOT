package services

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
	"github.com/leirbagxis/FreddyBot/internal/metrics"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/leirbagxis/FreddyBot/pkg/tgerr"
	"github.com/mymmrac/telego"
)

// MessageDeleter é o subconjunto do bot para apagar mensagem
// (fake em teste do job de exclusão do broadcast).
type MessageDeleter interface {
	DeleteMessage(ctx context.Context, params *telego.DeleteMessageParams) error
}

// maxAutoDeleteRetries é o teto de tentativas de exclusão
// (auditoria A4): transitório/429 reagenda com backoff/retry_after
// até aqui; permanente e "já apagada" fecham na hora.
const maxAutoDeleteRetries = 10

// autoDeleteConcurrency é o teto de exclusões simultâneas: antes
// até 50 deletes concorrentes geravam o próprio flood control.
const autoDeleteConcurrency = 5

type AutoDeleteService struct {
	repo   *repositories.AutoDeleteRepository
	bot    MessageDeleter
	queue  cache.SchedulerQueue
	wakeCh chan struct{}
	sem    chan struct{}

	// events registra o broadcast_auto_delete agregado quando o
	// lote de um broadcast fecha (nil = sem registro, testes legados).
	events *ChannelEventService

	// reconcileEvery/maxSleep: mesmo papel do scheduler (B5) —
	// reconciliação periódica sem Clear e teto de sono do loop.
	reconcileEvery time.Duration
	maxSleep       time.Duration
}

func NewAutoDeleteService(repo *repositories.AutoDeleteRepository, bot *telego.Bot, queue cache.SchedulerQueue) *AutoDeleteService {
	return &AutoDeleteService{
		repo:           repo,
		bot:            bot,
		queue:          queue,
		wakeCh:         make(chan struct{}, 1),
		sem:            make(chan struct{}, autoDeleteConcurrency),
		reconcileEvery: time.Minute,
		maxSleep:       time.Minute,
	}
}

// SetMessageDeleter troca o apagador (testes com fake sender).
func (s *AutoDeleteService) SetMessageDeleter(d MessageDeleter) { s.bot = d }

// SetChannelEventService liga o registro do evento agregado de
// exclusão de broadcast (admin_audit/broadcast_auto_delete).
func (s *AutoDeleteService) SetChannelEventService(events *ChannelEventService) {
	s.events = events
}

// Wake envia um sinal non-blocking para o loop do auto-delete recalcular seu timer imediatamente.
func (s *AutoDeleteService) Wake() {
	select {
	case s.wakeCh <- struct{}{}:
	default:
	}
}

// RebuildQueue recarrega todos os auto-deletes pendentes do PostgreSQL e popula a fila Sorted Set do Redis.
// Serializado entre instâncias (Frente D3), como o rebuild do scheduler.
func (s *AutoDeleteService) RebuildQueue(ctx context.Context) error {
	return withRebuildLock(ctx, "AUTODELETE", autoDeleteRebuildLockKey, func() error {
		return s.rebuildQueue(ctx)
	})
}

func (s *AutoDeleteService) rebuildQueue(ctx context.Context) error {
	n, err := s.reconcileQueue(ctx)
	if err != nil {
		return err
	}
	logger.InfoCtx(ctx, "AUTODELETE", "Queue rebuilt: %d pending auto-deletes", n)
	return nil
}

// reconcileQueue sincroniza a fila com o banco SEM Clear (B5):
// recover de claims stale + ZADD incremental dos pendentes. Ver
// SchedulerService.reconcileQueue.
func (s *AutoDeleteService) reconcileQueue(ctx context.Context) (int, error) {
	// Claims presos (instância morreu após reivindicar) voltam a pending.
	if err := s.repo.RecoverStaleClaims(ctx, time.Now().Add(-5*time.Minute)); err != nil {
		logger.ErrorCtx(ctx, "AUTODELETE", "Erro ao recuperar claims stale: %v", err)
	}

	posts, err := s.repo.GetAllPending(ctx)
	if err != nil {
		return 0, fmt.Errorf("fetch pending auto-deletes from db: %w", err)
	}

	if s.queue == nil {
		return len(posts), nil
	}

	for _, p := range posts {
		idStr := strconv.FormatUint(uint64(p.ID), 10)
		if err := s.queue.Add(ctx, idStr, p.DeleteAt); err != nil {
			logger.ErrorCtx(ctx, "AUTODELETE", "Erro ao adicionar post %d à fila Redis: %v", p.ID, err)
		}
	}
	return len(posts), nil
}

func (s *AutoDeleteService) ScheduleAutoDelete(ctx context.Context, channelID int64, messageID int, autoDeleteMin int) error {
	if autoDeleteMin <= 0 || channelID == 0 || messageID == 0 {
		return nil
	}
	if autoDeleteMin > MaxAutoDeleteMin {
		return fmt.Errorf("autoDeleteMin acima do teto de %d minutos", MaxAutoDeleteMin)
	}
	return s.schedule(ctx, &models.AutoDeletePost{
		ChannelID: channelID,
		MessageID: messageID,
		DeleteAt:  time.Now().Add(time.Duration(autoDeleteMin) * time.Minute),
		Status:    "pending",
	})
}

// ScheduleBroadcastAutoDelete agenda a exclusão de uma mensagem de
// broadcast do Painel Admin (deleteAfterMinutes contado do envio).
// Mesma tabela/fila/worker do auto-delete de post: sobrevive a
// restart pela fila Redis com delay + rebuild do banco.
func (s *AutoDeleteService) ScheduleBroadcastAutoDelete(ctx context.Context, broadcastID string, actorID, chatID int64, messageID, deleteAfterMinutes int) error {
	if deleteAfterMinutes <= 0 || chatID == 0 || messageID == 0 {
		return nil
	}
	if deleteAfterMinutes > MaxAutoDeleteMin {
		return fmt.Errorf("deleteAfterMinutes acima do teto de %d minutos", MaxAutoDeleteMin)
	}
	return s.schedule(ctx, &models.AutoDeletePost{
		ChannelID:   chatID,
		MessageID:   messageID,
		DeleteAt:    time.Now().Add(time.Duration(deleteAfterMinutes) * time.Minute),
		Status:      "pending",
		BroadcastID: broadcastID,
		ActorID:     actorID,
	})
}

// RecordBroadcastAutoDeleteFailure entra na conta do lote uma
// exclusão que nunca foi agendada (falha ao agendar após o envio, ou
// envio que morreu na dead-letter): sem a linha failed, o lote nunca
// fecharia em deleted+failed == enqueued (auditoria A5).
func (s *AutoDeleteService) RecordBroadcastAutoDeleteFailure(ctx context.Context, broadcastID string, actorID, chatID int64, messageID int, reason string) error {
	if broadcastID == "" {
		return nil
	}
	item := &models.AutoDeletePost{
		ChannelID:   chatID,
		MessageID:   messageID,
		DeleteAt:    time.Now(),
		Status:      "failed",
		BroadcastID: broadcastID,
		ActorID:     actorID,
		LastError:   reason,
	}
	if err := s.repo.Create(ctx, item); err != nil {
		return err
	}
	s.maybeRecordBroadcastAutoDelete(ctx, item)
	return nil
}

func (s *AutoDeleteService) schedule(ctx context.Context, item *models.AutoDeletePost) error {
	channelID, messageID, deleteAt := item.ChannelID, item.MessageID, item.DeleteAt

	if err := s.repo.Create(ctx, item); err != nil {
		logger.ErrorCtx(ctx, "AUTODELETE", "Falha ao registrar auto-destruição da mensagem %d no canal %d: %v", messageID, channelID, err)
		return err
	}
	if item.ID == 0 {
		// Já existia (broadcast idempotente, migration 0021): a
		// linha original já está na fila/conta do lote.
		return nil
	}

	if s.queue != nil {
		idStr := strconv.FormatUint(uint64(item.ID), 10)
		if err := s.queue.Add(ctx, idStr, deleteAt); err != nil {
			logger.WarnCtx(ctx, "AUTODELETE", "Aviso: falha ao adicionar na fila Redis (será reconstruída no próximo rebuild): %v", err)
		}
		s.Wake()
	}

	logger.BotCtx(ctx, "⏱️ Auto-destruição agendada para mensagem %d no canal %d em %v", messageID, channelID, deleteAt.Format("15:04:05"))
	return nil
}

func (s *AutoDeleteService) Start(ctx context.Context) {
	logger.InfoCtx(ctx, "AUTODELETE", "Serviço de auto-destruição de posts iniciado (event-driven com Redis ZSET)")

	// Teto de sono + reconciliação periódica (B5), como o scheduler.
	var lastReconcile time.Time
	for {
		metrics.Heartbeat("autodelete")
		select {
		case <-ctx.Done():
			logger.InfoCtx(ctx, "AUTODELETE", "Serviço de auto-destruição encerrado")
			return
		default:
		}

		if s.queue == nil {
			logger.ErrorCtx(ctx, "AUTODELETE", "Fila do autodelete não inicializada")
			select {
			case <-ctx.Done():
				return
			case <-time.After(1 * time.Minute):
				continue
			}
		}

		if time.Since(lastReconcile) >= s.reconcileEvery {
			if _, err := s.reconcileQueue(ctx); err != nil {
				metrics.Inc("autodelete_loop_errors_total", "Erros do loop de auto-delete por etapa.", metrics.Labels{"stage": "reconcile"})
				logger.ErrorCtx(ctx, "AUTODELETE", "Erro na reconciliação periódica: %v", err)
			}
			lastReconcile = time.Now()
		}

		// 1. Consultar o próximo item na fila Redis
		next, err := s.queue.Next(ctx)
		if err != nil {
			metrics.Inc("autodelete_loop_errors_total", "Erros do loop de auto-delete por etapa.", metrics.Labels{"stage": "next"})
			logger.ErrorCtx(ctx, "AUTODELETE", "Erro ao consultar próximo auto-delete no Redis: %v", err)
			select {
			case <-ctx.Done():
				return
			case <-s.wakeCh:
				continue
			case <-time.After(s.maxSleep):
				lastReconcile = time.Time{}
				continue
			}
		}

		now := time.Now().UTC()

		// 2. Fila vazia: dorme no máximo maxSleep.
		if next == nil {
			select {
			case <-ctx.Done():
				logger.InfoCtx(ctx, "AUTODELETE", "Serviço de auto-destruição encerrado")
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
				logger.InfoCtx(ctx, "AUTODELETE", "Serviço de auto-destruição encerrado")
				return
			case <-s.wakeCh:
				timer.Stop()
				continue
			case <-timer.C:
				continue
			}
		}

		// 4. Buscar todos os auto-deletes vencidos até o momento
		dueItems, err := s.queue.Due(ctx, time.Now().UTC(), 50)
		if err != nil {
			metrics.Inc("autodelete_loop_errors_total", "Erros do loop de auto-delete por etapa.", metrics.Labels{"stage": "due"})
			logger.ErrorCtx(ctx, "AUTODELETE", "Erro ao buscar itens vencidos no Redis: %v", err)
			continue
		}

		if len(dueItems) == 0 {
			continue
		}

		var wg sync.WaitGroup
		for _, item := range dueItems {
			// Teto de concorrência antes de claim/remover da fila:
			// quem espera continua na fila Redis, sem claim preso.
			select {
			case <-ctx.Done():
				wg.Wait()
				return
			case s.sem <- struct{}{}:
			}
			itemIDStr := item.ScheduleID
			if s.queue != nil {
				_ = s.queue.Remove(ctx, itemIDStr)
			}

			id64, err := strconv.ParseUint(itemIDStr, 10, 64)
			if err != nil {
				logger.ErrorCtx(ctx, "AUTODELETE", "ID inválido no item da fila %s: %v", itemIDStr, err)
				<-s.sem
				continue
			}

			// Claim atômico no banco (pending → processing), mesmo
			// padrão do scheduler: com 2+ instâncias, só quem
			// reivindicar apaga a mensagem.
			claimed, claimErr := s.repo.ClaimSingle(ctx, uint(id64), time.Now())
			if claimErr != nil {
				metrics.Inc("autodelete_loop_errors_total", "Erros do loop de auto-delete por etapa.", metrics.Labels{"stage": "claim"})
				logger.ErrorCtx(ctx, "AUTODELETE", "Erro ao tentar claim do post %d: %v", id64, claimErr)
				<-s.sem
				continue
			}
			if !claimed {
				<-s.sem
				continue
			}

			post, getErr := s.repo.GetByID(ctx, uint(id64))
			if getErr != nil || post == nil {
				logger.ErrorCtx(ctx, "AUTODELETE", "Erro ao buscar post %d do banco: %v", id64, getErr)
				<-s.sem
				continue
			}

			wg.Add(1)
			p := post
			go func() {
				defer wg.Done()
				defer func() { <-s.sem }()
				s.deleteSinglePost(ctx, p)
			}()
		}
		wg.Wait()
	}
}

func (s *AutoDeleteService) deleteSinglePost(ctx context.Context, item *models.AutoDeletePost) {
	start := time.Now()
	result := "failed"
	defer func() {
		if r := recover(); r != nil {
			result = "panic"
			logger.ErrorCtx(ctx, "AUTODELETE", "Panic ao excluir mensagem %d no canal %d: %v", item.MessageID, item.ChannelID, r)
		}
		metrics.Inc("autodelete_executions_total", "Execucoes de auto-delete por resultado.", metrics.Labels{"result": result})
		metrics.ObserveJob("autodelete_execution_duration_seconds", "Duracao da exclusao automatica.", time.Since(start).Seconds(), metrics.Labels{"result": result})
	}()
	if delay := time.Since(item.DeleteAt).Seconds(); delay > 0 {
		metrics.ObserveJob("autodelete_delay_seconds", "Atraso entre o horario de exclusao e a execucao.", delay, nil)
	}

	now := time.Now()
	err := s.bot.DeleteMessage(ctx, &telego.DeleteMessageParams{
		ChatID:    telego.ChatID{ID: item.ChannelID},
		MessageID: item.MessageID,
	})

	if err != nil {
		if isMessageAlreadyGone(err) {
			// Já apagada (manual ou tentativa anterior): objetivo
			// cumprido, não é falha.
			logger.BotCtx(ctx, "🗑️ Mensagem %d no canal %d já não existia", item.MessageID, item.ChannelID)
			result = "deleted"
			_, _ = s.repo.MarkDeleted(ctx, item.ID, now)
			s.maybeRecordBroadcastAutoDelete(ctx, item)
			return
		}
		retry := item.RetryCount + 1
		if !isPermanentDeleteError(err) && retry <= maxAutoDeleteRetries {
			wait, ok := capAutoDeleteRetryWait(item, autoDeleteRetryWait(err, retry), time.Now())
			if !ok {
				// Prazo de 48h do privado estouraria: retry só
				// adiaria a recusa do Telegram. Fecha failed já
				// (e o lote fecha junto).
				logger.ErrorCtx(ctx, "AUTODELETE", "Exclusão da mensagem %d no chat privado %d sem prazo de retry dentro das 48h: %v", item.MessageID, item.ChannelID, err)
				_, _ = s.repo.MarkFailed(ctx, item.ID, err.Error())
				s.maybeRecordBroadcastAutoDelete(ctx, item)
				return
			}
			deleteAt := time.Now().Add(wait)
			updated, rerr := s.repo.ScheduleRetry(ctx, item.ID, err.Error(), retry, deleteAt)
			if rerr == nil && updated {
				result = "retry"
				if s.queue != nil {
					_ = s.queue.Add(ctx, strconv.FormatUint(uint64(item.ID), 10), deleteAt)
				}
				s.Wake()
				logger.WarnCtx(ctx, "AUTODELETE", "Exclusão da mensagem %d no canal %d reagendada (tentativa %d/%d, em %s): %v",
					item.MessageID, item.ChannelID, retry, maxAutoDeleteRetries, wait, err)
				return
			}
			logger.ErrorCtx(ctx, "AUTODELETE", "Erro ao reagendar exclusão %d: %v", item.ID, rerr)
		}
		logger.ErrorCtx(ctx, "AUTODELETE", "❌ Falha ao excluir mensagem %d no canal %d: %v", item.MessageID, item.ChannelID, err)
		_, _ = s.repo.MarkFailed(ctx, item.ID, err.Error())
		s.maybeRecordBroadcastAutoDelete(ctx, item)
		return
	}

	logger.BotCtx(ctx, "🗑️ Mensagem %d excluída automaticamente no canal %d", item.MessageID, item.ChannelID)
	result = "deleted"
	_, _ = s.repo.MarkDeleted(ctx, item.ID, now)
	s.maybeRecordBroadcastAutoDelete(ctx, item)
}

// isMessageAlreadyGone: Telegram responde "message to delete not
// found" quando a mensagem já sumiu — sucesso para o auto-delete.
func isMessageAlreadyGone(err error) bool {
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "message to delete not found") ||
		strings.Contains(msg, "message not found") ||
		strings.Contains(msg, "message_id_invalid")
}

// isPermanentDeleteError: erro que retry não conserta (sem direito,
// chat sumiu, mensagem velha demais para apagar no privado).
func isPermanentDeleteError(err error) bool {
	msg := strings.ToLower(err.Error())
	for _, phrase := range []string{
		"message can't be deleted",
		"message cannot be deleted",
		"chat not found",
		"bot was kicked",
		"bot was blocked",
		"user is deactivated",
		"not enough rights",
		"have no rights",
		"need administrator rights",
	} {
		if strings.Contains(msg, phrase) {
			return true
		}
	}
	return false
}

// autoDeleteRetryWait é a espera do retry n: retry_after do 429
// quando o Telegram manda (com teto), senão backoff crescente.
func autoDeleteRetryWait(err error, retry int) time.Duration {
	if wait, ok := tgerr.RetryAfter(err); ok {
		if wait < time.Second {
			wait = time.Second
		}
		if wait > 6*time.Hour {
			wait = 6 * time.Hour
		}
		return wait
	}
	switch {
	case retry <= 1:
		return time.Minute
	case retry == 2:
		return 5 * time.Minute
	case retry == 3:
		return 15 * time.Minute
	case retry == 4:
		return 30 * time.Minute
	default:
		return time.Hour
	}
}

// maybeRecordBroadcastAutoDelete fecha o lote de um broadcast
// quando deleted+failed == enqueued (auditoria A5): antes fechava
// ao zerar os pendentes, mesmo com jobs ainda na fila de envio ou
// exclusões que falharam ao agendar fora da conta — evento agregado
// parcial. O claim atômico no lote garante um registro só entre
// instâncias. Lote sem nenhuma exclusão (enqueued=0) não gera
// evento — não houve o que excluir.
func (s *AutoDeleteService) maybeRecordBroadcastAutoDelete(ctx context.Context, item *models.AutoDeletePost) {
	s.MaybeRecordBroadcastAutoDelete(ctx, item.BroadcastID, item.ActorID)
}

// MaybeRecordBroadcastAutoDelete é o fechamento do lote, chamável
// também por quem termina o dispatch (enqueued final gravado depois
// das exclusões) e pelo registro de falha ao agendar/enviar.
func (s *AutoDeleteService) MaybeRecordBroadcastAutoDelete(ctx context.Context, broadcastID string, actorID int64) {
	if broadcastID == "" || s.events == nil {
		return
	}
	counts, err := s.repo.BroadcastAutoDeleteCounts(ctx, broadcastID)
	if err != nil {
		logger.WarnCtx(ctx, "AUTODELETE", "Contagem do lote %s: %v", broadcastID, err)
		return
	}
	if counts.Pending > 0 {
		return
	}
	batch, _ := s.repo.GetBroadcastBatch(ctx, broadcastID)
	if batch != nil {
		if batch.Enqueued < 0 {
			return // dispatch ainda não terminou
		}
		if batch.Enqueued == 0 || counts.Deleted+counts.Failed != int64(batch.Enqueued) {
			return
		}
	} else if counts.Deleted+counts.Failed == 0 {
		// Lote legado sem linha em broadcast_batches: fecha ao
		// zerar os pendentes, como antes.
		return
	}
	claimed, err := s.repo.ClaimBroadcastAutoDeleteEvent(ctx, broadcastID, time.Now().UTC())
	if err != nil || !claimed {
		return
	}
	metadata := map[string]any{
		"broadcast_id":  broadcastID,
		"deleted":       counts.Deleted,
		"failed":        counts.Failed,
		"failed_delete": counts.FailedDelete,
		"failed_send":   counts.FailedSend,
	}
	if batch != nil {
		metadata["target"] = batch.Target
		metadata["delete_after_minutes"] = batch.DeleteAfterMinutes
		metadata["enqueued"] = batch.Enqueued
	}
	s.events.RecordAdminAudit(ctx, actorID, "broadcast_auto_delete",
		"broadcast:"+broadcastID, metadata)
}

// ReconcileBroadcastAutoDelete fecha o lote de exclusão que o
// caminho normal não fechou (hook perdeu a linha de falha, lote
// fechado pela reconciliação): se o lote já terminou (finished),
// não há exclusão pendente e faltam linhas para deleted+failed ==
// enqueued, as que faltam viram failed de reconciliação (chat 0,
// motivo explícito) e o evento agregado fecha. Lote ainda
// enviando ou com exclusão pendente não é tocado.
func (s *AutoDeleteService) ReconcileBroadcastAutoDelete(ctx context.Context, broadcastID string, actorID int64) {
	if broadcastID == "" {
		return
	}
	s.MaybeRecordBroadcastAutoDelete(ctx, broadcastID, actorID)
	batch, err := s.repo.GetBroadcastBatch(ctx, broadcastID)
	if err != nil || batch == nil || batch.Status != "finished" ||
		batch.DeleteAfterMinutes <= 0 || batch.Enqueued <= 0 ||
		batch.AutoDeleteRecordedAt != nil {
		return
	}
	counts, err := s.repo.BroadcastAutoDeleteCounts(ctx, broadcastID)
	if err != nil || counts.Pending > 0 {
		return
	}
	missing := int64(batch.Enqueued) - counts.Deleted - counts.Failed
	if missing <= 0 {
		return
	}
	logger.WarnCtx(ctx, "AUTODELETE", "Broadcast %s: %d linha(s) de exclusão perdidas, reconciliando como failed", broadcastID, missing)
	for i := int64(0); i < missing; i++ {
		// chat_id negativo sintético distinto por linha: o índice
		// único (broadcast, chat, mensagem) não colide entre as
		// linhas reconciliadas nem com destinatário real.
		item := &models.AutoDeletePost{
			ChannelID:   -9000000000000 - i,
			MessageID:   0,
			DeleteAt:    time.Now(),
			Status:      "failed",
			BroadcastID: broadcastID,
			ActorID:     actorID,
			LastError:   "reconciliação: desfecho do job sem linha de exclusão (hook perdido)",
		}
		if err := s.repo.Create(ctx, item); err != nil {
			logger.ErrorCtx(ctx, "AUTODELETE", "Broadcast %s: erro ao reconciliar linha de exclusão: %v", broadcastID, err)
			return
		}
	}
	s.MaybeRecordBroadcastAutoDelete(ctx, broadcastID, actorID)
}

// capAutoDeleteRetryWait limita a espera do retry ao prazo em que
// o Telegram ainda apaga no chat privado: 48h da mensagem
// (CreatedAt da linha ≈ envio; margem de 5min). retry_after de
// 6h ou backoff longo não pode empurrar a exclusão para depois
// das 48h — aí o Telegram recusa para sempre. Canal/grupo
// (ChannelID negativo) não tem esse prazo. ok=false = não cabe
// retry útil antes do prazo.
func capAutoDeleteRetryWait(item *models.AutoDeletePost, wait time.Duration, now time.Time) (time.Duration, bool) {
	if item.ChannelID <= 0 || item.CreatedAt.IsZero() {
		return wait, true
	}
	deadline := item.CreatedAt.Add(48*time.Hour - 5*time.Minute)
	remaining := deadline.Sub(now)
	if remaining < time.Second {
		return 0, false
	}
	if wait > remaining {
		wait = remaining
	}
	if wait < time.Second {
		wait = time.Second
	}
	return wait, true
}
