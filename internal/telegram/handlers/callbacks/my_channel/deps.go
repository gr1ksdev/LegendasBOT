package mychannel

import (
	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/container"
	"github.com/leirbagxis/FreddyBot/internal/core/services"
)

// Deps são as dependências que este pacote realmente usa (Camada 4:
// handlers/controllers não recebem mais o AppContainer inteiro).
type Deps struct {
	UserService      *services.UserService
	ChannelService   *services.ChannelService
	CaptionService   *services.CaptionService
	SeparatorService *services.SeparatorService
	CacheService     *cache.Service
}

// NewDeps monta as dependências do pacote a partir do container (composition root).
func NewDeps(c *container.AppContainer) Deps {
	return Deps{
		UserService:      c.UserService,
		ChannelService:   c.ChannelService,
		CaptionService:   c.CaptionService,
		SeparatorService: c.SeparatorService,
		CacheService:     c.CacheService,
	}
}
