package mychannel

import (
	"github.com/leirbagxis/FreddyBot/internal/container"
	"github.com/leirbagxis/FreddyBot/internal/telegram/registry"
	"github.com/mymmrac/telego/telegohandler"
)

// Registrations declara os handlers do pacote no registro do loader.
// Order = prioridade de matching; ver internal/telegram/registry.
// Os três primeiros são handlers de sessão ativa (predicate do
// loader, via SessionPredicates) e vêm antes do PostBuilder de
// propósito: sessão de separador/transferência/legenda tem prioridade
// sobre a entrada genérica do PostBuilder.
func Registrations(c *container.AppContainer, session registry.SessionPredicates) []registry.Registration {
	deps := NewDeps(c)
	cb := func(order int, data string, h telegohandler.Handler) registry.Registration {
		return registry.Handler(order, "callback:"+data, registry.ScopeRoot, h,
			telegohandler.CallbackDataEqual(data))
	}
	prefix := func(order int, data string, h telegohandler.Handler) registry.Registration {
		return registry.Handler(order, "callback:"+data, registry.ScopeRoot, h,
			telegohandler.CallbackDataPrefix(data))
	}
	return []registry.Registration{
		registry.Handler(280, "session:awaiting-separator", registry.ScopeRoot,
			SetSeparatorHandlerTelego(deps), session.AwaitingSeparator),
		registry.Handler(290, "session:awaiting-transfer-access", registry.ScopeRoot,
			SetTransferAccessHandlerTelego(deps), session.AwaitingTransferAccess),
		registry.Handler(300, "session:awaiting-caption", registry.ScopeRoot,
			SetCaptionHandlerTelego(deps), session.AwaitingCaption),
		cb(450, "profile-user-channels", HandlerTelego(deps)),
		prefix(460, "config:", ConfigHandlerTelego(deps)),
		prefix(470, "gc-info:", GroupChannelHandlerTelego(deps)),
		cb(490, "del", AskDeleteChannelHandlerTelego(deps)),
		prefix(500, "confirm-del:", ConfirmDeleteChannelHandlerTelego(deps)),
		prefix(530, "setcaption:", AskCaptionHandlerTelego(deps)),
		cb(540, "sptc", AskStickerSeparatorHandlerTelego(deps)),
		cb(550, "sptc-config", RequireStickerSeparatorHandlerTelego(deps)),
		cb(560, "spex", DeleteSeparatorHandlerTelego(deps)),
		cb(570, "paccess-info", AskTransferAccessHandlerTelego(deps)),
		cb(580, "transfer", TransferAcessHandlerTelego(deps)),
	}
}
