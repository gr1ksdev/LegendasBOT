package services

import (
	"context"
	"fmt"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/mymmrac/telego"
)

type ScheduleOptions struct {
	ScheduleType  string
	ScheduleTime  string
	ScheduledAt   *time.Time
	ScheduleDays  []int
	RepeatUntil   *time.Time
	QueueGroupID  string
	QueuePosition int
	LoopQueue     bool
	PinMessage    bool
	AutoDeleteMin int
	IntervalMin   int
	WindowStart   string
	WindowEnd     string
}

type SchedulerService struct {
	repo              *repositories.ScheduledPostRepository
	channelRepo       *repositories.ChannelRepository
	cacheService      *cache.Service
	bot               *telego.Bot
	autoDeleteService *AutoDeleteService
	queue             cache.SchedulerQueue
	wakeCh            chan struct{}
}

func NewSchedulerService(
	repo *repositories.ScheduledPostRepository,
	channelRepo *repositories.ChannelRepository,
	cacheService *cache.Service,
	bot *telego.Bot,
	queue cache.SchedulerQueue,
) *SchedulerService {
	return &SchedulerService{
		repo:         repo,
		channelRepo:  channelRepo,
		cacheService: cacheService,
		bot:          bot,
		queue:        queue,
		wakeCh:       make(chan struct{}, 1),
	}
}

func (s *SchedulerService) SetAutoDeleteService(svc *AutoDeleteService) {
	s.autoDeleteService = svc
}

// Wake envia um sinal non-blocking para o loop do scheduler recalcular seu timer imediatamente.
func (s *SchedulerService) Wake() {
	select {
	case s.wakeCh <- struct{}{}:
	default:
	}
}

// RebuildQueue recarrega todos os agendamentos pendentes do PostgreSQL e popula a fila Sorted Set do Redis.
// Serializado entre instâncias (Frente D3): o Clear+repopulate de duas
// instâncias ao mesmo tempo poderia deixar a fila vazia.
func (s *SchedulerService) RebuildQueue(ctx context.Context) error {
	return withRebuildLock(ctx, "SCHEDULER", schedulerRebuildLockKey, func() error {
		return s.rebuildQueue(ctx)
	})
}

func (s *SchedulerService) rebuildQueue(ctx context.Context) error {
	// 1. Recuperar claims stale antes de reconstruir
	if err := s.repo.RecoverStaleClaims(ctx, time.Now().Add(-5*time.Minute)); err != nil {
		logger.Error("SCHEDULER", "Erro ao recuperar claims stale: %v", err)
	}

	// 2. Buscar todos os agendamentos pendentes no banco de dados
	posts, err := s.repo.GetAllPending(ctx)
	if err != nil {
		return fmt.Errorf("fetch pending schedules from db: %w", err)
	}

	if s.queue == nil {
		return nil
	}

	// 3. Limpar e repovoar a fila no Redis
	if err := s.queue.Clear(ctx); err != nil {
		logger.Warn("SCHEDULER", "Aviso ao limpar fila Redis: %v", err)
	}

	for _, p := range posts {
		if err := s.queue.Add(ctx, p.ID, p.NextRunAt); err != nil {
			logger.Error("SCHEDULER", "Erro ao adicionar post %s à fila Redis: %v", p.ID, err)
		}
	}

	logger.Info("SCHEDULER", "Queue rebuilt: %d pending schedules", len(posts))
	return nil
}
