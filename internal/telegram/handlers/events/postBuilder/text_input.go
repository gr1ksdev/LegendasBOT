package postbuilder

import (
	"fmt"
	"strings"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/core/services"
	"github.com/leirbagxis/FreddyBot/internal/core/types"
	channelpost "github.com/leirbagxis/FreddyBot/internal/telegram/events/channelPost"
	"github.com/leirbagxis/FreddyBot/internal/utils"
	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
)

func handleTextInputTelego(ctx *telegohandler.Context, update telego.Update, c Deps, state *cache.PostBuilderState) error {
	text := update.Message.Text
	bot := ctx.Bot()
	chatID := update.Message.Chat.ID
	userID := update.Message.From.ID

	// Check if user is in schedule input flow
	scheduleState, _ := c.CacheService.GetScheduleState(ctx, userID)
	if scheduleState != nil && scheduleState.SessionID != "" {
		handleScheduleTextInput(ctx, chatID, userID, text, scheduleState, c)
		return nil
	}

	// Processar texto com entidades
	formattedText := channelpost.ProcessTextWithFormattingTelego(text, update.Message.Entities)

	if state.PromptMessageID != 0 {
		state.PromptMessageID = 0
	}

	previousStep := state.Step

	if strings.HasPrefix(state.Step, "awaiting_rename_draft:") {
		draftID := strings.TrimPrefix(state.Step, "awaiting_rename_draft:")
		newName := strings.TrimSpace(text)
		if newName != "" {
			err := c.PostTemplateService.UpdateTemplateName(ctx, draftID, userID, newName)
			if err != nil {
				_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
					ChatID: telego.ChatID{ID: chatID},
					Text:   "❌ Erro ao renomear rascunho.",
				})
			} else {
				_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
					ChatID:    telego.ChatID{ID: chatID},
					Text:      fmt.Sprintf("✅ Rascunho renomeado com sucesso para <b>%s</b>!", newName),
					ParseMode: telego.ModeHTML,
				})
			}
		}
		state.Step = ""
		c.CacheService.SetPostBuilderState(ctx, userID, *state)
		return nil
	}

	switch state.Step {
	case "awaiting_title":
		state.Title = formattedText
		state.Step = ""
	case "awaiting_body":
		state.Body = formattedText
		state.Step = ""
	case "awaiting_footer":
		state.Footer = formattedText
		state.Step = ""
	case "awaiting_reactions":
		parts := strings.Split(text, ",")
		var finalReactions []string
		valid := true

		// Mapear entidades para facilitar a busca por posição
		entityMap := make(map[int]string)
		for _, e := range update.Message.Entities {
			if e.Type == "custom_emoji" {
				entityMap[e.Offset] = e.CustomEmojiID
			}
		}

		currentOffset := 0
		for _, p := range parts {
			trimmed := strings.TrimSpace(p)
			if trimmed == "" {
				currentOffset += len(p) + 1
				continue
			}

			// Verificar se nesta posição do texto original existe uma entidade de emoji customizado
			pos := strings.Index(text[currentOffset:], trimmed) + currentOffset
			if eid, ok := entityMap[pos]; ok {
				finalReactions = append(finalReactions, "eid:"+eid)
			} else if isEmoji(trimmed) {
				finalReactions = append(finalReactions, trimmed)
			} else {
				valid = false
				break
			}
			currentOffset += len(p) + 1
		}

		if !valid {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID:    update.Message.Chat.ChatID(),
				Text:      "❌ Apenas emojis (padrão ou customizados) são permitidos como reações. Tente novamente:",
				ParseMode: telego.ModeHTML,
				ReplyParameters: &telego.ReplyParameters{
					MessageID: update.Message.MessageID,
				},
			})
			return nil
		}

		state.Reactions = strings.Join(finalReactions, ",")
		state.Step = ""
	case "awaiting_template_name":
		name := strings.TrimSpace(text)
		if name == "" {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID:    update.Message.Chat.ChatID(),
				Text:      "❌ O nome do template não pode estar vazio. Envie um nome válido:",
				ParseMode: telego.ModeHTML,
				ReplyParameters: &telego.ReplyParameters{
					MessageID: update.Message.MessageID,
				},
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

		tpl, err := c.UserCaptionTemplateService.Create(ctx, userID, name, caption, state.Reactions)
		if err != nil {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID:    update.Message.Chat.ChatID(),
				Text:      fmt.Sprintf("❌ Erro ao salvar template: %s", err.Error()),
				ParseMode: telego.ModeHTML,
			})
			return nil
		}
		for i, btn := range state.Buttons {
			_, err = c.UserCaptionTemplateService.CreateButton(ctx, types.UserCaptionTemplateButtonInput{
				ButtonID:        fmt.Sprintf("btn_%d_%d", time.Now().UnixNano(), i),
				NameButton:      btn.Text,
				ButtonURL:       btn.URL,
				Style:           btn.Style,
				PositionX:       0,
				PositionY:       i,
				OwnerTemplateID: tpl.ID,
			})
		}

		sessionID := state.TemplateSessionID
		state.Step = ""
		state.TemplateSessionID = ""
		c.CacheService.SetPostBuilderState(ctx, userID, *state)

		var completionKB *telego.InlineKeyboardMarkup
		if sessionID != "" {
			completionKB = &telego.InlineKeyboardMarkup{
				InlineKeyboard: [][]telego.InlineKeyboardButton{
					{
						{Text: "🔙 Voltar ao Post", CallbackData: "pb-saved-menu:" + sessionID},
					},
				},
			}
		}

		_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
			ChatID:      update.Message.Chat.ChatID(),
			Text:        fmt.Sprintf("✅ Template <b>%s</b> salvo com sucesso!\n\nUse 📋 Templates no menu para carregá-lo depois.", tpl.Code),
			ParseMode:   telego.ModeHTML,
			ReplyMarkup: completionKB,
		})

		if sessionID == "" {
			showMenuTelego(ctx, chatID, userID, c, state)
		}
		return nil

	case "awaiting_button":
		lines := strings.Split(text, "\n")
		if len(lines) < 2 {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID:    update.Message.Chat.ChatID(),
				Text:      "❌ Formato inválido. Envie o <b>Nome</b> em uma linha e o <b>Link</b> na linha de baixo.",
				ParseMode: telego.ModeHTML,
				ReplyParameters: &telego.ReplyParameters{
					MessageID: update.Message.MessageID,
				},
			})
			return nil
		}
		rawName := lines[0]
		name := strings.TrimSpace(rawName)
		url := utils.NormalizeTelegramURL(lines[1])

		// Extrair CustomEmojiID do nome (primeira linha). Mantemos o emoji textual
		// como fallback para resultados inline, onde IconCustomEmojiID pode ser ignorado.
		var customEmojiID string
		firstLineLen := utf16CodeUnitLen(rawName)
		for _, entity := range update.Message.Entities {
			if entity.Type == "custom_emoji" && entity.Offset < firstLineLen {
				customEmojiID = entity.CustomEmojiID
				break
			}
		}

		if !utils.IsValidButtonURL(url) {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ URL inválida. Use https://, t.me/canal, @canal ou tg://. Tente novamente:",
				ReplyParameters: &telego.ReplyParameters{
					MessageID: update.Message.MessageID,
				},
			})
			return nil
		}

		state.Buttons = append(state.Buttons, cache.PostBuilderButton{Text: name, URL: url, CustomEmojiID: customEmojiID})
		state.Step = ""
	default:
		return nil
	}

	state.MenuMessageID = 0
	eventType := "postbuilder_field_updated"
	field := strings.TrimPrefix(previousStep, "awaiting_")
	metadata := map[string]any{"field": field}
	if update.Message != nil {
		metadata["message_id"] = update.Message.MessageID
	}
	if strings.TrimSpace(text) != "" {
		metadata["text_len"] = len(text)
	}
	if previousStep == "awaiting_button" {
		eventType = "postbuilder_button_added"
		metadata["buttons"] = len(state.Buttons)
	}
	recordPostBuilderEvent(ctx, c, eventType, services.ChannelEventStatusInfo, update.Message.From.ID, 0, "", metadata, nil)
	c.CacheService.SetPostBuilderState(ctx, update.Message.From.ID, *state)

	if state.Step == "awaiting_button" {
		showButtonManagerTelego(ctx, update.Message.Chat.ID, update.Message.From.ID, c, state)
	} else {
		showMenuTelego(ctx, update.Message.Chat.ID, update.Message.From.ID, c, state, update.Message.MessageID)
	}

	return nil
}
