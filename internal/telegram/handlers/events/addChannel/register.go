package addchannel

import (
	"github.com/leirbagxis/FreddyBot/internal/container"
	"github.com/leirbagxis/FreddyBot/internal/telegram/registry"
	"github.com/mymmrac/telego/telegohandler"
)

// Registrations declara os handlers do pacote no registro do loader.
// Order = prioridade de matching; ver internal/telegram/registry.
func Registrations(c *container.AppContainer, _ registry.SessionPredicates) []registry.Registration {
	deps := NewDeps(c)
	return []registry.Registration{
		// AskAdd fica no grupo AnyMyChatMember com middleware
		// CheckAddBot; UpdateChannelInfo fica na raiz, logo depois.
		registry.Handler(20, "event:add-channel-ask", registry.ScopeAddChannel,
			AskAddChannelHandlerTelego(deps)),
		registry.Handler(30, "event:add-channel-update-info", registry.ScopeRoot,
			UpdateChannelInfoHandlerTelego(deps), telegohandler.AnyMyChatMember()),
		registry.Handler(600, "callback:add-yes:", registry.ScopeRoot,
			AddYesHandlerTelego(deps), telegohandler.CallbackDataPrefix("add-yes:")),
		registry.Handler(610, "callback:add-not:", registry.ScopeRoot,
			AddNotHandlerTelego(deps), telegohandler.CallbackDataPrefix("add-not:")),
	}
}
