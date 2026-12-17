package vote

import (
	"fmt"
	"strings"

	channelpost "github.com/leirbagxis/FreddyBot/internal/telegram/events/channelPost"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
)

func HandlerTelego(c Deps) telegohandler.Handler {
	return func(ctx *telegohandler.Context, update telego.Update) error {
		if update.CallbackQuery == nil {
			return nil
		}

		bot := ctx.Bot()
		data := update.CallbackQuery.Data
		if !strings.HasPrefix(data, "vote:") {
			return nil
		}

		// Extrair o emoji do callback data
		votedEmoji := strings.TrimPrefix(data, "vote:")

		var chatID int64
		var messageID int
		var inlineMessageID string
		var replyMarkup *telego.InlineKeyboardMarkup

		if update.CallbackQuery.Message != nil {
			msg := update.CallbackQuery.Message
			chatID = msg.GetChat().ID
			messageID = msg.GetMessageID()
			if m, ok := msg.(*telego.Message); ok {
				replyMarkup = m.ReplyMarkup
			}
		} else {
			inlineMessageID = update.CallbackQuery.InlineMessageID
		}

		if chatID == 0 && messageID == 0 && inlineMessageID == "" {
			logger.WarnCtx(ctx.Context(), "VOTE", "Recebido callback de voto sem identificador de mensagem: %v", update.CallbackQuery.ID)
			return nil
		}

		if votedEmoji == "" || len(data) > 64 {
			return nil
		}

		// 1. Registrar/Alternar voto; as contagens vêm da mesma
		// transação (sem leitura separada que envelhece).
		added, _, counts, err := c.VoteService.ToggleVote(ctx, chatID, messageID, inlineMessageID, update.CallbackQuery.From.ID, votedEmoji)
		if err != nil {
			logger.ErrorCtx(ctx.Context(), "VOTE", "Erro ao processar voto no banco: %v", err)
			_ = bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
				CallbackQueryID: update.CallbackQuery.ID,
				Text:            "Erro ao computar voto.",
			})
			return nil
		}

		// Feedback visual para o usuário
		feedback := fmt.Sprintf("Voto removido de %s", votedEmoji)
		if added {
			feedback = fmt.Sprintf("Você votou em %s!", votedEmoji)
		}
		_ = bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: update.CallbackQuery.ID,
			Text:            feedback,
		})

		// 2. Montar/atualizar o teclado com as contagens do toggle.
		ikb := replyMarkup
		updated := false

		// Reconstrução de teclado para mensagens inline: mesma
		// montagem do envio (linhas, estilo e posição da tira).
		if ikb == nil && inlineMessageID != "" {
			var sessionID string
			key := fmt.Sprintf("pb_inline_map:%s", inlineMessageID)
			if err := c.CacheService.Get(ctx, key, &sessionID); err == nil && sessionID != "" {
				if state, _ := c.CacheService.GetPostBuilderSession(ctx, sessionID); state != nil {
					ikb = channelpost.PostBuilderKeyboard(state)
					updated = ikb != nil
				}
			}
		}

		if ikb == nil {
			return nil
		}

		// Atualizar o teclado e convergir: voto concorrente pode
		// ter mudado as contagens entre o toggle e a edição; relê e
		// reedita se mudou (teto de 3 voltas), em vez de deixar o
		// teclado com contagem regredida.
		for attempt := 0; attempt < 3; attempt++ {
			changed := false
			for i, row := range ikb.InlineKeyboard {
				for j, btn := range row {
					if !strings.HasPrefix(btn.CallbackData, "vote:") {
						continue
					}
					emoji := strings.TrimPrefix(btn.CallbackData, "vote:")
					newText := voteButtonText(emoji, counts[emoji])
					if ikb.InlineKeyboard[i][j].Text != newText {
						ikb.InlineKeyboard[i][j].Text = newText
						changed = true
					}
				}
			}
			if !changed && !updated {
				break
			}
			updated = false
			editParams := &telego.EditMessageReplyMarkupParams{ReplyMarkup: ikb}
			if inlineMessageID != "" {
				editParams.InlineMessageID = inlineMessageID
			} else {
				editParams.ChatID = telego.ChatID{ID: chatID}
				editParams.MessageID = messageID
			}
			if _, err := bot.EditMessageReplyMarkup(ctx, editParams); err != nil {
				if !strings.Contains(err.Error(), "message is not modified") {
					logger.ErrorCtx(ctx.Context(), "VOTE", "Erro ao editar teclado: %v", err)
				}
				break
			}
			fresh, err := c.VoteService.GetVoteCounts(ctx, chatID, messageID, inlineMessageID)
			if err != nil || voteCountsEqual(fresh, counts) {
				break
			}
			counts = fresh
		}

		return nil
	}
}

// voteButtonText é o rótulo do botão de voto com a contagem.
// Emoji customizado (eid:) mantém o ícone e mostra só o número.
func voteButtonText(emoji string, count int64) string {
	if strings.HasPrefix(emoji, "eid:") {
		if count > 0 {
			return fmt.Sprintf("%d", count)
		}
		return " "
	}
	if count > 0 {
		return fmt.Sprintf("%s %d", emoji, count)
	}
	return emoji
}

func voteCountsEqual(a, b map[string]int64) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}
