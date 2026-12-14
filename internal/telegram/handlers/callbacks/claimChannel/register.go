package claimchannel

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
		registry.Handler(520, "callback:accept-claim:", registry.ScopeRoot,
			AcceptClaimHandlerTelego(deps), telegohandler.CallbackDataPrefix("accept-claim:")),
		registry.Inline(640, "inline:claim ", HandlerTelego(deps),
			telegohandler.InlineQueryPrefix("claim ")),
	}
}
