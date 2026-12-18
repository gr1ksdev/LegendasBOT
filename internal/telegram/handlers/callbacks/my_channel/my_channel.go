package mychannel

import (
	"fmt"

	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/leirbagxis/FreddyBot/pkg/parser"
	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
)

func HandlerTelego(c Deps) telegohandler.Handler {
	return func(ctx *telegohandler.Context, update telego.Update) error {
		if update.CallbackQuery == nil || update.CallbackQuery.Message == nil {
			return nil
		}

		userID := update.CallbackQuery.From.ID
		bot := ctx.Bot()

		channels, err := c.ChannelService.GetUserChannels(ctx, userID)
		if err != nil || len(channels) == 0 {
			_ = bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
				CallbackQueryID: update.CallbackQuery.ID,
				Text:            "❌ Você ainda não possui nenhum canal vinculado.",
				ShowAlert:       true,
			})
			return nil
		}

		text, _ := parser.GetMessageTelego("profile-user-channels", map[string]string{})

		var finalButtons [][]parser.Button

		// Adiciona os botões dinâmicos
		for _, channel := range channels {
			finalButtons = append(finalButtons, []parser.Button{
				{
					Text:              channel.Title,
					CallbackData:      fmt.Sprintf("config:%d", channel.ID),
					Style:             "primary",
					IconCustomEmojiID: "5294006019381282345",
				},
			})
		}

		replyMarkup := parser.BuildInlineKeyboardTelego(finalButtons)

		// Botões padrão do parser (ex.: "Voltar") entram por último,
		// depois da lista de canais, sem conversão — preservando
		// style, custom emoji e demais campos do teclado original.
		_, homeButtons := parser.GetMessageTelego("profile-user-channels", map[string]string{})
		if homeButtons != nil && len(homeButtons.InlineKeyboard) > 0 {
			if replyMarkup == nil {
				replyMarkup = &telego.InlineKeyboardMarkup{}
			}
			replyMarkup.InlineKeyboard = append(replyMarkup.InlineKeyboard, homeButtons.InlineKeyboard...)
		}

		params := &telego.EditMessageTextParams{
			ChatID:    update.CallbackQuery.Message.GetChat().ChatID(),
			MessageID: update.CallbackQuery.Message.GetMessageID(),
			Text:      text,
			ParseMode: telego.ModeHTML,
		}
		if replyMarkup != nil {
			params.ReplyMarkup = replyMarkup
		}
		_, err = bot.EditMessageText(ctx, params)

		if err != nil {
			logger.ErrorCtx(ctx.Context(), "BOT", "Erro ao editar mensagem: %v", err)
		}

		_ = bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: update.CallbackQuery.ID,
		})

		return nil
	}
}
