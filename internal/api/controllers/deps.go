package controllers

import (
	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/container"
	"github.com/leirbagxis/FreddyBot/internal/core/services"
	"github.com/mymmrac/telego"
	"gorm.io/gorm"
)

// Deps são as dependências que este pacote realmente usa (Camada 4:
// handlers/controllers não recebem mais o AppContainer inteiro).
type Deps struct {
	DB                         *gorm.DB
	TelegoBot                  *telego.Bot
	UserService                *services.UserService
	ChannelService             *services.ChannelService
	ButtonService              *services.ButtonService
	CaptionService             *services.CaptionService
	PermissionsService         *services.PermissionsService
	CustomCaptionService       *services.CustomCaptionService
	SeparatorService           *services.SeparatorService
	EmojiService               *services.EmojiService
	SchedulerService           *services.SchedulerService
	PostTemplateService        *services.UserPostTemplateService
	UserCaptionTemplateService *services.UserCaptionTemplateService
	CacheService               *cache.Service
	ChannelEventService        *services.ChannelEventService
}

// NewDeps monta as dependências do pacote a partir do container (composition root).
func NewDeps(c *container.AppContainer) Deps {
	return Deps{
		DB:                         c.DB,
		TelegoBot:                  c.TelegoBot,
		UserService:                c.UserService,
		ChannelService:             c.ChannelService,
		ButtonService:              c.ButtonService,
		CaptionService:             c.CaptionService,
		PermissionsService:         c.PermissionsService,
		CustomCaptionService:       c.CustomCaptionService,
		SeparatorService:           c.SeparatorService,
		EmojiService:               c.EmojiService,
		SchedulerService:           c.SchedulerService,
		PostTemplateService:        c.PostTemplateService,
		UserCaptionTemplateService: c.UserCaptionTemplateService,
		CacheService:               c.CacheService,
		ChannelEventService:        c.ChannelEventService,
	}
}
