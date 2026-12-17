package services

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/cache"
	coretypes "github.com/leirbagxis/FreddyBot/internal/core/types"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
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

	// reconcileEvery é o período da reconciliação com o banco (B5):
	// recover de claims stale + ZADD incremental dos pendentes, sem
	// Clear. maxSleep é o teto de sono do loop (fila vazia ou item
	// distante): garante que item criado por outra instância seja
	// visto mesmo sem Wake local. Ajustáveis em teste.
	reconcileEvery time.Duration
	maxSleep       time.Duration
	// sendFn substitui buildAndSend em teste (nil = envio real).
	sendFn func(ctx context.Context, post *models.ScheduledPost, state *cache.PostBuilderState) (int, error)
	// queueCreateMu serializa criação/conversão de item de fila
	// nesta instância (SQLite sem advisory lock; no Postgres o
	// advisory lock por grupo cobre as outras instâncias).
	queueCreateMu sync.Mutex
	// ownerValidator revalida o dono na execução (blacklist);
	// injetado pelo container, nil = só a posse do canal.
	ownerValidator func(ctx context.Context, ownerID int64) error
	// dashboardSendFn publica snapshot kind=dashboard_post pela
	// montagem da janela do "+". Injetado pelo container: este
	// pacote não pode importar channelPost (ciclo de import).
	dashboardSendFn func(ctx context.Context, post *models.ScheduledPost, snap coretypes.DashboardPostSnapshot) (int, error)
}

func NewSchedulerService(
	repo *repositories.ScheduledPostRepository,
	channelRepo *repositories.ChannelRepository,
	cacheService *cache.Service,
	bot *telego.Bot,
	queue cache.SchedulerQueue,
) *SchedulerService {
	return &SchedulerService{
		repo:           repo,
		channelRepo:    channelRepo,
		cacheService:   cacheService,
		bot:            bot,
		queue:          queue,
		wakeCh:         make(chan struct{}, 1),
		reconcileEvery: time.Minute,
		maxSleep:       time.Minute,
	}
}

func (s *SchedulerService) SetAutoDeleteService(svc *AutoDeleteService) {
	s.autoDeleteService = svc
}

// SetOwnerValidator injeta a revalidação do dono (blacklist) na
// execução de agendamento PostBuilder/dashboard.
func (s *SchedulerService) SetOwnerValidator(fn func(ctx context.Context, ownerID int64) error) {
	s.ownerValidator = fn
}

// SetDashboardPostSender injeta o publicador de snapshots da
// dashboard (channelPost.PublishDashboardSnapshot via container).
func (s *SchedulerService) SetDashboardPostSender(fn func(ctx context.Context, post *models.ScheduledPost, snap coretypes.DashboardPostSnapshot) (int, error)) {
	s.dashboardSendFn = fn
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
	n, err := s.reconcileQueue(ctx)
	if err != nil {
		return err
	}
	logger.InfoCtx(ctx, "SCHEDULER", "Queue rebuilt: %d pending schedules", n)
	return nil
}

// reconcileQueue sincroniza a fila Redis com o banco SEM Clear
// (auditoria B5): recupera claims stale e faz ZADD incremental de
// todos os pendentes (o ZADD atualiza o score de quem já está). O
// snapshot→Clear→repopulate antigo apagava agendamento criado entre
// o snapshot e o Clear, e ele nunca voltava. Itens órfãos na fila
// (cancelados/pausados) são inofensivos: o claim atômico no banco
// barra o disparo. Roda no rebuild e periodicamente no loop.
func (s *SchedulerService) reconcileQueue(ctx context.Context) (int, error) {
	if err := s.repo.RecoverStaleClaims(ctx, time.Now().Add(-5*time.Minute)); err != nil {
		logger.ErrorCtx(ctx, "SCHEDULER", "Erro ao recuperar claims stale: %v", err)
	}

	posts, err := s.repo.GetAllPending(ctx)
	if err != nil {
		return 0, fmt.Errorf("fetch pending schedules from db: %w", err)
	}

	if s.queue == nil {
		return len(posts), nil
	}

	for _, p := range posts {
		if err := s.queue.Add(ctx, p.ID, p.NextRunAt); err != nil {
			logger.ErrorCtx(ctx, "SCHEDULER", "Erro ao adicionar post %s à fila Redis: %v", p.ID, err)
		}
	}
	return len(posts), nil
}
