package admincontroller

import (
	"github.com/leirbagxis/FreddyBot/internal/api/controllers"
	"github.com/leirbagxis/FreddyBot/internal/api/routedef"
	"github.com/leirbagxis/FreddyBot/internal/container"
)

// Routes declara as rotas administrativas no registro declarativo
// (internal/api/routedef). Path relativo a /api/admin; o escopo já
// garante JWT + RequireRole(admin/owner) em internal/api/routes.
func Routes(c *container.AppContainer) []routedef.Route {
	deps := NewDeps(c)
	usersController := NewUsersAdminController(deps)
	configController := NewConfigController(deps)
	mediaController := NewMediaController(deps)
	auditController := NewAuditController(deps)
	channelEventsController := NewChannelEventsController(deps)
	channelController := controllers.NewChannelController(controllers.NewDeps(c))

	admin := routedef.ScopeAdmin
	return []routedef.Route{
		routedef.GET(admin, "/overview", usersController.GetAdminOverview),
		routedef.GET(admin, "/users", usersController.GetAllUsersAdminController),
		routedef.GET(admin, "/channels", channelController.GetAllChannelsController),
		routedef.POST(admin, "/notice", usersController.SendNoticeAdminController),

		routedef.GET(admin, "/config", configController.GetConfig),
		routedef.PUT(admin, "/config", configController.UpdateConfig),

		routedef.GET(admin, "/media-proxy/:fileId", mediaController.GetMediaPreview),
		routedef.GET(admin, "/audit/checkbot", auditController.GetCheckBotAudit),
		routedef.GET(admin, "/logs", channelEventsController.List),
		routedef.DELETE(admin, "/logs", channelEventsController.DeleteAll),
		routedef.POST(admin, "/audit/bulk-delete", auditController.BulkDeleteUserChannels),

		routedef.POST(admin, "/users/:userId/admin", usersController.UpdateUserAdminController),
		routedef.POST(admin, "/users/:userId/blacklist", usersController.UpdateUserBlacklistController),
	}
}
