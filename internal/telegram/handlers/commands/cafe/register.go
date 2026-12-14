package cafe

import (
	"github.com/leirbagxis/FreddyBot/internal/container"
	"github.com/leirbagxis/FreddyBot/internal/telegram/registry"
	"github.com/mymmrac/telego/telegohandler"
)

// Registrations declara os handlers do pacote no registro do loader.
// Order = prioridade de matching; ver internal/telegram/registry.
func Registrations(_ *container.AppContainer, _ registry.SessionPredicates) []registry.Registration {
	return []registry.Registration{
		registry.Handler(50, "command:cafe", registry.ScopeRoot,
			HandlerTelego(), telegohandler.CommandEqual("cafe")),
		registry.Handler(60, "command:doacao", registry.ScopeRoot,
			HandlerTelego(), telegohandler.CommandEqual("doacao")),
	}
}
