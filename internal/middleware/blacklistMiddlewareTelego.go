package middleware

import (
	"strings"

	"github.com/leirbagxis/FreddyBot/pkg/config"
	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
)

func CheckBlacklistMiddlewareTelego(c Deps) telegohandler.Handler {
	return func(ctx *telegohandler.Context, upt telego.Update) error {
		// Ignorar postagens de canal aqui, pois elas são tratadas no handler de channelPost
		if upt.ChannelPost != nil || upt.EditedChannelPost != nil {
			return ctx.Next(upt)
		}
		// Eventos de membro (bot adicionado/removido) não são
		// interação do usuário e o autor pode não estar cadastrado;
		// o vínculo em si reautoriza no add-yes.
		if upt.MyChatMember != nil || upt.ChatMember != nil {
			return ctx.Next(upt)
		}

		userID := GetUpdateUserIDTelego(upt)
		if userID == 0 {
			return ctx.Next(upt)
		}

		// Owner nunca é bloqueado
		if userID == config.OwnerID {
			return ctx.Next(upt)
		}

		user, err := c.UserService.GetUserByID(ctx, userID)
		if err != nil || user == nil {
			// Fail-closed: erro de banco não libera quem pode estar
			// na blacklist. Usuário novo (não cadastrado) também é
			// barrado aqui — o saveUser roda antes e cadastra quem
			// interage; /start e /ouvidoria continuam liberados abaixo.
			if upt.Message != nil && (strings.HasPrefix(upt.Message.Text, "/start") || strings.HasPrefix(upt.Message.Text, "/ouvidoria")) {
				return ctx.Next(upt)
			}
			if upt.CallbackQuery != nil {
				_ = ctx.Bot().AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
					CallbackQueryID: upt.CallbackQuery.ID,
					Text:            "⚠️ Não foi possível verificar seu acesso agora. Tente novamente em instantes.",
					ShowAlert:       true,
				})
			}
			return nil
		}

		if !user.IsBlacklisted {
			return ctx.Next(upt)
		}

		// Se está na blacklist, apenas /start e /ouvidoria são permitidos
		if upt.Message != nil && (strings.HasPrefix(upt.Message.Text, "/start") || strings.HasPrefix(upt.Message.Text, "/ouvidoria")) {
			return ctx.Next(upt)
		}

		// Bloquear outras interações
		if upt.CallbackQuery != nil {
			_ = ctx.Bot().AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
				CallbackQueryID: upt.CallbackQuery.ID,
				Text:            "❌ Você está na blacklist e seus comandos estão bloqueados.",
				ShowAlert:       true,
			})
			return nil
		}

		// Para outras mensagens, podemos enviar um aviso silencioso ou apenas ignorar
		return nil
	}
}
