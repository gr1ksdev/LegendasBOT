package postbuilder

import (
	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/container"
	"github.com/leirbagxis/FreddyBot/internal/core/services"
)

// Deps são as dependências que este pacote realmente usa (Camada 4:
// handlers/controllers não recebem mais o AppContainer inteiro).
type Deps struct {
	UserService                *services.UserService
	ChannelService             *services.ChannelService
	ChannelEventService        *services.ChannelEventService
	SchedulerService           *services.SchedulerService
	AutoDeleteService          *services.AutoDeleteService
	PostTemplateService        *services.UserPostTemplateService
	UserCaptionTemplateService *services.UserCaptionTemplateService
	CacheService               *cache.Service
}

// NewDeps monta as dependências do pacote a partir do container (composition root).
func NewDeps(c *container.AppContainer) Deps {
	return Deps{
		UserService:                c.UserService,
		ChannelService:             c.ChannelService,
		ChannelEventService:        c.ChannelEventService,
		SchedulerService:           c.SchedulerService,
		AutoDeleteService:          c.AutoDeleteService,
		PostTemplateService:        c.PostTemplateService,
		UserCaptionTemplateService: c.UserCaptionTemplateService,
		CacheService:               c.CacheService,
	}
}
