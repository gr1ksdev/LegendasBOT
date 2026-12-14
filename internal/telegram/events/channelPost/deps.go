package channelpost

import (
	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/container"
	"github.com/leirbagxis/FreddyBot/internal/core/services"
)

// Deps são as dependências que este pacote realmente usa (Camada 4:
// handlers/controllers não recebem mais o AppContainer inteiro).
type Deps struct {
	ChannelService             *services.ChannelService
	ServerService              *services.ServerService
	ChannelEventService        *services.ChannelEventService
	UserCaptionTemplateService *services.UserCaptionTemplateService
	CacheService               *cache.Service
}

// NewDeps monta as dependências do pacote a partir do container (composition root).
func NewDeps(c *container.AppContainer) Deps {
	return Deps{
		ChannelService:             c.ChannelService,
		ServerService:              c.ServerService,
		ChannelEventService:        c.ChannelEventService,
		UserCaptionTemplateService: c.UserCaptionTemplateService,
		CacheService:               c.CacheService,
	}
}
