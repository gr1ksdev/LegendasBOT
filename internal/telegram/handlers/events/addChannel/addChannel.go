package addchannel

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/leirbagxis/FreddyBot/internal/telegram/logs"
	"github.com/leirbagxis/FreddyBot/internal/utils"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/leirbagxis/FreddyBot/pkg/miniapp"
	"github.com/leirbagxis/FreddyBot/pkg/parser"
	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
)

func SendAddChannelPromptTelego(ctx context.Context, bot *telego.Bot, fromID, chatID int64, chatTitle, firstName string) error {
	logger.BotCtx(ctx, "AskAddChannel: Solicitação para o canal %d pelo usuário %d", chatID, fromID)

	data := map[string]string{
		"channelName": chatTitle,
		"channelId":   fmt.Sprintf("%d", chatID),
		"firstName":   firstName,
	}

	text, button := parser.GetMessageTelego("toadd-require-message", data)
	// button := &telego.InlineKeyboardMarkup{
	// 	InlineKeyboard: [][]telego.InlineKeyboardButton{
	// 		{
	// 			{Text: "✅ Sim", CallbackData: fmt.Sprintf("add-yes:%d", chatID), Style: "success"},
	// 			{Text: "❌ Não", CallbackData: fmt.Sprintf("add-not:%d", chatID), Style: "danger"},
	// 		},
	// 	},
	// }

	_, err := bot.SendMessage(ctx, &telego.SendMessageParams{
		ChatID:      telego.ChatID{ID: fromID},
		Text:        text,
		ReplyMarkup: button,
		ParseMode:   telego.ModeHTML,
	})
	return err
}

func AskAddChannelHandlerTelego(c Deps) telegohandler.Handler {
	return func(ctx *telegohandler.Context, update telego.Update) error {
		if update.MyChatMember == nil {
			return nil
		}

		chatID := update.MyChatMember.Chat.ID
		fromID := update.MyChatMember.From.ID
		chatTitle := update.MyChatMember.Chat.Title
		firstName := update.MyChatMember.From.FirstName

		if chatID == 0 {
			return nil
		}

		// Verificar se o canal já existe no banco
		existing, _ := c.ChannelService.GetChannelByID(ctx, chatID)
		if existing != nil {
			logger.BotCtx(ctx.Context(), "AskAddChannel: Canal %d já existe no banco.", chatID)
			return nil
		}

		return SendAddChannelPromptTelego(ctx, ctx.Bot(), fromID, chatID, chatTitle, firstName)
	}
}

func UpdateChannelInfoHandlerTelego(c Deps) telegohandler.Handler {
	return func(ctx *telegohandler.Context, update telego.Update) error {
		if update.MyChatMember == nil {
			return nil
		}

		chatID := update.MyChatMember.Chat.ID
		channel, err := c.ChannelService.GetChannelByID(ctx, chatID)
		if err != nil {
			return nil
		}

		logger.BotCtx(ctx.Context(), "UpdateChannelInfo: Atualizando metadados proativos para o canal %d", chatID)

		// Reutiliza a lógica de syncMetadata
		titleChanged := update.MyChatMember.Chat.Title != "" && update.MyChatMember.Chat.Title != channel.Title
		usernameURL := utils.NormalizeTelegramURL("@" + update.MyChatMember.Chat.Username)
		channelURL := utils.NormalizeTelegramURL(channel.InviteURL)
		usernameChanged := update.MyChatMember.Chat.Username != "" && usernameURL != channelURL && !strings.HasPrefix(channelURL, "https://t.me/+")

		if titleChanged || usernameChanged {
			logger.BotCtx(ctx.Context(), "Metadados do canal %d mudaram, sincronização agendada.", chatID)
		}

		return nil
	}
}

func AddYesHandlerTelego(c Deps) telegohandler.Handler {
	return func(ctx *telegohandler.Context, update telego.Update) error {
		if update.CallbackQuery == nil {
			return nil
		}

		bot := ctx.Bot()
		data := update.CallbackQuery.Data
		chatIDStr := strings.TrimPrefix(data, "add-yes:")
		chatID, _ := strconv.ParseInt(chatIDStr, 10, 64)

		logger.BotCtx(ctx.Context(), "AddYes: Iniciando vínculo do canal %d", chatID)

		// Reautorização: quem clica precisa ser admin/criador do
		// canal AGORA — o callback data é só o chatID e pode ser
		// forjado/replayado por quem nunca foi admin.
		if chatID == 0 || !isChannelAdminTelego(ctx, bot, chatID, update.CallbackQuery.From.ID) {
			_ = bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
				CallbackQueryID: update.CallbackQuery.ID,
				Text:            "❌ Você precisa ser administrador deste canal para vinculá-lo.",
				ShowAlert:       true,
			})
			return nil
		}
		// Canal já vinculado não é recriado nem troca de dono por aqui.
		if existing, _ := c.ChannelService.GetChannelByID(ctx, chatID); existing != nil {
			_ = bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
				CallbackQueryID: update.CallbackQuery.ID,
				Text:            "ℹ️ Este canal já está vinculado.",
				ShowAlert:       true,
			})
			return nil
		}

		// Buscar informações completas do chat
		chat, err := bot.GetChat(ctx, &telego.GetChatParams{ChatID: telego.ChatID{ID: chatID}})
		if err != nil {
			logger.ErrorCtx(ctx.Context(), "BOT", "Erro ao buscar chat %d: %v", chatID, err)

			text, kb := parser.GetMessageTelego("toadd-notfound-permissions-message", nil)
			_, _ = bot.EditMessageText(ctx, &telego.EditMessageTextParams{
				ChatID:      update.CallbackQuery.Message.GetChat().ChatID(),
				MessageID:   update.CallbackQuery.Message.GetMessageID(),
				Text:        text,
				ReplyMarkup: kb,
				ParseMode:   telego.ModeHTML,
			})

			_ = bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
				CallbackQueryID: update.CallbackQuery.ID,
				Text:            "❌ Erro ao obter dados do canal.",
				ShowAlert:       true,
			})
			return nil
		}

		inviteURL := chat.InviteLink
		if chat.Username != "" {
			inviteURL = "@" + chat.Username
		}

		// Buscar legendas globais das configurações do servidor
		serverConfig, _ := c.ServerService.GetConfig(ctx)
		globalDefault := ""
		globalNewPack := ""
		if serverConfig != nil {
			globalDefault = serverConfig.GlobalDefaultCaption
			globalNewPack = serverConfig.GlobalNewPackCaption
		}

		// Substituir placeholders dinâmicos (como username do bot)
		botInfo, _ := bot.GetMe(ctx)
		if botInfo != nil {
			globalDefault = strings.ReplaceAll(globalDefault, "{usernameBot}", botInfo.Username)
			globalNewPack = strings.ReplaceAll(globalNewPack, "{usernameBot}", botInfo.Username)
		}

		channel, err := c.ChannelService.CreateChannelWithDefaults(ctx, chatID, chat.Title, inviteURL, globalNewPack, globalDefault, update.CallbackQuery.From.ID)
		if err != nil {
			logger.ErrorCtx(ctx.Context(), "BOT", "Erro ao vincular canal: %v", err)

			_ = bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
				CallbackQueryID: update.CallbackQuery.ID,
				Text:            "❌ Erro ao vincular canal no banco de dados.",
				ShowAlert:       true,
			})
			return nil
		}

		// Preparar variáveis para a mensagem de sucesso
		botID, botUsername := int64(0), ""
		if botInfo != nil {
			botID, botUsername = botInfo.ID, botInfo.Username
		}
		vars := map[string]string{
			"botId":       fmt.Sprintf("%d", botID),
			"botUsername": botUsername,
			"firstName":   update.CallbackQuery.From.FirstName,
			"miniAppUrl":  miniapp.GenerateMiniAppUrl(fmt.Sprintf("%d", update.CallbackQuery.From.ID), chatIDStr),
			"channelId":   chatIDStr,
			"channelName": chat.Title,
		}

		text, kb := parser.GetMessageTelego("toadd-success-message", vars)

		params := &telego.EditMessageTextParams{
			ChatID:    update.CallbackQuery.Message.GetChat().ChatID(),
			MessageID: update.CallbackQuery.Message.GetMessageID(),
			Text:      text,
			ParseMode: telego.ModeHTML,
		}
		if kb != nil {
			params.ReplyMarkup = kb
		}

		msg, err := bot.EditMessageText(ctx, params)

		if err == nil {
			_ = bot.SetMessageReaction(ctx, &telego.SetMessageReactionParams{
				ChatID:    msg.GetChat().ChatID(),
				MessageID: msg.GetMessageID(),
				Reaction: []telego.ReactionType{
					&telego.ReactionTypeEmoji{
						Type:  telego.ReactionEmoji,
						Emoji: "🎉",
					},
				},
				IsBig: true,
			})
		}

		_ = bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: update.CallbackQuery.ID,
			Text:            "✅ Canal vinculado com sucesso!",
		})

		logs.LogAdminTelego(ctx, bot, channel)

		return nil
	}
}

func AddNotHandlerTelego(c Deps) telegohandler.Handler {
	return func(ctx *telegohandler.Context, update telego.Update) error {
		if update.CallbackQuery == nil {
			return nil
		}

		bot := ctx.Bot()
		text, kb := parser.GetMessageTelego("toadd-cancel-message", nil)

		params := &telego.EditMessageTextParams{
			ChatID:    update.CallbackQuery.Message.GetChat().ChatID(),
			MessageID: update.CallbackQuery.Message.GetMessageID(),
			Text:      text,
			ParseMode: telego.ModeHTML,
		}
		if kb != nil {
			params.ReplyMarkup = kb
		}

		_, _ = bot.EditMessageText(ctx, params)

		_ = bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: update.CallbackQuery.ID,
			Text:            "Operação cancelada.",
		})

		return nil
	}
}

// isChannelAdminTelego confere no Telegram se o usuário é
// criador/administrador do canal neste momento.
func isChannelAdminTelego(ctx context.Context, bot *telego.Bot, chatID, userID int64) bool {
	member, err := bot.GetChatMember(ctx, &telego.GetChatMemberParams{
		ChatID: telego.ChatID{ID: chatID},
		UserID: userID,
	})
	if err != nil || member == nil {
		return false
	}
	status := member.MemberStatus()
	return status == telego.MemberStatusCreator || status == telego.MemberStatusAdministrator
}
