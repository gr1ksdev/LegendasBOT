package myschedules

import (
	"github.com/leirbagxis/FreddyBot/internal/container"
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
		registry.Handler(350, "callback:my-schedules", registry.ScopeRoot,
			HandlerTelego(deps), telegohandler.CallbackDataEqual("my-schedules")),
		prefix(360, "schedule-detail:", DetailHandlerTelego(deps)),
		prefix(370, "schedule-pause:", PauseHandlerTelego(deps)),
		prefix(380, "schedule-resume:", ResumeHandlerTelego(deps)),
		prefix(390, "schedule-delete:", DeleteHandlerTelego(deps)),
	}
}
