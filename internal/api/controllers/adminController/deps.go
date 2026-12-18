package admincontroller

import (
	"context"

	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/container"
	"github.com/leirbagxis/FreddyBot/internal/core/services"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
	"github.com/mymmrac/telego"
)

// Deps são as dependências que este pacote realmente usa (Camada 4:
// handlers/controllers não recebem mais o AppContainer inteiro).
type Deps struct {
	TelegoBot           *telego.Bot
	BroadcastQueue      *container.BroadcastQueue
	UserService         *services.UserService
	ChannelService      *services.ChannelService
	ServerService       *services.ServerService
	ChannelEventService *services.ChannelEventService
	CacheService        *cache.Service
	AdminPanelService   *services.AdminPanelService
	BackupService       *services.BackupService
	// AutoDeleteService fecha o lote de exclusão do broadcast
	// quando o dispatch termina depois das exclusões (A5).
	AutoDeleteService *services.AutoDeleteService
	// AdminPanelRepo cria o lote de broadcast (broadcast_batches,
	// sempre — com ou sem exclusão automática) no dispatch do notice.
	AdminPanelRepo interface {
		CreateBroadcastBatch(ctx context.Context, batch *models.BroadcastBatch) error
		GetBroadcastBatch(ctx context.Context, id string) (*models.BroadcastBatch, error)
		SetBroadcastBatchDispatch(ctx context.Context, id string, total, enqueued, dispatchDiscarded int) error
	}
}

// NewDeps monta as dependências do pacote a partir do container (composition root).
func NewDeps(c *container.AppContainer) Deps {
	return Deps{
		TelegoBot:           c.TelegoBot,
		BroadcastQueue:      c.BroadcastQueue,
		UserService:         c.UserService,
		ChannelService:      c.ChannelService,
		ServerService:       c.ServerService,
		ChannelEventService: c.ChannelEventService,
		CacheService:        c.CacheService,
		AdminPanelService:   c.AdminPanelService,
		BackupService:       c.BackupService,
		AutoDeleteService:   c.AutoDeleteService,
		AdminPanelRepo:      repositories.NewAdminPanelRepository(c.DB),
	}
}
