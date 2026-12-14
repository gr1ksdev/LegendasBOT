package telegram

import (
	"context"
	"strings"

	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/container"
	"github.com/leirbagxis/FreddyBot/internal/core/services"
	"github.com/leirbagxis/FreddyBot/internal/middleware"
	"github.com/leirbagxis/FreddyBot/internal/telegram/events/channelPost"
	callbackAbout "github.com/leirbagxis/FreddyBot/internal/telegram/handlers/callbacks/about"
	callbackClaim "github.com/leirbagxis/FreddyBot/internal/telegram/handlers/callbacks/claimChannel"
	callbackMyChannel "github.com/leirbagxis/FreddyBot/internal/telegram/handlers/callbacks/my_channel"
	callbackMyDrafts "github.com/leirbagxis/FreddyBot/internal/telegram/handlers/callbacks/my_drafts"
	callbackMySchedules "github.com/leirbagxis/FreddyBot/internal/telegram/handlers/callbacks/my_schedules"
	callbackProfile "github.com/leirbagxis/FreddyBot/internal/telegram/handlers/callbacks/profile_info"
	callbackStart "github.com/leirbagxis/FreddyBot/internal/telegram/handlers/callbacks/start"
	callbackVote "github.com/leirbagxis/FreddyBot/internal/telegram/handlers/callbacks/vote"
	"github.com/leirbagxis/FreddyBot/internal/telegram/handlers/commands/admin"
	commandCafe "github.com/leirbagxis/FreddyBot/internal/telegram/handlers/commands/cafe"
	"github.com/leirbagxis/FreddyBot/internal/telegram/handlers/commands/help"
	commandStart "github.com/leirbagxis/FreddyBot/internal/telegram/handlers/commands/start"
	"github.com/leirbagxis/FreddyBot/internal/telegram/handlers/commands/suporte"
	"github.com/leirbagxis/FreddyBot/internal/telegram/handlers/commands/tutorial"
	"github.com/leirbagxis/FreddyBot/internal/telegram/handlers/events/addChannel"
	"github.com/leirbagxis/FreddyBot/internal/telegram/handlers/events/postBuilder"
	"github.com/leirbagxis/FreddyBot/pkg/config"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
)

// loaderDeps são as dependências dos predicates de roteamento (Camada 4).
type loaderDeps struct {
	UserService  *services.UserService
	CacheService *cache.Service
}

func LoadHandlersTelegoWithBH(bh *telegohandler.BotHandler, c *container.AppContainer) {
	deps := loaderDeps{UserService: c.UserService, CacheService: c.CacheService}
	// Middlewares (correlação primeiro: update_id no ctx pros demais)
	bh.Use(middleware.CorrelationMiddlewareTelego())
	bh.Use(middleware.SaveUserMiddlewareTelego(middleware.NewDeps(c)))
	bh.Use(middleware.CheckBlacklistMiddlewareTelego(middleware.NewDeps(c)))
	bh.Use(middleware.CheckMaintenanceMiddlewareTelego(middleware.NewDeps(c)))

	// Channel Post Handler
	bh.Handle(channelpost.HandlerTelego(channelpost.NewDeps(c)), telegohandler.AnyChannelPost())

	// Add Channel Handlers
	addChannelGroup := bh.Group(telegohandler.AnyMyChatMember())
	addChannelGroup.Use(middleware.CheckAddBotMiddlewareTelego(middleware.NewDeps(c)))
	addChannelGroup.Handle(addchannel.AskAddChannelHandlerTelego(addchannel.NewDeps(c)))

	bh.Handle(addchannel.UpdateChannelInfoHandlerTelego(addchannel.NewDeps(c)), telegohandler.AnyMyChatMember())

	// Commands
	bh.Handle(commandStart.HandlerTelego(commandStart.NewDeps(c)), telegohandler.CommandEqual("start"))
	bh.Handle(commandCafe.HandlerTelego(), telegohandler.CommandEqual("cafe"))
	bh.Handle(commandCafe.HandlerTelego(), telegohandler.CommandEqual("doacao"))
	bh.Handle(help.HandlerTelego(), telegohandler.CommandEqual("help"))
	bh.Handle(suporte.HandlerTelego(), telegohandler.CommandEqual("ouvidoria"))
	bh.Handle(tutorial.HandlerTelego(), telegohandler.CommandEqual("tutorial"))

	// Admin Commands (Owner and Admins)
	adminGroup := bh.Group(matchAdminOrOwnerTelego(deps))
	adminGroup.Handle(admin.AdminHelpHandlerTelego(admin.NewDeps(c)), telegohandler.CommandEqual("admin"))
	adminGroup.Handle(admin.GetAllUsersHandlerTelego(admin.NewDeps(c)), telegohandler.CommandEqual("users"))
	adminGroup.Handle(admin.GetAllChannelsHandlerTelego(admin.NewDeps(c)), telegohandler.CommandEqual("channels"))
	adminGroup.Handle(admin.GetInfoUserHandlerTelego(admin.NewDeps(c)), telegohandler.CommandEqual("user"))
	adminGroup.Handle(admin.NoticeCommandHandlerTelego(admin.NewDeps(c)), telegohandler.CommandEqual("notice"))
	adminGroup.Handle(admin.NoticeChannelsHandlerTelego(admin.NewDeps(c)), telegohandler.CommandEqual("publi"))
	adminGroup.Handle(admin.SendMessageToIdHandlerTelego(admin.NewDeps(c)), telegohandler.CommandEqual("send"))
	adminGroup.Handle(admin.NoticeUsersReplyHandlerTelego(admin.NewDeps(c)), telegohandler.CommandEqual("allusers"))
	adminGroup.Handle(admin.NoticeChannelsReplyHandlerTelego(admin.NewDeps(c)), telegohandler.CommandEqual("allchannels"))
	adminGroup.Handle(admin.AddChannelCommandHandlerTelego(admin.NewDeps(c)), telegohandler.CommandEqual("add"))
	adminGroup.Handle(admin.RemoveChannelHandlerTelego(admin.NewDeps(c)), telegohandler.CommandEqual("remove"))
	adminGroup.Handle(admin.RegisterTransferHandlerTelego(admin.NewDeps(c)), telegohandler.CommandEqual("transfer"))
	adminGroup.Handle(admin.SetAdminHandlerTelego(admin.NewDeps(c)), telegohandler.CommandEqual("setadmin"))
	adminGroup.Handle(admin.ToggleMaintenceHandlerTelego(admin.NewDeps(c)), telegohandler.CommandEqual("maintence"))
	adminGroup.Handle(admin.GetBackUpHandlerTelego(admin.NewDeps(c)), telegohandler.CommandEqual("backup"))
	adminGroup.Handle(admin.CheckBotAdminHandlerTelego(admin.NewDeps(c)), telegohandler.CommandEqual("checkbot"))
	adminGroup.Handle(admin.GetMediaIDHandlerTelego(admin.NewDeps(c)), telegohandler.CommandEqual("getid"))

	adminOrOwnerGroup := bh.Group(matchAdminOrOwnerTelego(deps))
	adminOrOwnerGroup.Handle(admin.GetInfoChannelHandlerTelego(admin.NewDeps(c)), telegohandler.CommandEqual("info"))

	// Message Handlers for active sessions (Text and Sticker inputs)
	bh.Handle(callbackMyChannel.SetSeparatorHandlerTelego(callbackMyChannel.NewDeps(c)), matchAwaitingSeparatorTelego(deps))
	bh.Handle(callbackMyChannel.SetTransferAccessHandlerTelego(callbackMyChannel.NewDeps(c)), matchAwaitingTransferAccessTelego(deps))
	bh.Handle(callbackMyChannel.SetCaptionHandlerTelego(callbackMyChannel.NewDeps(c)), matchAwaitingCaptionTelego(deps))

	// Post Builder - Message Handler (Media and Text Input)
	bh.Handle(postbuilder.HandlerTelego(postbuilder.NewDeps(c)), matchPostBuilderTelego(deps))

	// Callbacks
	bh.Handle(callbackStart.HandlerTelego(), telegohandler.CallbackDataEqual("start"))
	bh.Handle(callbackStart.CheckSubscriptionHandlerTelego(), telegohandler.CallbackDataEqual("check_subscription"))
	bh.Handle(callbackProfile.HandlerTelego(callbackProfile.NewDeps(c)), telegohandler.CallbackDataEqual("profile-info"))
	bh.Handle(callbackMySchedules.HandlerTelego(callbackMySchedules.NewDeps(c)), telegohandler.CallbackDataEqual("my-schedules"))
	bh.Handle(callbackMySchedules.DetailHandlerTelego(callbackMySchedules.NewDeps(c)), telegohandler.CallbackDataPrefix("schedule-detail:"))
	bh.Handle(callbackMySchedules.PauseHandlerTelego(callbackMySchedules.NewDeps(c)), telegohandler.CallbackDataPrefix("schedule-pause:"))
	bh.Handle(callbackMySchedules.ResumeHandlerTelego(callbackMySchedules.NewDeps(c)), telegohandler.CallbackDataPrefix("schedule-resume:"))
	bh.Handle(callbackMySchedules.DeleteHandlerTelego(callbackMySchedules.NewDeps(c)), telegohandler.CallbackDataPrefix("schedule-delete:"))
	bh.Handle(callbackMyDrafts.HandlerTelego(callbackMyDrafts.NewDeps(c)), telegohandler.CallbackDataEqual("my-drafts"))
	bh.Handle(callbackMyDrafts.DetailHandlerTelego(callbackMyDrafts.NewDeps(c)), telegohandler.CallbackDataPrefix("draft-detail:"))
	bh.Handle(callbackMyDrafts.LoadHandlerTelego(callbackMyDrafts.NewDeps(c), postbuilder.NewDeps(c)), telegohandler.CallbackDataPrefix("draft-load:"))
	bh.Handle(callbackMyDrafts.RenameHandlerTelego(callbackMyDrafts.NewDeps(c)), telegohandler.CallbackDataPrefix("draft-rename:"))
	bh.Handle(callbackMyDrafts.DeleteHandlerTelego(callbackMyDrafts.NewDeps(c)), telegohandler.CallbackDataPrefix("draft-delete:"))
	bh.Handle(callbackMyChannel.HandlerTelego(callbackMyChannel.NewDeps(c)), telegohandler.CallbackDataEqual("profile-user-channels"))
	bh.Handle(callbackMyChannel.ConfigHandlerTelego(callbackMyChannel.NewDeps(c)), telegohandler.CallbackDataPrefix("config:"))
	bh.Handle(callbackMyChannel.GroupChannelHandlerTelego(callbackMyChannel.NewDeps(c)), telegohandler.CallbackDataPrefix("gc-info:"))
	bh.Handle(callbackVote.HandlerTelego(callbackVote.NewDeps(c)), telegohandler.CallbackDataPrefix("vote:"))
	bh.Handle(callbackMyChannel.AskDeleteChannelHandlerTelego(callbackMyChannel.NewDeps(c)), telegohandler.CallbackDataEqual("del"))
	bh.Handle(callbackMyChannel.ConfirmDeleteChannelHandlerTelego(callbackMyChannel.NewDeps(c)), telegohandler.CallbackDataPrefix("confirm-del:"))

	// Remaining Callbacks
	bh.Handle(callbackAbout.HandlerTelego(), telegohandler.CallbackDataEqual("about"))
	bh.Handle(callbackClaim.AcceptClaimHandlerTelego(callbackClaim.NewDeps(c)), telegohandler.CallbackDataPrefix("accept-claim:"))

	// Caption Callbacks
	bh.Handle(callbackMyChannel.AskCaptionHandlerTelego(callbackMyChannel.NewDeps(c)), telegohandler.CallbackDataPrefix("setcaption:"))

	// Sticker Separator Callbacks
	bh.Handle(callbackMyChannel.AskStickerSeparatorHandlerTelego(callbackMyChannel.NewDeps(c)), telegohandler.CallbackDataEqual("sptc"))
	bh.Handle(callbackMyChannel.RequireStickerSeparatorHandlerTelego(callbackMyChannel.NewDeps(c)), telegohandler.CallbackDataEqual("sptc-config"))
	bh.Handle(callbackMyChannel.DeleteSeparatorHandlerTelego(callbackMyChannel.NewDeps(c)), telegohandler.CallbackDataEqual("spex"))

	// Transfer Access Callbacks
	bh.Handle(callbackMyChannel.AskTransferAccessHandlerTelego(callbackMyChannel.NewDeps(c)), telegohandler.CallbackDataEqual("paccess-info"))
	bh.Handle(callbackMyChannel.TransferAcessHandlerTelego(callbackMyChannel.NewDeps(c)), telegohandler.CallbackDataEqual("transfer"))

	// Help Callback
	bh.Handle(help.CallbackHandlerTelego(), telegohandler.CallbackDataEqual("help"))

	// Add Channel Callbacks
	bh.Handle(addchannel.AddYesHandlerTelego(addchannel.NewDeps(c)), telegohandler.CallbackDataPrefix("add-yes:"))
	bh.Handle(addchannel.AddNotHandlerTelego(addchannel.NewDeps(c)), telegohandler.CallbackDataPrefix("add-not:"))

	// Post Builder Callbacks
	bh.Handle(postbuilder.CallbackHandlerTelego(postbuilder.NewDeps(c)), telegohandler.CallbackDataPrefix("pb-"))

	// Inline Handlers
	bh.HandleInlineQuery(postbuilder.InlineHandlerTelego(postbuilder.NewDeps(c)), telegohandler.InlineQueryPrefix("pb "))
	bh.HandleInlineQuery(callbackClaim.HandlerTelego(callbackClaim.NewDeps(c)), telegohandler.InlineQueryPrefix("claim "))
	bh.HandleChosenInlineResult(postbuilder.ChosenInlineResultHandlerTelego(postbuilder.NewDeps(c)), telegohandler.AnyChosenInlineResult())
}

func matchAwaitingSeparatorTelego(c loaderDeps) telegohandler.Predicate {
	return func(ctx context.Context, update telego.Update) bool {
		if update.Message == nil || update.Message.From == nil {
			return false
		}
		id, _ := c.CacheService.GetAwaitingStickerSeparator(ctx, update.Message.From.ID)
		if id == 0 {
			return false
		}
		// Aceita sticker OU texto com entidade custom_emoji
		if update.Message.Sticker != nil {
			return true
		}
		if update.Message.Text != "" && len(update.Message.Entities) > 0 {
			for _, entity := range update.Message.Entities {
				if entity.Type == "custom_emoji" {
					return true
				}
			}
		}
		return false
	}
}

func matchAwaitingTransferAccessTelego(c loaderDeps) telegohandler.Predicate {
	return func(ctx context.Context, update telego.Update) bool {
		if update.Message == nil || update.Message.From == nil {
			return false
		}
		id, err := c.CacheService.GetTransferChannel(ctx, update.Message.From.ID)
		return err == nil && id != 0 && update.Message.Text != ""
	}
}

func matchAwaitingCaptionTelego(c loaderDeps) telegohandler.Predicate {
	return func(ctx context.Context, update telego.Update) bool {
		if update.Message == nil || update.Message.From == nil {
			return false
		}
		id, _ := c.CacheService.GetAwaitingCaption(ctx, update.Message.From.ID)
		return id != 0
	}
}

func matchOwnerTelego() telegohandler.Predicate {
	return func(ctx context.Context, update telego.Update) bool {
		if update.Message == nil || update.Message.From == nil {
			return false
		}
		return update.Message.From.ID == config.OwnerID
	}
}

func matchAdminOrOwnerTelego(c loaderDeps) telegohandler.Predicate {
	return func(ctx context.Context, update telego.Update) bool {
		if update.Message == nil || update.Message.From == nil {
			return false
		}

		userID := update.Message.From.ID
		if userID == config.OwnerID {
			return true
		}

		user, err := c.UserService.GetUserByID(ctx, userID)
		return err == nil && user != nil && user.IsAdmin
	}
}

func matchPostBuilderTelego(c loaderDeps) telegohandler.Predicate {
	return func(ctx context.Context, update telego.Update) bool {
		if update.Message == nil || update.Message.Chat.Type != telego.ChatTypePrivate {
			return false
		}
		// Se for comando, deixa os comandos tratarem
		if strings.HasPrefix(update.Message.Text, "/") {
			return false
		}

		// Prioridade para sessões ativas de outros fluxos
		userId := update.Message.From.ID
		if id, _ := c.CacheService.GetAwaitingStickerSeparator(ctx, userId); id != 0 {
			return false
		}
		if id, _ := c.CacheService.GetTransferChannel(ctx, userId); id != 0 {
			return false
		}
		if id, _ := c.CacheService.GetAwaitingCaption(ctx, userId); id != 0 {
			return false
		}

		// Match se o usuário estiver em uma etapa de entrada ativa do PostBuilder
		state, _ := c.CacheService.GetPostBuilderState(ctx, userId)
		if state != nil && state.Step != "" {
			logger.Bot("Predicate: matchPostBuilderTelego = true (etapa ativa %s) para UserID=%d", state.Step, userId)
			return true
		}

		// Match se o usuário estiver no fluxo de agendamento ativo
		scheduleState, _ := c.CacheService.GetScheduleState(ctx, userId)
		if scheduleState != nil && scheduleState.SessionID != "" {
			logger.Bot("Predicate: matchPostBuilderTelego = true (agendamento ativo) para UserID=%d", userId)
			return true
		}

		// Match se contiver mídia ou for encaminhada
		hasMedia := update.Message.Photo != nil ||
			update.Message.Video != nil ||
			update.Message.Animation != nil ||
			update.Message.Audio != nil ||
			update.Message.Document != nil ||
			update.Message.Sticker != nil

		isForwarded := update.Message.ForwardOrigin != nil

		if hasMedia || isForwarded {
			logger.Bot("Predicate: matchPostBuilderTelego = true (midia/encaminhamento) para UserID=%d", userId)
			return true
		}

		return false
	}
}
