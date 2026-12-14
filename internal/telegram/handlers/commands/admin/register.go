package admin

import (
	"github.com/leirbagxis/FreddyBot/internal/container"
	"github.com/leirbagxis/FreddyBot/internal/telegram/registry"
	"github.com/mymmrac/telego/telegohandler"
)

// Registrations declara os handlers do pacote no registro do loader.
// Order = prioridade de matching; ver internal/telegram/registry.
// Todos no grupo admin (matchAdminOrOwner), exceto o /info, que fica
// no grupo separado ScopeAdminInfo pela posição histórica dele.
func Registrations(c *container.AppContainer, _ registry.SessionPredicates) []registry.Registration {
	deps := NewDeps(c)
	cmd := func(order int, name string, h telegohandler.Handler) registry.Registration {
		return registry.Handler(order, "command:"+name, registry.ScopeAdmin, h,
			telegohandler.CommandEqual(name))
	}
	return []registry.Registration{
		cmd(100, "admin", AdminHelpHandlerTelego(deps)),
		cmd(110, "users", GetAllUsersHandlerTelego(deps)),
		cmd(120, "channels", GetAllChannelsHandlerTelego(deps)),
		cmd(130, "user", GetInfoUserHandlerTelego(deps)),
		cmd(140, "notice", NoticeCommandHandlerTelego(deps)),
		cmd(150, "publi", NoticeChannelsHandlerTelego(deps)),
		cmd(160, "send", SendMessageToIdHandlerTelego(deps)),
		cmd(170, "allusers", NoticeUsersReplyHandlerTelego(deps)),
		cmd(180, "allchannels", NoticeChannelsReplyHandlerTelego(deps)),
		cmd(190, "add", AddChannelCommandHandlerTelego(deps)),
		cmd(200, "remove", RemoveChannelHandlerTelego(deps)),
		cmd(210, "transfer", RegisterTransferHandlerTelego(deps)),
		cmd(220, "setadmin", SetAdminHandlerTelego(deps)),
		cmd(230, "maintence", ToggleMaintenceHandlerTelego(deps)),
		cmd(240, "backup", GetBackUpHandlerTelego(deps)),
		cmd(250, "checkbot", CheckBotAdminHandlerTelego(deps)),
		cmd(260, "getid", GetMediaIDHandlerTelego(deps)),
		registry.Handler(270, "command:info", registry.ScopeAdminInfo,
			GetInfoChannelHandlerTelego(deps), telegohandler.CommandEqual("info")),
	}
}
