package start

import (
	"github.com/leirbagxis/FreddyBot/internal/container"
	"github.com/leirbagxis/FreddyBot/internal/telegram/registry"
	"github.com/mymmrac/telego/telegohandler"
)

// Registrations declara os handlers do pacote no registro do loader.
// Order = prioridade de matching; ver internal/telegram/registry.
func Registrations(_ *container.AppContainer, _ registry.SessionPredicates) []registry.Registration {
	return []registry.Registration{
		registry.Handler(320, "callback:start", registry.ScopeRoot,
			HandlerTelego(), telegohandler.CallbackDataEqual("start")),
		registry.Handler(330, "callback:check_subscription", registry.ScopeRoot,
			CheckSubscriptionHandlerTelego(), telegohandler.CallbackDataEqual("check_subscription")),
	}
}
