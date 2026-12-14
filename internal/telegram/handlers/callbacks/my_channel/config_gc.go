package mychannel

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

func ConfigHandlerTelego(c Deps) telegohandler.Handler {
	return func(ctx *telegohandler.Context, update telego.Update) error {
		if update.CallbackQuery == nil || update.CallbackQuery.Message == nil {
			return nil
		}

		userID := update.CallbackQuery.From.ID
		bot := ctx.Bot()

		callbackData := update.CallbackQuery.Data
		parts := strings.Split(callbackData, ":")
		if len(parts) != 2 {
			logger.WarnCtx(ctx.Context(), "BOT", "Callback invalido: %s", callbackData)
			return nil
		}

		channelIdString := parts[1]
		channelId, err := strconv.ParseInt(channelIdString, 10, 64)
		if err != nil {
			logger.ErrorCtx(ctx.Context(), "BOT", "Error parsing channelId: %v", err)
			return nil
		}
		channel, err := c.ChannelService.GetChannelByTwoID(ctx, userID, channelId)
		if err != nil {
			logger.ErrorCtx(ctx.Context(), "BOT", "Erro ao buscar canal: %v", err)
			_ = bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
				CallbackQueryID: update.CallbackQuery.ID,
				Text:            "❌ Este canal não está vinculado ao bot!",
				ShowAlert:       true,
			})
			return nil
		}

		userIDStr := fmt.Sprintf("%d", userID)

		data := map[string]string{
			"title":     channel.Title,
			"channelId": channelIdString,
			"webAppUrl": miniapp.GenerateMiniAppUrl(userIDStr, channelIdString),
		}

		templateName := "config-channel"
		text, kb := parser.GetMessageTelego(templateName, data)

		err = c.CacheService.SetSelectedChannel(ctx, userID, channelId)
		if err != nil {
			logger.ErrorCtx(ctx.Context(), "BOT", "Erro ao criar sessão: %v", err)
			_ = bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
				CallbackQueryID: update.CallbackQuery.ID,
				Text:            "⌛ Canal não encontrado ou não pertence a você!",
				ShowAlert:       true,
			})
			return nil
		}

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
		})

		return nil
	}
}

func GroupChannelHandlerTelego(c Deps) telegohandler.Handler {
	return func(ctx *telegohandler.Context, update telego.Update) error {
		if update.CallbackQuery == nil || update.CallbackQuery.Message == nil {
			return nil
		}

		userID := update.CallbackQuery.From.ID
		bot := ctx.Bot()

		callbackData := update.CallbackQuery.Data
		parts := strings.Split(callbackData, ":")
		if len(parts) != 2 {
			logger.WarnCtx(ctx.Context(), "BOT", "Callback invalido: %s", callbackData)
			return nil
		}

		channelIdString := parts[1]
		channelId, err := strconv.ParseInt(channelIdString, 10, 64)
		if err != nil {
			logger.ErrorCtx(ctx.Context(), "BOT", "Error parsing channelId: %v", err)
			return nil
		}
		_, err = c.ChannelService.GetChannelByTwoID(ctx, userID, channelId)
		if err != nil {
			logger.ErrorCtx(ctx.Context(), "BOT", "Erro ao buscar canal: %v", err)
			_ = bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
				CallbackQueryID: update.CallbackQuery.ID,
				Text:            "⌛ Canal não encontrado ou não pertence a você!",
				ShowAlert:       true,
			})
			return nil
		}

		data := map[string]string{
			"channelId": channelIdString,
		}
		text, kb := parser.GetMessageTelego("ask-gc-message", data)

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
		})

		return nil
	}
}
