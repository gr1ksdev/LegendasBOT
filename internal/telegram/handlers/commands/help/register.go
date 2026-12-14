package help

import (
	"github.com/leirbagxis/FreddyBot/internal/container"
	"github.com/leirbagxis/FreddyBot/internal/telegram/registry"
	"github.com/mymmrac/telego/telegohandler"
)

// Registrations declara os handlers do pacote no registro do loader.
// Order = prioridade de matching; ver internal/telegram/registry.
func Registrations(_ *container.AppContainer, _ registry.SessionPredicates) []registry.Registration {
	return []registry.Registration{
		registry.Handler(70, "command:help", registry.ScopeRoot,
			HandlerTelego(), telegohandler.CommandEqual("help")),
		registry.Handler(590, "callback:help", registry.ScopeRoot,
			CallbackHandlerTelego(), telegohandler.CallbackDataEqual("help")),
	}
}
