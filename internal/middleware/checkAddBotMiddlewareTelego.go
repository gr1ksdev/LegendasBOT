package middleware

import (
	"context"

	"github.com/leirbagxis/FreddyBot/internal/botidentity"
	"github.com/leirbagxis/FreddyBot/internal/core/services"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/leirbagxis/FreddyBot/pkg/parser"
	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
)

// getBotUser usa o cache compartilhado de identidade (botidentity).
// O cache local anterior (sync.Once) tinha um defeito: se a primeira
// chamada falhasse, devolvia nil para sempre, sem tentar de novo.
func getBotUser(ctx context.Context, b *telego.Bot) *telego.BotFullInfo {
	info, err := botidentity.Get(ctx, b)
	if err != nil {
		return nil
	}
	return info
}

func CheckAddBotMiddlewareTelego(c Deps) telegohandler.Handler {
	return func(ctx *telegohandler.Context, update telego.Update) error {
		if update.MyChatMember != nil {
			if !handleMyChatMemberTelego(ctx, ctx.Bot(), update.MyChatMember, c) {
				return nil
			}
			return ctx.Next(update)
		}

		if update.Message != nil && update.Message.ForwardOrigin != nil {
			if origin, ok := update.Message.ForwardOrigin.(*telego.MessageOriginChannel); ok {
				if !handleForwardedMessageTelego(ctx, ctx.Bot(), update.Message, origin) {
					return nil
				}
				return ctx.Next(update)
			}
		}

		return ctx.Next(update)
	}
}

func handleMyChatMemberTelego(ctx context.Context, b *telego.Bot, chatMember *telego.ChatMemberUpdated, c Deps) bool {
	if chatMember == nil {
		return false
	}

	chatId := chatMember.Chat.ID
	oldStatus := chatMember.OldChatMember.MemberStatus()
	newStatus := chatMember.NewChatMember.MemberStatus()

	logger.BotCtx(ctx, "Status change Telego: %s -> %s in chat %d by user %d", oldStatus, newStatus, chatId, chatMember.From.ID)

	if newStatus == telego.MemberStatusLeft || newStatus == telego.MemberStatusBanned {
		logger.BotCtx(ctx, "Bot was removed from channel %d. Cleaning up.", chatId)
		channel, err := c.ChannelService.GetChannelByID(ctx, chatId)
		var ownerID int64
		if err == nil && channel != nil {
			ownerID = channel.OwnerID
		}
		recordBotMembershipEvent(ctx, c, chatMember, "bot_removed", ownerID)
		if err == nil {
			_ = c.ChannelService.DisconnectChannel(ctx, channel.OwnerID, chatId)
		}
		return false
	}

	// Perdeu o admin (era admin/creator, virou membro/restrito): o
	// canal continua vinculado, mas os posts param de ser editados.
	// Registra p/ o alerta do Painel Admin e segue o fluxo normal.
	if (oldStatus == telego.MemberStatusAdministrator || oldStatus == telego.MemberStatusCreator) &&
		newStatus != telego.MemberStatusAdministrator && newStatus != telego.MemberStatusCreator {
		logger.BotCtx(ctx, "Bot perdeu admin no canal %d (%s -> %s).", chatId, oldStatus, newStatus)
		var ownerID int64
		if channel, err := c.ChannelService.GetChannelByID(ctx, chatId); err == nil && channel != nil {
			ownerID = channel.OwnerID
		}
		recordBotMembershipEvent(ctx, c, chatMember, "bot_lost_admin", ownerID)
		return false
	}

	// Se já era admin ou criador, não dispara o convite novamente (evita spam ao mudar perms)
	if oldStatus == telego.MemberStatusAdministrator || oldStatus == telego.MemberStatusCreator {
		logger.BotCtx(ctx, "Bot já era admin/creator no canal %d. Ignorando gatilho de adição.", chatId)
		return false
	}

	if newStatus != telego.MemberStatusAdministrator && newStatus != telego.MemberStatusCreator {
		logger.BotCtx(ctx, "Novo status no canal %d não é admin/creator (%s).", chatId, newStatus)
		return false
	}

	if !hasRequiredPermissionsTelego(chatMember.NewChatMember) {
		logger.BotCtx(ctx, "Bot no canal %d não tem todas as permissões necessárias.", chatId)
		sendPermissionErrorMessageTelego(ctx, b, chatMember.From.ID)
		return false
	}

	// Voltou a ser admin (removido/perdeu admin antes): registra
	// bot_restored para o vigia não re-alertar a remoção antiga.
	var ownerID int64
	if channel, err := c.ChannelService.GetChannelByID(ctx, chatId); err == nil && channel != nil {
		ownerID = channel.OwnerID
	}
	recordBotMembershipEvent(ctx, c, chatMember, "bot_restored", ownerID)
	// Bot voltou a ser admin: canal volta aos broadcasts em massa.
	if c.AdminPanelService != nil {
		c.AdminPanelService.ClearChannelBroadcastUnreachable(ctx, chatId)
	}

	logger.BotCtx(ctx, "Bot promovido a admin com sucesso no canal %d. Prosseguindo para convite.", chatId)
	return true
}

func handleForwardedMessageTelego(ctx context.Context, b *telego.Bot, message *telego.Message, origin *telego.MessageOriginChannel) bool {
	forwardedChatID := origin.Chat.ID

	botInfo := getBotUser(ctx, b)
	if botInfo == nil {
		return false
	}
	botMember, err := b.GetChatMember(ctx, &telego.GetChatMemberParams{
		ChatID: telego.ChatID{ID: forwardedChatID},
		UserID: botInfo.ID,
	})

	if err != nil {
		return false
	}

	if !hasRequiredPermissionsTelego(botMember) {
		sendPermissionErrorMessageTelego(ctx, b, message.From.ID)
		return false
	}

	return true
}

func hasRequiredPermissionsTelego(chatMember telego.ChatMember) bool {
	status := chatMember.MemberStatus()

	if status == telego.MemberStatusCreator {
		return true
	}

	if status == telego.MemberStatusAdministrator {
		if admin, ok := chatMember.(*telego.ChatMemberAdministrator); ok {
			return admin.CanPostMessages && admin.CanEditMessages && admin.CanDeleteMessages && admin.CanInviteUsers
		}
	}

	return false
}

func sendPermissionErrorMessageTelego(ctx context.Context, b *telego.Bot, userID int64) {
	text, button := parser.GetMessageTelego("toadd-notfound-permissions-message", nil)
	params := &telego.SendMessageParams{
		ChatID:    telego.ChatID{ID: userID},
		Text:      text,
		ParseMode: telego.ModeHTML,
	}
	if button != nil {
		params.ReplyMarkup = button
	}
	_, _ = b.SendMessage(ctx, params)
}

// recordBotMembershipEvent grava bot_removed/bot_lost_admin/bot_restored em
// channel_events (source=channel_post). Antes isso era só log: o
// vigia de alertas e a tela de logs não enxergavam a remoção.
func recordBotMembershipEvent(ctx context.Context, c Deps, chatMember *telego.ChatMemberUpdated, eventType string, ownerID int64) {
	if c.ChannelEventService == nil || chatMember == nil {
		return
	}
	status := services.ChannelEventStatusError
	if eventType == "bot_restored" {
		status = services.ChannelEventStatusSuccess
	}
	c.ChannelEventService.Record(ctx, services.ChannelEventRecordInput{
		ChannelID:    chatMember.Chat.ID,
		ChannelTitle: chatMember.Chat.Title,
		OwnerID:      ownerID,
		ActorID:      chatMember.From.ID,
		Source:       services.ChannelEventSourceChannelPost,
		EventType:    eventType,
		Status:       status,
		Metadata: map[string]any{
			"old_status": chatMember.OldChatMember.MemberStatus(),
			"new_status": chatMember.NewChatMember.MemberStatus(),
		},
	})
}
