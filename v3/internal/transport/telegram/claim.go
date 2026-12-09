package telegram

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/google/uuid"
)

// InlineQuery trata consultas inline: "claim <channelID>" gera um artigo
// para o dono real do canal confirmar a posse.
func (h *Handlers) InlineQuery(ctx context.Context, iq *gotgbot.InlineQuery) error {
	parts := strings.Fields(iq.Query)
	if len(parts) == 0 || !strings.EqualFold(parts[0], "claim") {
		return nil
	}

	if len(parts) < 2 {
		return h.answerInline(ctx, iq.Id, errorArticle(iq.From.Id, "invalid", "🔎 ID Inválido", "⚠️ O ID deve ser um número válido."))
	}

	channelID, err := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
	if err != nil {
		return h.answerInline(ctx, iq.Id, errorArticle(iq.From.Id, "invalid_format", "🔎 ID Inválido", "⚠️ O ID deve ser um número válido."))
	}

	channel, err := h.ChannelRead.GetChannel(ctx, channelID)
	if err != nil || channel == nil {
		return h.answerInline(ctx, iq.Id, errorArticle(iq.From.Id, "not_found", "⚠️ Canal não encontrado", "🚫 Este canal não está cadastrado no sistema."))
	}

	admins, err := h.Bot.GetChatAdministratorsWithContext(ctx, channelID, &gotgbot.GetChatAdministratorsOpts{})
	if err != nil {
		return h.answerInline(ctx, iq.Id, errorArticle(iq.From.Id, "admin_error", "⚠️ Erro ao acessar canal", "🚫 O bot pode não estar no canal ou o ID está errado."))
	}

	isOwner := false
	for _, admin := range admins {
		if admin.GetStatus() == "creator" && admin.GetUser().Id == iq.From.Id {
			isOwner = true
			break
		}
	}
	if !isOwner {
		return h.answerInline(ctx, iq.Id, errorArticle(iq.From.Id, "not_owner", "🚫 Sem Permissão", fmt.Sprintf("⚠️ Você não é o criador/dono deste canal (%d).", channelID)))
	}

	key := uuid.NewString()
	if err := h.Sessions.SetClaim(ctx, key, ClaimSession{
		ChannelID:  channelID,
		OwnerID:    channel.OwnerID,
		NewOwnerID: iq.From.Id,
	}); err != nil {
		return err
	}

	ownerID := channel.OwnerID
	ownerName := ""
	if owner, err := h.Users.Get(ctx, channel.OwnerID); err == nil && owner != nil {
		ownerName = owner.FirstName
	}

	text, buttons, err := h.Messages.Render("claim-ownership-require-message", map[string]string{
		"channelId":   strconv.FormatInt(channelID, 10),
		"channelName": channel.Title,
		"ownerId":     strconv.FormatInt(ownerID, 10),
		"ownerName":   ownerName,
		"sessionKey":  key,
	})
	if err != nil {
		return err
	}

	kb := ButtonsToKeyboard(buttons)
	article := gotgbot.InlineQueryResultArticle{
		Id:          fmt.Sprintf("claim_success_%d", iq.From.Id),
		Title:       "✅ Canal Encontrado",
		Description: fmt.Sprintf("Canal %d - Confirme a propriedade", channelID),
		InputMessageContent: gotgbot.InputTextMessageContent{
			MessageText: text,
			ParseMode:   parseHTML,
		},
		ReplyMarkup: &kb,
	}
	return h.answerInline(ctx, iq.Id, article)
}

func (h *Handlers) answerInline(ctx context.Context, id string, results ...gotgbot.InlineQueryResult) error {
	cacheTime := int64(0)
	_, err := h.Bot.AnswerInlineQueryWithContext(ctx, id, results, &gotgbot.AnswerInlineQueryOpts{CacheTime: &cacheTime})
	return err
}

func errorArticle(userID int64, suffix, title, message string) gotgbot.InlineQueryResult {
	return gotgbot.InlineQueryResultArticle{
		Id:    fmt.Sprintf("error_%s_%d", suffix, userID),
		Title: title,
		InputMessageContent: gotgbot.InputTextMessageContent{
			MessageText: message,
			ParseMode:   parseHTML,
		},
	}
}
