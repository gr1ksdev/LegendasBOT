package controllers

import (
	"time"

	"github.com/leirbagxis/FreddyBot/internal/api/auth"
	"github.com/leirbagxis/FreddyBot/internal/api/handlers"
	"github.com/leirbagxis/FreddyBot/internal/api/middleware"
	"github.com/leirbagxis/FreddyBot/internal/api/routedef"
	"github.com/leirbagxis/FreddyBot/internal/container"
)

// Routes declara as rotas dos controllers de usuário no registro
// declarativo (internal/api/routedef). A ordem da lista é a ordem de
// registro histórica: raiz → públicas → protegidas → canal. Rota nova
// entra no bloco do escopo dela e no openapi.yaml (teste de contrato).
func Routes(c *container.AppContainer, tokens *auth.TokenService) []routedef.Route {
	deps := NewDeps(c)
	healthController := NewHealthController(deps)
	authController := NewAuthController(deps, tokens)
	captionController := NewCaptionController(deps)
	buttonsController := NewButtonsController(deps)
	permissionsController := NewPermissionController(deps)
	customCaptionController := NewCustomCaptionController(deps)
	userController := NewUserController(deps)
	channelController := NewChannelController(deps)
	emojiController := NewEmojiController(deps)
	captionTemplateController := NewCaptionTemplateController(deps)
	userCaptionTemplateController := NewUserCaptionTemplateController(deps)
	schedulerController := NewSchedulerController(deps)
	postTemplateController := NewPostTemplateController(deps)
	postController := NewPostController(deps)

	root := routedef.ScopeRoot
	public := routedef.ScopePublic
	protected := routedef.ScopeProtected
	channel := routedef.ScopeChannel

	return []routedef.Route{
		// Health & readiness (sem auth, fora de /api)
		routedef.GET(root, "/healthz", healthController.Healthz),
		routedef.GET(root, "/readyz", healthController.Readyz),

		// Login unificado (rate limit estrito próprio)
		routedef.POST(public, "/login",
			middleware.RateLimitStrict(15, time.Minute, true), authController.Login),

		// Log de erros do frontend (sem auth: captura erro pré-login)
		routedef.POST(public, "/log/client-error", handlers.ClientErrorHandler()),

		// Protegidas (JWT)
		routedef.GET(protected, "/ping", handlers.PingHandler()),
		routedef.POST(protected, "/logout", authController.Logout),
		routedef.GET(protected, "/me/channels", userController.GetUserChannelsController),
		// Lookup de usuário (transferência): teto por IP E por
		// conta — só IP permitia enumerar IDs trocando de rede.
		routedef.GET(protected, "/user/info/:userParams",
			middleware.RateLimitStrict(30, time.Minute, true),
			middleware.RateLimitUser(10, time.Minute), userController.GetUserInfo),
		routedef.POST(protected, "/channel/transfer", middleware.RateLimitUser(30, time.Minute), userController.TransferChannelController),
		routedef.GET(protected, "/emoji/history", emojiController.ListEmojiHistory),
		routedef.GET(protected, "/emoji/:id", emojiController.ServeEmoji),

		// Templates de legenda (nível de usuário)
		routedef.GET(protected, "/me/templates", userCaptionTemplateController.List),
		routedef.POST(protected, "/me/templates", userCaptionTemplateController.Create),
		routedef.GET(protected, "/me/templates/:id", userCaptionTemplateController.Get),
		routedef.PUT(protected, "/me/templates/:id", userCaptionTemplateController.Update),
		routedef.POST(protected, "/me/templates/:id/buttons", userCaptionTemplateController.CreateButton),
		routedef.PUT(protected, "/me/templates/:id/buttons/:buttonId", userCaptionTemplateController.UpdateButton),
		routedef.DELETE(protected, "/me/templates/:id/buttons/:buttonId", userCaptionTemplateController.DeleteButton),
		routedef.PUT(protected, "/me/templates/:id/layout", userCaptionTemplateController.UpdateLayout),
		routedef.DELETE(protected, "/me/templates/:id", userCaptionTemplateController.Delete),

		// Rascunhos do PostBuilder (post templates)
		routedef.GET(protected, "/me/post-templates", postTemplateController.ListTemplates),
		routedef.POST(protected, "/me/post-templates", postTemplateController.SaveCurrentTemplate),
		routedef.DELETE(protected, "/me/post-templates/:id", postTemplateController.DeleteTemplate),
		routedef.POST(protected, "/me/post-templates/:id/load", postTemplateController.LoadTemplate),

		// Agendamento
		routedef.GET(protected, "/schedule", schedulerController.GetMySchedules),
		routedef.POST(protected, "/schedule", schedulerController.CreateSchedule),
		routedef.GET(protected, "/schedule/:id", schedulerController.GetScheduleByID),
		routedef.GET(protected, "/schedule/:id/media", schedulerController.GetScheduleMedia),
		routedef.PUT(protected, "/schedule/:id/status", schedulerController.UpdateStatus),
		routedef.DELETE(protected, "/schedule/:id", schedulerController.DeleteSchedule),
		routedef.PATCH(protected, "/schedule/:id", schedulerController.EditSchedule),

		// Canal (JWT + AuthorizeChannel); path relativo a
		// /api/channel/:channelId
		routedef.GET(channel, "", channelController.GetChannelByIDController),
		routedef.GET(channel, "/photo", captionController.GetChannelPhotoController),
		// Publicar direto no canal (janela do "+" da dashboard) e
		// os outros destinos do mesmo compositor.
		routedef.POST(channel, "/post", middleware.RateLimitUser(20, time.Minute), postController.PublishPostController),
		routedef.POST(channel, "/post/postbuilder", middleware.RateLimitUser(20, time.Minute), postController.PostBuilderCodeController),
		routedef.POST(channel, "/post/schedule", middleware.RateLimitUser(20, time.Minute), postController.SchedulePostController),
		routedef.DELETE(channel, "", channelController.DisconectChannel),
		routedef.PUT(channel, "/caption", captionController.UpdateDefaultCaptionController),
		routedef.PUT(channel, "/newpackcaption", captionController.UpdateNewPackCaptionController),
		routedef.PUT(channel, "/reactions", captionController.UpdateReactionsController),
		routedef.PUT(channel, "/reactions/active", permissionsController.UpdateReactionsActiveController),
		routedef.PUT(channel, "/reactions/position", captionController.UpdateReactionPositionController),
		routedef.PUT(channel, "/native-reactions", captionController.UpdateNativeReactionsController),
		routedef.PUT(channel, "/native-reactions/mode", captionController.UpdateNativeReactionModeController),
		routedef.PUT(channel, "/native-reactions/enabled", captionController.UpdateNativeReactionsEnabledController),
		routedef.PUT(channel, "/dynamic-links", permissionsController.UpdateDynamicLinksController),
		routedef.PUT(channel, "/caption/permissions", permissionsController.UpdateMessagePermissionController),
		routedef.PUT(channel, "/buttons/permissions", permissionsController.UpdateButtonsPermissionController),

		routedef.POST(channel, "/buttons", buttonsController.CreateDefaultButtonController),
		routedef.DELETE(channel, "/buttons/:buttonId", buttonsController.DeleteDefaultButtonController),
		routedef.PUT(channel, "/buttons/:buttonId", buttonsController.UpdateDefaultButtonController),
		routedef.PUT(channel, "/buttons/layout", buttonsController.UpdateLayoutDefaultButtons),

		routedef.POST(channel, "/custom-captions", customCaptionController.CreateCustomCaptionController),
		routedef.POST(channel, "/custom-captions/:captionId/buttons", customCaptionController.CreateCustomCaptionButtonController),
		routedef.PUT(channel, "/custom-captions/:captionId", customCaptionController.UpdateCustomCaptionController),
		routedef.PUT(channel, "/custom-captions/:captionId/layout", customCaptionController.UpdateCustomCaptionLayoutController),
		routedef.PUT(channel, "/custom-captions/:captionId/buttons/:buttonId", customCaptionController.UpdateCustomCaptionButtonController),
		routedef.DELETE(channel, "/custom-captions/:captionId", customCaptionController.DeleteCustomCaptionController),
		routedef.DELETE(channel, "/custom-captions/:captionId/buttons/:buttonId", customCaptionController.DeleteCustomCaptionButtonController),

		routedef.GET(channel, "/caption-templates", captionTemplateController.List),
		routedef.POST(channel, "/caption-templates", captionTemplateController.Save),
		routedef.GET(channel, "/caption-templates/:templateId", captionTemplateController.Get),
		routedef.POST(channel, "/caption-templates/:templateId/apply", captionTemplateController.Apply),
		routedef.DELETE(channel, "/caption-templates/:templateId", captionTemplateController.Delete),

		routedef.GET(channel, "/separator/:separatorId", channelController.GetSeparator),
		routedef.GET(channel, "/separator", channelController.GetSeparatorByChannel),
		routedef.PUT(channel, "/separator", channelController.UpdateSeparator),
		routedef.DELETE(channel, "/separator", channelController.DeleteSeparator),
	}
}
