package mydrafts

import (
	"github.com/leirbagxis/FreddyBot/internal/container"
	"github.com/leirbagxis/FreddyBot/internal/telegram/handlers/events/postBuilder"
	"github.com/leirbagxis/FreddyBot/internal/telegram/registry"
	"github.com/mymmrac/telego/telegohandler"
)

// Registrations declara os handlers do pacote no registro do loader.
// Order = prioridade de matching; ver internal/telegram/registry.
func Registrations(c *container.AppContainer, _ registry.SessionPredicates) []registry.Registration {
	deps := NewDeps(c)
	prefix := func(order int, data string, h telegohandler.Handler) registry.Registration {
		return registry.Handler(order, "callback:"+data, registry.ScopeRoot, h,
			telegohandler.CallbackDataPrefix(data))
	}
	return []registry.Registration{
		registry.Handler(400, "callback:my-drafts", registry.ScopeRoot,
			HandlerTelego(deps), telegohandler.CallbackDataEqual("my-drafts")),
		prefix(410, "draft-detail:", DetailHandlerTelego(deps)),
		prefix(420, "draft-load:", LoadHandlerTelego(deps, postbuilder.NewDeps(c))),
		prefix(430, "draft-rename:", RenameHandlerTelego(deps)),
		prefix(440, "draft-delete:", DeleteHandlerTelego(deps)),
	}
}
