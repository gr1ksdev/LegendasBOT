package middleware

import (
	"github.com/leirbagxis/FreddyBot/internal/container"
	"github.com/leirbagxis/FreddyBot/internal/core/services"
)

// Deps são as dependências que este pacote realmente usa (Camada 4:
// handlers/controllers não recebem mais o AppContainer inteiro).
type Deps struct {
	UserService    *services.UserService
	ChannelService *services.ChannelService
	ServerService  *services.ServerService
	// ChannelEventService registra bot_removed/bot_lost_admin
	// (alerta do Painel Admin lê esses eventos).
	ChannelEventService *services.ChannelEventService
	// AdminPanelService limpa a marca de inalcançável em interação
	// privada e no bot_restored.
	AdminPanelService *services.AdminPanelService
}

// NewDeps monta as dependências do pacote a partir do container (composition root).
func NewDeps(c *container.AppContainer) Deps {
	return Deps{
		UserService:         c.UserService,
		ChannelService:      c.ChannelService,
		ServerService:       c.ServerService,
		ChannelEventService: c.ChannelEventService,
		AdminPanelService:   c.AdminPanelService,
	}
}
