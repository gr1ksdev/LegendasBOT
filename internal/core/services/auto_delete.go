package services

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
	"github.com/leirbagxis/FreddyBot/internal/metrics"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/mymmrac/telego"
)

// MessageDeleter é o subconjunto do bot para apagar mensagem
// (fake em teste do job de exclusão do broadcast).
type MessageDeleter interface {
	DeleteMessage(ctx context.Context, params *telego.DeleteMessageParams) error
}

type AutoDeleteService struct {
	repo   *repositories.AutoDeleteRepository
	bot    MessageDeleter
	queue  cache.SchedulerQueue
	wakeCh chan struct{}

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
	return s.schedule(ctx, &models.AutoDeletePost{
		ChannelID:   chatID,
		MessageID:   messageID,
		DeleteAt:    time.Now().Add(time.Duration(deleteAfterMinutes) * time.Minute),
		Status:      "pending",
		BroadcastID: broadcastID,
		ActorID:     actorID,
	})
}

func (s *AutoDeleteService) schedule(ctx context.Context, item *models.AutoDeletePost) error {
	channelID, messageID, deleteAt := item.ChannelID, item.MessageID, item.DeleteAt

	if err := s.repo.Create(ctx, item); err != nil {
		logger.ErrorCtx(ctx, "AUTODELETE", "Falha ao registrar auto-destruição da mensagem %d no canal %d: %v", messageID, channelID, err)
		return err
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
			itemIDStr := item.ScheduleID
			if s.queue != nil {
				_ = s.queue.Remove(ctx, itemIDStr)
			}

			id64, err := strconv.ParseUint(itemIDStr, 10, 64)
			if err != nil {
				logger.ErrorCtx(ctx, "AUTODELETE", "ID inválido no item da fila %s: %v", itemIDStr, err)
				continue
			}

			// Claim atômico no banco (pending → processing), mesmo
			// padrão do scheduler: com 2+ instâncias, só quem
			// reivindicar apaga a mensagem.
			claimed, claimErr := s.repo.ClaimSingle(ctx, uint(id64), time.Now())
			if claimErr != nil {
				metrics.Inc("autodelete_loop_errors_total", "Erros do loop de auto-delete por etapa.", metrics.Labels{"stage": "claim"})
				logger.ErrorCtx(ctx, "AUTODELETE", "Erro ao tentar claim do post %d: %v", id64, claimErr)
				continue
			}
			if !claimed {
				continue
			}

			post, getErr := s.repo.GetByID(ctx, uint(id64))
			if getErr != nil || post == nil {
				logger.ErrorCtx(ctx, "AUTODELETE", "Erro ao buscar post %d do banco: %v", id64, getErr)
				continue
			}

			wg.Add(1)
			p := post
			go func() {
				defer wg.Done()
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
		logger.ErrorCtx(ctx, "AUTODELETE", "❌ Falha ao excluir mensagem %d no canal %d: %v", item.MessageID, item.ChannelID, err)
		_ = s.repo.MarkFailed(ctx, item.ID, err.Error())
		s.maybeRecordBroadcastAutoDelete(ctx, item)
		return
	}

	logger.BotCtx(ctx, "🗑️ Mensagem %d excluída automaticamente no canal %d", item.MessageID, item.ChannelID)
	result = "deleted"
	_ = s.repo.MarkDeleted(ctx, item.ID, now)
	s.maybeRecordBroadcastAutoDelete(ctx, item)
}

// maybeRecordBroadcastAutoDelete fecha o lote de um broadcast:
// quando não resta exclusão pendente/processando do lote, registra
// UM evento channel_events source=admin_audit
// eventType=broadcast_auto_delete com sucesso/falhas. O claim
// atômico no lote garante um registro só entre instâncias. Lote
// sem nenhuma exclusão agendada (todos os envios falharam) não gera
// evento — não houve o que excluir.
func (s *AutoDeleteService) maybeRecordBroadcastAutoDelete(ctx context.Context, item *models.AutoDeletePost) {
	if item.BroadcastID == "" || s.events == nil {
		return
	}
	counts, err := s.repo.BroadcastAutoDeleteCounts(ctx, item.BroadcastID)
	if err != nil {
		logger.WarnCtx(ctx, "AUTODELETE", "Contagem do lote %s: %v", item.BroadcastID, err)
		return
	}
	if counts.Pending > 0 {
		return
	}
	claimed, err := s.repo.ClaimBroadcastAutoDeleteEvent(ctx, item.BroadcastID, time.Now().UTC())
	if err != nil || !claimed {
		return
	}
	batch, _ := s.repo.GetBroadcastBatch(ctx, item.BroadcastID)
	metadata := map[string]any{
		"broadcast_id": item.BroadcastID,
		"deleted":      counts.Deleted,
		"failed":       counts.Failed,
	}
	if batch != nil {
		metadata["target"] = batch.Target
		metadata["delete_after_minutes"] = batch.DeleteAfterMinutes
		metadata["enqueued"] = batch.Enqueued
	}
	s.events.RecordAdminAudit(ctx, item.ActorID, "broadcast_auto_delete",
		"broadcast:"+item.BroadcastID, metadata)
}
