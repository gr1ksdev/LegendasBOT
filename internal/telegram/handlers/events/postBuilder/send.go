package postbuilder

import (
	"fmt"
	"strings"

	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/core/services"
	channelpost "github.com/leirbagxis/FreddyBot/internal/telegram/events/channelPost"
	"github.com/leirbagxis/FreddyBot/internal/utils"
	"github.com/leirbagxis/FreddyBot/pkg/config"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
)

func handleSendToChannelsTelego(ctx *telegohandler.Context, chatID, userID int64, messageID int, sessionID, callbackQueryID string, c Deps) {
	bot := ctx.Bot()

	state, err := c.CacheService.GetPostBuilderSession(ctx, sessionID)
	if err != nil || state == nil {
		_ = bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: callbackQueryID,
			Text:            "⚠️ Sessão da postagem expirada ou não encontrada.",
			ShowAlert:       true,
		})
		backKB := &telego.InlineKeyboardMarkup{
			InlineKeyboard: [][]telego.InlineKeyboardButton{
				{
					{Text: "🔙 Voltar ao Post", CallbackData: "pb-saved-menu:" + sessionID},
				},
			},
		}
		_, _ = bot.EditMessageText(ctx, &telego.EditMessageTextParams{
			ChatID:      telego.ChatID{ID: chatID},
			MessageID:   messageID,
			Text:        "❌ <b>Sessão Expirada</b>\n\nEsta postagem não foi encontrada no servidor.",
			ParseMode:   telego.ModeHTML,
			ReplyMarkup: backKB,
		})
		return
	}

	channels, err := c.ChannelService.GetUserChannels(ctx, userID)
	if err != nil || len(channels) == 0 {
		_ = bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: callbackQueryID,
			Text:            "⚠️ Você não possui nenhum canal cadastrado para enviar postagens!",
			ShowAlert:       true,
		})
		backKB := &telego.InlineKeyboardMarkup{
			InlineKeyboard: [][]telego.InlineKeyboardButton{
				{
					{Text: "🔙 Voltar ao Post", CallbackData: "pb-saved-menu:" + sessionID},
				},
			},
		}
		_, _ = bot.EditMessageText(ctx, &telego.EditMessageTextParams{
			ChatID:      telego.ChatID{ID: chatID},
			MessageID:   messageID,
			Text:        "⚠️ <b>Nenhum Canal Cadastrado</b>\n\nVocê precisa cadastrar pelo menos um canal no bot para enviar postagens.",
			ParseMode:   telego.ModeHTML,
			ReplyMarkup: backKB,
		})
		return
	}

	_ = bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
		CallbackQueryID: callbackQueryID,
	})

	var rows [][]telego.InlineKeyboardButton
	for _, ch := range channels {
		rows = append(rows, []telego.InlineKeyboardButton{
			{Text: "📣 " + ch.Title, CallbackData: fmt.Sprintf("pb-send-apply:%d:%s", ch.ID, sessionID)},
		})
	}
	rows = append(rows, []telego.InlineKeyboardButton{
		{Text: "🔙 Voltar ao Post", CallbackData: "pb-saved-menu:" + sessionID},
	})

	kb := &telego.InlineKeyboardMarkup{InlineKeyboard: rows}
	_, _ = bot.EditMessageText(ctx, &telego.EditMessageTextParams{
		ChatID:      telego.ChatID{ID: chatID},
		MessageID:   messageID,
		Text:        "📢 <b>Enviar para Canal</b>\n\nSelecione o canal para o qual deseja enviar esta postagem:",
		ParseMode:   telego.ModeHTML,
		ReplyMarkup: kb,
	})
}

// userOwnsChannel confere se o canal pertence ao usuário (ou ele é
// admin/owner do bot). Callback forjado com channelID alheio não
// posta nem importa configuração de canal de outro dono.
func userOwnsChannel(ctx *telegohandler.Context, userID, channelID int64, c Deps) bool {
	if userID == config.OwnerID {
		return true
	}
	if user, err := c.UserService.GetUserByID(ctx, userID); err == nil && user != nil && user.IsAdmin {
		return true
	}
	channel, err := c.ChannelService.GetChannelByID(ctx, channelID)
	return err == nil && channel != nil && channel.OwnerID == userID
}

func handleSendApplyTelego(ctx *telegohandler.Context, chatID, userID int64, channelID int64, sessionID string, c Deps) {
	bot := ctx.Bot()
	// Reautorização antes de postar: dono do canal (ou admin do bot).
	if !userOwnsChannel(ctx, userID, channelID, c) {
		_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
			ChatID: telego.ChatID{ID: chatID},
			Text:   "❌ Este canal não pertence a você.",
		})
		return
	}
	state, err := c.CacheService.GetPostBuilderSession(ctx, sessionID)
	if err != nil || state == nil {
		_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
			ChatID: telego.ChatID{ID: chatID},
			Text:   "❌ Sessão de postagem não encontrada ou expirada.",
		})
		return
	}

	err = sendFinalPostTelego(ctx, channelID, userID, c, state, false)
	if err != nil {
		recordPostBuilderEvent(ctx, c, "postbuilder_failed", services.ChannelEventStatusError, userID, channelID, sessionID, map[string]any{"action": "send_to_channel"}, err)
		_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
			ChatID: telego.ChatID{ID: chatID},
			Text:   "❌ Erro ao enviar postagem para o canal.",
		})
		return
	}
	recordPostBuilderEvent(ctx, c, "postbuilder_sent_to_channel", services.ChannelEventStatusSuccess, userID, channelID, sessionID, map[string]any{"media_type": state.MediaType, "buttons": len(state.Buttons)}, nil)

	completionKB := &telego.InlineKeyboardMarkup{
		InlineKeyboard: [][]telego.InlineKeyboardButton{
			{
				{Text: "🔙 Voltar ao Post", CallbackData: "pb-saved-menu:" + sessionID},
			},
		},
	}

	_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
		ChatID:      telego.ChatID{ID: chatID},
		Text:        "✅ Postagem enviada com sucesso para o canal!",
		ReplyMarkup: completionKB,
	})
}

func sendFinalPostTelego(ctx *telegohandler.Context, chatID, userID int64, c Deps, state *cache.PostBuilderState, deleteState bool) error {
	var sb strings.Builder
	bot := ctx.Bot()

	if state.Title != "" {
		sb.WriteString(state.Title + "\n\n")
	}
	if state.Body != "" {
		sb.WriteString(state.Body + "\n\n")
	}
	if state.Footer != "" {
		sb.WriteString(state.Footer)
	}
	caption := sb.String()

	// Safeguard: converte links Markdown crus preservando HTML ja existente, como <tg-emoji>.
	if utils.HasMarkdownLink(caption) {
		if strings.Contains(caption, "<") {
			caption = utils.NormalizeMarkdownLinks(caption, "postbuilder.final")
		} else {
			caption = channelpost.DetectParseMode(caption)
		}
	} else if channelpost.IsMarkdown(caption) && !strings.Contains(caption, "<a href=") && !strings.Contains(caption, "<b>") && !strings.Contains(caption, "<tg-emoji") {
		caption = channelpost.DetectParseMode(caption)
	}

	var kb telego.ReplyMarkup
	if len(state.Buttons) > 0 || state.Reactions != "" {
		ikb := &telego.InlineKeyboardMarkup{}
		for _, btn := range state.Buttons {
			ikb.InlineKeyboard = append(ikb.InlineKeyboard, []telego.InlineKeyboardButton{
				buildPostBuilderURLButton(btn, true),
			})
		}

		if state.Reactions != "" {
			reactions := strings.Split(state.Reactions, ",")
			var reactionRow []telego.InlineKeyboardButton
			for _, r := range reactions {
				val := strings.TrimSpace(r)
				if val != "" {
					btn := telego.InlineKeyboardButton{
						CallbackData: "vote:" + val,
					}
					if strings.HasPrefix(val, "eid:") {
						btn.IconCustomEmojiID = strings.TrimPrefix(val, "eid:")
						btn.Text = " " // Texto mínimo para botões com ícone
					} else {
						btn.Text = val
					}
					reactionRow = append(reactionRow, btn)
				}
			}
			if len(reactionRow) > 0 {
				ikb.InlineKeyboard = append(ikb.InlineKeyboard, reactionRow)
			}
		}
		kb = ikb
	}

	paramsPhoto := &telego.SendPhotoParams{
		ChatID:    telego.ChatID{ID: chatID},
		Photo:     telego.InputFile{FileID: state.MediaFileID},
		Caption:   caption,
		ParseMode: telego.ModeHTML,
	}
	if kb != nil {
		paramsPhoto.ReplyMarkup = kb
	}

	var sentMsgID int
	var err error
	switch state.MediaType {
	case "photo":
		msg, e := bot.SendPhoto(ctx, paramsPhoto)
		err = e
		if msg != nil {
			sentMsgID = msg.MessageID
		}
	case "video":
		params := &telego.SendVideoParams{
			ChatID:    telego.ChatID{ID: chatID},
			Video:     telego.InputFile{FileID: state.MediaFileID},
			Caption:   caption,
			ParseMode: telego.ModeHTML,
		}
		if kb != nil {
			params.ReplyMarkup = kb
		}
		msg, e := bot.SendVideo(ctx, params)
		err = e
		if msg != nil {
			sentMsgID = msg.MessageID
		}
	case "animation":
		params := &telego.SendAnimationParams{
			ChatID:    telego.ChatID{ID: chatID},
			Animation: telego.InputFile{FileID: state.MediaFileID},
			Caption:   caption,
			ParseMode: telego.ModeHTML,
		}
		if kb != nil {
			params.ReplyMarkup = kb
		}
		msg, e := bot.SendAnimation(ctx, params)
		err = e
		if msg != nil {
			sentMsgID = msg.MessageID
		}
	case "audio":
		params := &telego.SendAudioParams{
			ChatID:    telego.ChatID{ID: chatID},
			Audio:     telego.InputFile{FileID: state.MediaFileID},
			Caption:   caption,
			ParseMode: telego.ModeHTML,
		}
		if kb != nil {
			params.ReplyMarkup = kb
		}
		msg, e := bot.SendAudio(ctx, params)
		err = e
		if msg != nil {
			sentMsgID = msg.MessageID
		}
	case "document":
		params := &telego.SendDocumentParams{
			ChatID:    telego.ChatID{ID: chatID},
			Document:  telego.InputFile{FileID: state.MediaFileID},
			Caption:   caption,
			ParseMode: telego.ModeHTML,
		}
		if kb != nil {
			params.ReplyMarkup = kb
		}
		msg, e := bot.SendDocument(ctx, params)
		err = e
		if msg != nil {
			sentMsgID = msg.MessageID
		}
	case "sticker":
		params := &telego.SendStickerParams{
			ChatID:  telego.ChatID{ID: chatID},
			Sticker: telego.InputFile{FileID: state.MediaFileID},
		}
		if kb != nil {
			params.ReplyMarkup = kb
		}
		msg, e := bot.SendSticker(ctx, params)
		err = e
		if msg != nil {
			sentMsgID = msg.MessageID
		}
	default:
		params := &telego.SendMessageParams{
			ChatID:    telego.ChatID{ID: chatID},
			Text:      caption,
			ParseMode: telego.ModeHTML,
		}
		if kb != nil {
			params.ReplyMarkup = kb
		}
		msg, e := bot.SendMessage(ctx, params)
		err = e
		if msg != nil {
			sentMsgID = msg.MessageID
		}
	}

	if err != nil {
		logger.ErrorCtx(ctx.Context(), "BOT", "PostBuilder: Error sending final post: %v", err)
	} else if deleteState && sentMsgID > 0 && state.AutoDeleteMin > 0 && c.AutoDeleteService != nil {
		_ = c.AutoDeleteService.ScheduleAutoDelete(ctx, chatID, sentMsgID, state.AutoDeleteMin)
	}

	if deleteState {
		c.CacheService.DeletePostBuilderState(ctx, userID)
	}
	return err
}
