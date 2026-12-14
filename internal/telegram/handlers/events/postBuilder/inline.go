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

		// Safeguard: converte links Markdown crus preservando HTML ja existente, como <tg-emoji>.
		if utils.HasMarkdownLink(caption) {
			if strings.Contains(caption, "<") {
				caption = utils.NormalizeMarkdownLinks(caption, "postbuilder.inline")
			} else {
				caption = channelpost.DetectParseMode(caption)
			}
		} else if channelpost.IsMarkdown(caption) && !strings.Contains(caption, "<a href=") && !strings.Contains(caption, "<b>") && !strings.Contains(caption, "<tg-emoji") {
			caption = channelpost.DetectParseMode(caption)
		}

		displayCaption := caption
		if displayCaption == "" {
			displayCaption = "Postagem sem texto."
		}

		var kb *telego.InlineKeyboardMarkup
		if len(state.Buttons) > 0 || state.Reactions != "" {
			kb = &telego.InlineKeyboardMarkup{}
			for _, btn := range state.Buttons {
				kb.InlineKeyboard = append(kb.InlineKeyboard, []telego.InlineKeyboardButton{
					buildPostBuilderURLButton(btn, false),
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
							btn.Text = " "
						} else {
							btn.Text = val
						}
						reactionRow = append(reactionRow, btn)
					}
				}
				if len(reactionRow) > 0 {
					kb.InlineKeyboard = append(kb.InlineKeyboard, reactionRow)
				}
			}
		}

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
