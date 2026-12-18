package admin

import (
	"context"

	"github.com/leirbagxis/FreddyBot/internal/container"
	"github.com/leirbagxis/FreddyBot/internal/core/services"
)

// BroadcastEnqueuer é a fila durável de broadcast (B1): os comandos
// /notice, /publi, /allusers e /allchannels enfileiram nela em vez
// de enviar em loop síncrono no handler.
type BroadcastEnqueuer interface {
	Enqueue(ctx context.Context, job container.BroadcastJob) error
}

// Deps são as dependências que este pacote realmente usa (Camada 4:
// handlers/controllers não recebem mais o AppContainer inteiro).
type Deps struct {
	UserService         *services.UserService
	ChannelService      *services.ChannelService
	ServerService       *services.ServerService
	BackupService       *services.BackupService
	BroadcastQueue      BroadcastEnqueuer
	ChannelEventService *services.ChannelEventService
	// AdminPanelService cria/fecha o lote de broadcast dos
	// comandos /notice, /publi e reply (mesma conta do painel).
	AdminPanelService *services.AdminPanelService
}

// NewDeps monta as dependências do pacote a partir do container (composition root).
func NewDeps(c *container.AppContainer) Deps {
	return Deps{
		UserService:         c.UserService,
		ChannelService:      c.ChannelService,
		ServerService:       c.ServerService,
		BackupService:       c.BackupService,
		BroadcastQueue:      c.BroadcastQueue,
		ChannelEventService: c.ChannelEventService,
		AdminPanelService:   c.AdminPanelService,
	}
}
