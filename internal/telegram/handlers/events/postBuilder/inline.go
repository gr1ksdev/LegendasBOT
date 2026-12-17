package postbuilder

import (
	"fmt"
	"strings"
	"time"

	channelpost "github.com/leirbagxis/FreddyBot/internal/telegram/events/channelPost"
	"github.com/leirbagxis/FreddyBot/internal/utils"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
)

func ChosenInlineResultHandlerTelego(c Deps) telegohandler.ChosenInlineResultHandler {
	return func(ctx *telegohandler.Context, result telego.ChosenInlineResult) error {
		sessionID := result.ResultID
		inlineMessageID := result.InlineMessageID

		if sessionID != "" && inlineMessageID != "" {
			key := fmt.Sprintf("pb_inline_map:%s", inlineMessageID)
			err := c.CacheService.Set(ctx, key, sessionID, 24*time.Hour)
			if err != nil {
				logger.ErrorCtx(ctx.Context(), "BOT", "❌ Erro ao salvar mapeamento inline no Redis: %v", err)
			}
		}

		return nil
	}
}

func InlineHandlerTelego(c Deps) telegohandler.InlineQueryHandler {
	return func(ctx *telegohandler.Context, inlineQuery telego.InlineQuery) error {
		bot := ctx.Bot()
		query := inlineQuery.Query
		if !strings.HasPrefix(query, "pb ") {
			return nil
		}

		id := strings.TrimSpace(strings.TrimPrefix(query, "pb "))
		if id == "" {
			return nil
		}

		state, err := c.CacheService.GetPostBuilderSession(ctx, id)
		// Sessão com dono só envia pelo inline de quem gerou o
		// código; para outro usuário é como se não existisse.
		if err == nil && state != nil && state.OwnerID != 0 && state.OwnerID != inlineQuery.From.ID {
			state = nil
		}
		if err != nil || state == nil {
			logger.WarnCtx(ctx.Context(), "BOT", "InlineHandler: Sessão %s não encontrada ou expirada", id)
			_ = bot.AnswerInlineQuery(ctx, &telego.AnswerInlineQueryParams{
				InlineQueryID: inlineQuery.ID,
				Results: []telego.InlineQueryResult{
					&telego.InlineQueryResultArticle{
						Type:  "article",
						ID:    "not_found",
						Title: "❌ Postagem não encontrada",
						InputMessageContent: &telego.InputTextMessageContent{
							MessageText: "Esta postagem não existe ou já expirou.",
						},
					},
				},
				CacheTime: 0,
			})
			return nil
		}

		var sb strings.Builder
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

		// Safeguard: HTML já pronto fica; formatação do editor
		// (incl. <u>/<tg-emoji>) passa pelo DetectParseMode.
		caption = channelpost.FormatPostBuilderText(caption)
		// Inline acima do teto é recusado pelo Telegram e o
		// resultado some; trunca preservando as tags.
		hasMedia := state.MediaType != "" && state.MediaType != "sticker"
		caption = utils.FitTelegramHTML(caption, utils.TelegramLimitRunes(hasMedia))

		displayCaption := caption
		if displayCaption == "" {
			displayCaption = "Postagem sem texto."
		}

		kb := channelpost.PostBuilderKeyboard(state)

		var result telego.InlineQueryResult
		switch state.MediaType {
		case "photo":
			res := &telego.InlineQueryResultCachedPhoto{
				Type:        "photo",
				ID:          id,
				PhotoFileID: state.MediaFileID,
				Caption:     caption,
				ParseMode:   telego.ModeHTML,
			}
			if kb != nil {
				res.ReplyMarkup = kb
			}
			result = res
		case "video":
			res := &telego.InlineQueryResultCachedVideo{
				Type:        "video",
				ID:          id,
				VideoFileID: state.MediaFileID,
				Title:       "Video Post",
				Caption:     caption,
				ParseMode:   telego.ModeHTML,
			}
			if kb != nil {
				res.ReplyMarkup = kb
			}
			result = res
		case "animation":
			res := &telego.InlineQueryResultCachedMpeg4Gif{
				Type:        "mpeg4_gif",
				ID:          id,
				Mpeg4FileID: state.MediaFileID,
				Caption:     caption,
				ParseMode:   telego.ModeHTML,
			}
			if kb != nil {
				res.ReplyMarkup = kb
			}
			result = res
		case "audio":
			res := &telego.InlineQueryResultCachedAudio{
				Type:        "audio",
				ID:          id,
				AudioFileID: state.MediaFileID,
				Caption:     caption,
				ParseMode:   telego.ModeHTML,
			}
			if kb != nil {
				res.ReplyMarkup = kb
			}
			result = res
		case "document":
			res := &telego.InlineQueryResultCachedDocument{
				Type:           "document",
				ID:             id,
				DocumentFileID: state.MediaFileID,
				Title:          "Document Post",
				Caption:        caption,
				ParseMode:      telego.ModeHTML,
			}
			if kb != nil {
				res.ReplyMarkup = kb
			}
			result = res
		case "sticker":
			res := &telego.InlineQueryResultCachedSticker{
				Type:          "sticker",
				ID:            id,
				StickerFileID: state.MediaFileID,
			}
			if kb != nil {
				res.ReplyMarkup = kb
			}
			result = res
		default:
			res := &telego.InlineQueryResultArticle{
				Type:  "article",
				ID:    id,
				Title: "Post Builder",
				InputMessageContent: &telego.InputTextMessageContent{
					MessageText: displayCaption,
					ParseMode:   telego.ModeHTML,
				},
			}
			if kb != nil {
				res.ReplyMarkup = kb
			}
			result = res
		}

		if err := bot.AnswerInlineQuery(ctx, &telego.AnswerInlineQueryParams{
			InlineQueryID: inlineQuery.ID,
			Results:       []telego.InlineQueryResult{result},
			CacheTime:     0,
			IsPersonal:    true,
		}); err != nil {
			logger.ErrorCtx(ctx.Context(), "BOT", "Erro ao responder Inline Query: %v", err)
		}

		return nil
	}
}
