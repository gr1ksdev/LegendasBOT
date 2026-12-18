package admincontroller

import (
	"time"

	"github.com/leirbagxis/FreddyBot/internal/api/controllers"
	"github.com/leirbagxis/FreddyBot/internal/api/middleware"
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
	deadLetterController := NewDeadLetterController(deps)
	adminPanelController := NewAdminPanelController(deps)
	channelController := controllers.NewChannelController(controllers.NewDeps(c))

	admin := routedef.ScopeAdmin
	// Rotas sensíveis também têm teto por usuário autenticado (S2):
	// trocar de IP não anula o limite de uma conta admin.
	userLimit := middleware.RateLimitUser(30, time.Minute)
	return []routedef.Route{
		routedef.GET(admin, "/overview", usersController.GetAdminOverview),
		routedef.GET(admin, "/users", usersController.GetAllUsersAdminController),
		routedef.GET(admin, "/channels", channelController.GetAllChannelsController),
		routedef.POST(admin, "/notice", userLimit, usersController.SendNoticeAdminController),

		routedef.GET(admin, "/config", configController.GetConfig),
		routedef.PUT(admin, "/config", userLimit, configController.UpdateConfig),

		routedef.GET(admin, "/media-proxy/:fileId", middleware.RateLimitUser(120, time.Minute), mediaController.GetMediaPreview),
		routedef.GET(admin, "/audit/checkbot", middleware.RateLimitUser(5, time.Minute), auditController.GetCheckBotAudit),
		routedef.GET(admin, "/logs", channelEventsController.List),
		routedef.DELETE(admin, "/logs", userLimit, channelEventsController.DeleteAll),
		routedef.POST(admin, "/audit/bulk-delete", userLimit, auditController.BulkDeleteUserChannels),

		routedef.GET(admin, "/monitoring/summary", adminPanelController.MonitoringSummary),
		routedef.GET(admin, "/broadcasts", adminPanelController.ListBroadcasts),
		routedef.GET(admin, "/alerts", adminPanelController.GetAlerts),
		routedef.PUT(admin, "/alerts", userLimit, adminPanelController.UpdateAlerts),
		routedef.GET(admin, "/backup/status", adminPanelController.BackupStatus),
		routedef.POST(admin, "/backup", userLimit, adminPanelController.CreateBackup),

		routedef.GET(admin, "/dead-letters", deadLetterController.List),
		// Destrutivas de fila: rate-limit por usuário + auditoria
		// no handler (A12).
		routedef.POST(admin, "/dead-letters/replay", middleware.RateLimitUser(10, time.Minute), deadLetterController.Replay),
		routedef.DELETE(admin, "/dead-letters", middleware.RateLimitUser(10, time.Minute), deadLetterController.Clear),

		routedef.POST(admin, "/users/:userId/admin", userLimit, usersController.UpdateUserAdminController),
		routedef.POST(admin, "/users/:userId/blacklist", userLimit, usersController.UpdateUserBlacklistController),
	}
}
