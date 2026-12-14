package profileinfo

import (
	"github.com/leirbagxis/FreddyBot/internal/container"
	"github.com/leirbagxis/FreddyBot/internal/telegram/registry"
	"github.com/mymmrac/telego/telegohandler"
)

// Registrations declara os handlers do pacote no registro do loader.
// Order = prioridade de matching; ver internal/telegram/registry.
func Registrations(c *container.AppContainer, _ registry.SessionPredicates) []registry.Registration {
	return []registry.Registration{
		registry.Handler(340, "callback:profile-info", registry.ScopeRoot,
			HandlerTelego(NewDeps(c)), telegohandler.CallbackDataEqual("profile-info")),
	}
}
