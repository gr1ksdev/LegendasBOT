package middleware

import (
	"fmt"

	"github.com/leirbagxis/FreddyBot/internal/core/types"
	"github.com/leirbagxis/FreddyBot/internal/utils"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
)

func SaveUserMiddlewareTelego(c Deps) telegohandler.Handler {
	return func(ctx *telegohandler.Context, update telego.Update) error {
		var userId int64
		var firstName string
		var lastName string
		var username string

		if update.Message != nil && update.Message.From != nil {
			userId = update.Message.From.ID
			firstName = update.Message.From.FirstName
			lastName = update.Message.From.LastName
			username = fmt.Sprintf("@%s", update.Message.From.Username)
		} else if update.CallbackQuery != nil {
			userId = update.CallbackQuery.From.ID
			firstName = update.CallbackQuery.From.FirstName
			lastName = update.CallbackQuery.From.LastName
			username = fmt.Sprintf("@%s", update.CallbackQuery.From.Username)
		} else if update.InlineQuery != nil {
			userId = update.InlineQuery.From.ID
			firstName = update.InlineQuery.From.FirstName
			lastName = update.InlineQuery.From.LastName
			username = fmt.Sprintf("@%s", update.InlineQuery.From.Username)
		} else if update.MyChatMember != nil {
			userId = update.MyChatMember.From.ID
			firstName = update.MyChatMember.From.FirstName
			lastName = update.MyChatMember.From.LastName
			username = fmt.Sprintf("@%s", update.MyChatMember.From.Username)
		} else if update.ChosenInlineResult != nil {
			userId = update.ChosenInlineResult.From.ID
			firstName = update.ChosenInlineResult.From.FirstName
			lastName = update.ChosenInlineResult.From.LastName
			username = fmt.Sprintf("@%s", update.ChosenInlineResult.From.Username)
		}

		// Interação PRIVADA com o bot (mensagem/callback em chat
		// privado) prova que o usuário desbloqueou: limpa a marca
		// de inalcançável. Inline query, MyChatMember e login na
		// dashboard não provam nada e não limpam.
		privateInteraction := (update.Message != nil && update.Message.From != nil &&
			update.Message.Chat.Type == telego.ChatTypePrivate) ||
			(update.CallbackQuery != nil && update.CallbackQuery.Message != nil &&
				update.CallbackQuery.Message.GetChat().Type == telego.ChatTypePrivate)

		if userId != 0 {
			err := c.UserService.UpsertUser(ctx, types.UserUpsertInput{
				UserID:    userId,
				FirstName: utils.RemoveHTMLTags(firstName),
				LastName:  utils.RemoveHTMLTags(lastName),
				Username:  username,
			})
			if err != nil {
				logger.ErrorCtx(ctx.Context(), "DB", "Erro ao upsert do usuário: %v", err)
			} else if privateInteraction && c.AdminPanelService != nil {
				c.AdminPanelService.ClearUserBroadcastUnreachable(ctx, userId)
			}
		}

		return ctx.Next(update)
	}
}
