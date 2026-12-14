package claimchannel

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/leirbagxis/FreddyBot/pkg/miniapp"
	"github.com/leirbagxis/FreddyBot/pkg/parser"
	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
)

func HandlerTelego(c Deps) telegohandler.InlineQueryHandler {
	return func(ctx *telegohandler.Context, inlineQuery telego.InlineQuery) error {
		query := inlineQuery.Query
		from := inlineQuery.From

		cmd := strings.Split(query, " ")
		if len(cmd) == 0 || strings.ToLower(cmd[0]) != "claim" {
			return nil
		}

		bot := ctx.Bot()

		if len(cmd) < 2 {
			article := buildErrorArticleTelego(from.ID, "invalid", "🔎 ID Inválido", "⚠️ O ID deve ser um número válido.")
			_ = bot.AnswerInlineQuery(ctx, &telego.AnswerInlineQueryParams{
				InlineQueryID: inlineQuery.ID,
				Results:       []telego.InlineQueryResult{article},
				CacheTime:     0,
			})
			return nil
		}

		channelIdRaw := strings.TrimSpace(cmd[1])
		channelIdRaw = strings.Map(func(r rune) rune {
			if r >= 0x2066 && r <= 0x2069 {
				return -1
			}
			return r
		}, channelIdRaw)

		channelID, err := strconv.ParseInt(channelIdRaw, 10, 64)
		if err != nil {
			article := buildErrorArticleTelego(from.ID, "invalid_format", "🔎 ID Inválido", "⚠️ O ID deve ser um número válido.")
			_ = bot.AnswerInlineQuery(ctx, &telego.AnswerInlineQueryParams{
				InlineQueryID: inlineQuery.ID,
				Results:       []telego.InlineQueryResult{article},
				CacheTime:     0,
			})
			return nil
		}

		channel, _ := c.ChannelService.GetChannelByID(ctx, channelID)
		if channel == nil {
			article := buildErrorArticleTelego(from.ID, "not_found", "⚠️ Canal não encontrado", "🚫 Este canal não está cadastrado no sistema.")
			_ = bot.AnswerInlineQuery(ctx, &telego.AnswerInlineQueryParams{
				InlineQueryID: inlineQuery.ID,
				Results:       []telego.InlineQueryResult{article},
				CacheTime:     0,
			})
			return nil
		}

		admins, err := bot.GetChatAdministrators(ctx, &telego.GetChatAdministratorsParams{
			ChatID: telego.ChatID{ID: channelID},
		})
		if err != nil {
			article := buildErrorArticleTelego(from.ID, "admin_error", "⚠️ Erro ao acessar canal", "🚫 O bot pode não estar no canal ou o ID está errado.")
			_ = bot.AnswerInlineQuery(ctx, &telego.AnswerInlineQueryParams{
				InlineQueryID: inlineQuery.ID,
				Results:       []telego.InlineQueryResult{article},
				CacheTime:     0,
			})
			return nil
		}

		isOwner := false
		for _, admin := range admins {
			if admin.MemberStatus() == telego.MemberStatusCreator {
				if owner, ok := admin.(*telego.ChatMemberOwner); ok && owner.User.ID == from.ID {
					isOwner = true
					break
				}
			}
		}
		if !isOwner {
			article := buildErrorArticleTelego(from.ID, "not_owner", "🚫 Sem Permissão", fmt.Sprintf("⚠️ Você não é o criador/dono deste canal (%d).", channelID))
			_ = bot.AnswerInlineQuery(ctx, &telego.AnswerInlineQueryParams{
				InlineQueryID: inlineQuery.ID,
				Results:       []telego.InlineQueryResult{article},
				CacheTime:     0,
			})
			return nil
		}

		ownerUser, err := c.UserService.GetUserByID(ctx, channel.OwnerID)
		if err != nil {
			article := buildErrorArticleTelego(from.ID, "user_error", "❌ Erro ao buscar proprietário", "Erro ao buscar usuário proprietário.")
			_ = bot.AnswerInlineQuery(ctx, &telego.AnswerInlineQueryParams{
				InlineQueryID: inlineQuery.ID,
				Results:       []telego.InlineQueryResult{article},
				CacheTime:     0,
			})
			return nil
		}

		session, err := c.SessionManager.CreateClaimSession(ctx, channelID, channel.OwnerID, from.ID)
		if err != nil {
			logger.ErrorCtx(ctx.Context(), "BOT", "Erro ao criar cache: %v", err)
			return nil
		}

		vars := map[string]string{
			"channelId":   fmt.Sprint(channelID),
			"channelName": channel.Title,
			"ownerId":     fmt.Sprint(ownerUser.UserId),
			"ownerName":   ownerUser.FirstName,
			"sessionKey":  session.Key,
		}

		text, kb := parser.GetMessageTelego("claim-ownership-require-message", vars)

		article := &telego.InlineQueryResultArticle{
			Type:        "article",
			ID:          fmt.Sprintf("claim_success_%d", from.ID),
			Title:       "✅ Canal Encontrado",
			Description: fmt.Sprintf("Canal %d - Confirme a propriedade", channelID),
			InputMessageContent: &telego.InputTextMessageContent{
				MessageText: text,
				ParseMode:   telego.ModeHTML,
			},
			ReplyMarkup: kb,
		}

		_ = bot.AnswerInlineQuery(ctx, &telego.AnswerInlineQueryParams{
			InlineQueryID: inlineQuery.ID,
			Results:       []telego.InlineQueryResult{article},
			CacheTime:     0,
		})
		return nil
	}
}

func AcceptClaimHandlerTelego(c Deps) telegohandler.Handler {
	return func(ctx *telegohandler.Context, update telego.Update) error {
		if update.CallbackQuery == nil {
			return nil
		}

		bot := ctx.Bot()
		callback := update.CallbackQuery
		from := callback.From

		callbackData := callback.Data
		parts := strings.Split(callbackData, ":")
		if len(parts) != 2 {
			logger.WarnCtx(ctx.Context(), "BOT", "Callback invalido: %s", callbackData)
			return nil
		}

		getSession, err := c.SessionManager.GetChannelSession(ctx, parts[1])
		if err != nil {
			_ = bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
				CallbackQueryID: update.CallbackQuery.ID,
				Text:            "⌛ Tempo Esgotado. Faça o processo novamente!",
				ShowAlert:       true,
			})
			return nil
		}

		// Reautorização: só o criador que iniciou o claim aceita, e
		// ele precisa continuar sendo o criador do canal. A mensagem
		// inline é visível para terceiros com a sessionKey.
		if from.ID != getSession.NewOwnerID {
			_ = bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
				CallbackQueryID: update.CallbackQuery.ID,
				Text:            "❌ Este claim pertence a outro usuário.",
				ShowAlert:       true,
			})
			return nil
		}
		admins, err := bot.GetChatAdministrators(ctx, &telego.GetChatAdministratorsParams{
			ChatID: telego.ChatID{ID: getSession.ChannelID},
		})
		stillCreator := false
		if err == nil {
			for _, admin := range admins {
				if admin.MemberStatus() == telego.MemberStatusCreator {
					if owner, ok := admin.(*telego.ChatMemberOwner); ok && owner.User.ID == from.ID {
						stillCreator = true
					}
				}
			}
		}
		if !stillCreator {
			_ = bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
				CallbackQueryID: update.CallbackQuery.ID,
				Text:            "❌ Você não é mais o criador deste canal.",
				ShowAlert:       true,
			})
			return nil
		}

		channel, err := c.ChannelService.GetChannelByID(ctx, getSession.ChannelID)
		if err != nil {
			logger.ErrorCtx(ctx.Context(), "BOT", "Erro ao obter info do canal: %v", err)
			_ = bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
				CallbackQueryID: update.CallbackQuery.ID,
				Text:            "❌ Erro ao obter informações do canal!",
				ShowAlert:       true,
			})
			return nil
		}

		_ = c.SessionManager.DeleteChannelSession(ctx, parts[1])

		err = c.ChannelService.UpdateOwnerChannel(ctx, getSession.ChannelID, getSession.OwnerID, getSession.NewOwnerID)
		if err != nil {
			logger.ErrorCtx(ctx.Context(), "BOT", "Erro ao transferir posse do canal: %v", err)
			return nil
		}

		userId := fmt.Sprintf("%d", getSession.NewOwnerID)
		channelId := fmt.Sprintf("%d", channel.ID)

		data := map[string]string{
			"channelId":   fmt.Sprintf("%d", getSession.ChannelID),
			"channelName": channel.Title,
			"miniAppUrl":  miniapp.GenerateMiniAppUrl(userId, channelId),
		}

		textNew, kbNew := parser.GetMessageTelego("success-new-paccess-message", data)
		params := &telego.SendMessageParams{
			ChatID:    telego.ChatID{ID: from.ID},
			Text:      textNew,
			ParseMode: telego.ModeHTML,
		}
		if kbNew != nil {
			params.ReplyMarkup = kbNew
		}
		_, _ = bot.SendMessage(ctx, params)

		_ = bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: update.CallbackQuery.ID,
		})

		return nil
	}
}

func buildErrorArticleTelego(userID int64, idSuffix, title, message string) *telego.InlineQueryResultArticle {
	return &telego.InlineQueryResultArticle{
		Type:  "article",
		ID:    fmt.Sprintf("error_%s_%d", idSuffix, userID),
		Title: title,
		InputMessageContent: &telego.InputTextMessageContent{
			MessageText: message,
			ParseMode:   telego.ModeHTML,
		},
	}
}
