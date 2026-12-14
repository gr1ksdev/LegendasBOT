package postbuilder

import (
	"github.com/leirbagxis/FreddyBot/internal/container"
	"github.com/leirbagxis/FreddyBot/internal/telegram/registry"
	"github.com/mymmrac/telego/telegohandler"
)

// Registrations declara os handlers do pacote no registro do loader.
// Order = prioridade de matching; ver internal/telegram/registry.
// O handler de mensagem usa o predicate de sessão do loader e fica
// depois das sessões do my_channel (prioridade delas).
func Registrations(c *container.AppContainer, session registry.SessionPredicates) []registry.Registration {
	deps := NewDeps(c)
	return []registry.Registration{
		registry.Handler(310, "session:post-builder", registry.ScopeRoot,
			HandlerTelego(deps), session.PostBuilder),
		registry.Handler(620, "callback:pb-", registry.ScopeRoot,
			CallbackHandlerTelego(deps), telegohandler.CallbackDataPrefix("pb-")),
		registry.Inline(630, "inline:pb ", InlineHandlerTelego(deps),
			telegohandler.InlineQueryPrefix("pb ")),
		registry.Chosen(650, "chosen-inline-result", ChosenInlineResultHandlerTelego(deps),
			telegohandler.AnyChosenInlineResult()),
	}
}
