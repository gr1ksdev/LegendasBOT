package admincontroller

import (
	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/container"
	"github.com/leirbagxis/FreddyBot/internal/core/services"
	"github.com/mymmrac/telego"
)

// Deps são as dependências que este pacote realmente usa (Camada 4:
// handlers/controllers não recebem mais o AppContainer inteiro).
type Deps struct {
	TelegoBot           *telego.Bot
	BroadcastQueue      chan container.BroadcastJob
	UserService         *services.UserService
	ChannelService      *services.ChannelService
	ServerService       *services.ServerService
	ChannelEventService *services.ChannelEventService
	CacheService        *cache.Service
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
	}
}
