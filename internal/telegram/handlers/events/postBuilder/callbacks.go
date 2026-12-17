package postbuilder

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/core/services"
	channelpost "github.com/leirbagxis/FreddyBot/internal/telegram/events/channelPost"
	"github.com/leirbagxis/FreddyBot/internal/utils"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
)

func CallbackHandlerTelego(c Deps) telegohandler.Handler {
	return func(ctx *telegohandler.Context, update telego.Update) error {
		if update.CallbackQuery == nil || update.CallbackQuery.Message == nil {
			return nil
		}

		userID := update.CallbackQuery.From.ID
		chatID := update.CallbackQuery.Message.GetChat().ID
		data := update.CallbackQuery.Data
		bot := ctx.Bot()

		user, err := c.UserService.GetUserByID(ctx, userID)
		if err == nil && user != nil && user.IsBlacklisted {
			_ = bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
				CallbackQueryID: update.CallbackQuery.ID,
				Text:            "❌ Você está na blacklist.",
				ShowAlert:       true,
			})
			return nil
		}

		state, _ := c.CacheService.GetPostBuilderState(ctx, userID)
		if state == nil &&
			data != "pb-cancel" &&
			!strings.HasPrefix(data, "pb-saved-menu:") &&
			!strings.HasPrefix(data, "pb-send-") &&
			!strings.HasPrefix(data, "pb-schedule:") &&
			!strings.HasPrefix(data, "pb-sch:") &&
			!strings.HasPrefix(data, "pb-sch-type:") &&
			!strings.HasPrefix(data, "pb-sch-confirm:") &&
			!strings.HasPrefix(data, "pb-sch-edit:") &&
			!strings.HasPrefix(data, "pb-save-template:") &&
			!strings.HasPrefix(data, "pb-load-template:") &&
			!strings.HasPrefix(data, "pb-del-template:") {
			_ = bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
				CallbackQueryID: update.CallbackQuery.ID,
				Text:            "Sessão expirada ou não encontrada.",
			})
			return nil
		}

		if strings.HasPrefix(data, "pb-saved-menu:") {
			_ = bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
				CallbackQueryID: update.CallbackQuery.ID,
			})
			sessionID := strings.TrimPrefix(data, "pb-saved-menu:")
			_ = c.CacheService.DeleteScheduleState(ctx, userID)
			messageID := update.CallbackQuery.Message.GetMessageID()
			showSavedPostMenu(ctx, chatID, userID, messageID, sessionID, c)
			return nil
		}

		if strings.HasPrefix(data, "pb-import-apply:") {
			channelIDStr := strings.TrimPrefix(data, "pb-import-apply:")
			channelID, _ := strconv.ParseInt(channelIDStr, 10, 64)

			if !userOwnsChannel(ctx, userID, channelID, c) {
				_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
					ChatID: telego.ChatID{ID: chatID},
					Text:   "❌ Este canal não pertence a você.",
				})
				return nil
			}
			channel, err := c.ChannelService.GetChannelWithRelations(ctx, channelID)
			if err != nil {
				_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
					ChatID: telego.ChatID{ID: chatID},
					Text:   "❌ Erro ao obter dados do canal.",
				})
				return nil
			}

			if channel.DefaultCaption != nil {
				state.Body = channelpost.DetectParseMode(channel.DefaultCaption.Caption)
			}
			state.Reactions = channel.Reactions

			state.Buttons = make([]cache.PostBuilderButton, 0)
			for _, btn := range channel.Buttons {
				state.Buttons = append(state.Buttons, cache.PostBuilderButton{
					Text: btn.NameButton,
					URL:  btn.ButtonURL,
				})
			}

			c.CacheService.SetPostBuilderState(ctx, userID, *state)
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID:    telego.ChatID{ID: chatID},
				Text:      fmt.Sprintf("✅ Dados importados do canal <b>%s</b>!", channel.Title),
				ParseMode: telego.ModeHTML,
			})
			showMenuTelego(ctx, chatID, userID, c, state)
			return nil
		}

		if strings.HasPrefix(data, "pb-del-button:") {
			indexStr := strings.TrimPrefix(data, "pb-del-button:")
			index, _ := strconv.Atoi(indexStr)

			if index >= 0 && index < len(state.Buttons) {
				removed := state.Buttons[index]
				state.Buttons = append(state.Buttons[:index], state.Buttons[index+1:]...)
				recordPostBuilderEvent(ctx, c, "postbuilder_button_deleted", services.ChannelEventStatusInfo, userID, 0, "", map[string]any{"button_text": removed.Text, "remaining_buttons": len(state.Buttons)}, nil)
				c.CacheService.SetPostBuilderState(ctx, userID, *state)
			}
			showButtonManagerTelego(ctx, chatID, userID, c, state)
			return nil
		}

		if strings.HasPrefix(data, "pb-save-template:") {
			sessionID := strings.TrimPrefix(data, "pb-save-template:")
			var sessionState *cache.PostBuilderState

			if sessionID != "" && sessionID != "current" {
				sessionState, _ = c.CacheService.GetPostBuilderSession(ctx, sessionID)
			}
			if sessionState == nil {
				sessionState, _ = c.CacheService.GetPostBuilderState(ctx, userID)
			}
			if sessionState == nil {
				sessionState = state
			}
			if sessionState == nil {
				_ = bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
					CallbackQueryID: update.CallbackQuery.ID,
					Text:            "❌ Nenhuma postagem ativa para salvar como rascunho.",
					ShowAlert:       true,
				})
				return nil
			}

			draftName := sessionState.Title
			if draftName == "" {
				draftName = fmt.Sprintf("Rascunho - %s", time.Now().In(utils.BrazilTZ()).Format("02/01 às 15:04"))
			}

			sessionBytes, _ := json.Marshal(sessionState)
			_, err := c.PostTemplateService.SaveTemplate(ctx, userID, draftName, string(sessionBytes))
			if err != nil {
				_ = bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
					CallbackQueryID: update.CallbackQuery.ID,
					Text:            "❌ Erro ao salvar rascunho no banco de dados.",
					ShowAlert:       true,
				})
				return nil
			}

			_ = bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
				CallbackQueryID: update.CallbackQuery.ID,
				Text:            fmt.Sprintf("💾 Rascunho '%s' salvo com sucesso na sua biblioteca!", draftName),
				ShowAlert:       true,
			})
			return nil
		}

		if strings.HasPrefix(data, "pb-load-template:") {
			templateID := strings.TrimPrefix(data, "pb-load-template:")
			tpl, err := c.UserCaptionTemplateService.GetByID(ctx, templateID)
			if err != nil || tpl == nil {
				_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
					ChatID: telego.ChatID{ID: chatID},
					Text:   "❌ Template não encontrado.",
				})
				return nil
			}
			if tpl.UserID != userID {
				_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
					ChatID: telego.ChatID{ID: chatID},
					Text:   "❌ Este template não pertence a você.",
				})
				return nil
			}

			state.Title = ""
			state.Body = tpl.Caption
			state.Footer = ""
			state.Reactions = tpl.Reactions

			state.Buttons = []cache.PostBuilderButton{}
			for _, btn := range tpl.Buttons {
				state.Buttons = append(state.Buttons, cache.PostBuilderButton{
					Text:  btn.NameButton,
					URL:   btn.ButtonURL,
					Style: btn.Style,
				})
			}

			c.CacheService.SetPostBuilderState(ctx, userID, *state)

			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID:    telego.ChatID{ID: chatID},
				Text:      fmt.Sprintf("✅ Template <b>%s</b> carregado! Envie uma nova mídia para começar.", tpl.Code),
				ParseMode: telego.ModeHTML,
			})
			showMenuTelego(ctx, chatID, userID, c, state)
			return nil
		}

		if strings.HasPrefix(data, "pb-del-template:") {
			templateID := strings.TrimPrefix(data, "pb-del-template:")
			if err := c.UserCaptionTemplateService.Delete(ctx, templateID, userID); err != nil {
				_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
					ChatID: telego.ChatID{ID: chatID},
					Text:   fmt.Sprintf("❌ Erro ao excluir template: %s", err.Error()),
				})
				return nil
			}
			recordPostBuilderEvent(ctx, c, "template_deleted", services.ChannelEventStatusInfo, userID, 0, templateID, map[string]any{"action": "delete_template"}, nil)
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID:    telego.ChatID{ID: chatID},
				Text:      "✅ Template excluído com sucesso!",
				ParseMode: telego.ModeHTML,
			})
			showMenuTelego(ctx, chatID, userID, c, state)
			return nil
		}

		if strings.HasPrefix(data, "pb-send-to-channels:") {
			sessionID := strings.TrimPrefix(data, "pb-send-to-channels:")
			messageID := update.CallbackQuery.Message.GetMessageID()
			handleSendToChannelsTelego(ctx, chatID, userID, messageID, sessionID, update.CallbackQuery.ID, c)
			return nil
		}

		if strings.HasPrefix(data, "pb-send-apply:") {
			parts := strings.Split(strings.TrimPrefix(data, "pb-send-apply:"), ":")
			if len(parts) == 2 {
				channelID, _ := strconv.ParseInt(parts[0], 10, 64)
				sessionID := parts[1]
				handleSendApplyTelego(ctx, chatID, userID, channelID, sessionID, c)
			}
			return nil
		}

		if strings.HasPrefix(data, "pb-sch:") {
			// pb-sch:<sessionID>:<channelID>  OR  pb-sch:<sessionID>
			payload := strings.TrimPrefix(data, "pb-sch:")
			parts := strings.Split(payload, ":")
			sessionID := parts[0]
			messageID := update.CallbackQuery.Message.GetMessageID()

			if len(parts) == 2 {
				// Channel selected → show schedule type options
				channelID := parts[1]
				handleScheduleTypeSelection(ctx, chatID, userID, messageID, sessionID, channelID, c)
			}
			return nil
		}

		if strings.HasPrefix(data, "pb-sch-type:") {
			// pb-sch-type:<sessionID>:<channelID>:<type>
			payload := strings.TrimPrefix(data, "pb-sch-type:")
			parts := strings.Split(payload, ":")
			if len(parts) == 3 {
				sessionID := parts[0]
				channelID := parts[1]
				scheduleType := parts[2]
				messageID := update.CallbackQuery.Message.GetMessageID()
				handleScheduleTypeAction(ctx, chatID, userID, messageID, sessionID, channelID, scheduleType, c)
			}
			return nil
		}

		if strings.HasPrefix(data, "pb-sch-confirm:") {
			// pb-sch-confirm:<scheduleID>:<channelID>:<sessionID>
			payload := strings.TrimPrefix(data, "pb-sch-confirm:")
			parts := strings.Split(payload, ":")
			if len(parts) == 3 {
				scheduleID := parts[0]
				channelID, _ := strconv.ParseInt(parts[1], 10, 64)
				sessionID := parts[2]
				messageID := update.CallbackQuery.Message.GetMessageID()
				handleScheduleConfirm(ctx, chatID, userID, messageID, scheduleID, channelID, sessionID, c)
			}
			return nil
		}

		if strings.HasPrefix(data, "pb-sch-edit:") {
			// pb-sch-edit:<scheduleID>:<channelID>:<sessionID>
			payload := strings.TrimPrefix(data, "pb-sch-edit:")
			parts := strings.Split(payload, ":")
			if len(parts) == 3 {
				scheduleID := parts[0]
				channelID, _ := strconv.ParseInt(parts[1], 10, 64)
				sessionID := parts[2]
				messageID := update.CallbackQuery.Message.GetMessageID()
				handleScheduleTypeSelection(ctx, chatID, userID, messageID, sessionID, fmt.Sprintf("%d", channelID), c)
				_ = scheduleID
			}
			return nil
		}

		if strings.HasPrefix(data, "pb-sch-autodel:") {
			payload := strings.TrimPrefix(data, "pb-sch-autodel:")
			parts := strings.Split(payload, ":")
			if len(parts) >= 2 {
				scheduleID := parts[0]
				sessionID := parts[1]
				schedule, err := c.SchedulerService.GetScheduleByID(ctx, scheduleID)
				if err == nil && schedule != nil && schedule.OwnerID == userID {
					newMin := 0
					switch schedule.AutoDeleteMin {
					case 0:
						newMin = 60
					case 60:
						newMin = 360
					case 360:
						newMin = 720
					case 720:
						newMin = 1440
					case 1440:
						newMin = 2880
					default:
						newMin = 0
					}
					_ = c.SchedulerService.UpdateScheduleAutoDelete(ctx, scheduleID, userID, newMin)
					_ = bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
						CallbackQueryID: update.CallbackQuery.ID,
						Text:            "⏱️ Auto-destruição atualizada com sucesso!",
					})
					messageID := update.CallbackQuery.Message.GetMessageID()
					handleScheduleConfirm(ctx, chatID, userID, messageID, scheduleID, schedule.ChannelID, sessionID, c)
					return nil
				}
			}
			return nil
		}

		if strings.HasPrefix(data, "pb-schedule:") {
			sessionID := strings.TrimPrefix(data, "pb-schedule:")
			messageID := update.CallbackQuery.Message.GetMessageID()
			handleSchedulePost(ctx, chatID, userID, messageID, sessionID, update.CallbackQuery.ID, c)
			return nil
		}

		switch data {
		case "pb-start":
			_ = bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
				CallbackQueryID: update.CallbackQuery.ID,
			})
			if update.CallbackQuery != nil && update.CallbackQuery.Message != nil {
				state.MenuMessageID = update.CallbackQuery.Message.GetMessageID()
				c.CacheService.SetPostBuilderState(ctx, userID, *state)
			}
			showMenuTelego(ctx, chatID, userID, c, state)
		case "pb-manage-buttons":
			showButtonManagerTelego(ctx, chatID, userID, c, state)
		case "pb-import-channel":
			channels, err := c.ChannelService.GetUserChannels(ctx, userID)
			if err != nil || len(channels) == 0 {
				_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
					ChatID:    telego.ChatID{ID: chatID},
					Text:      "❌ Você não possui canais cadastrados ou ocorreu um erro.",
					ParseMode: telego.ModeHTML,
				})
				return nil
			}

			var rows [][]telego.InlineKeyboardButton
			for _, ch := range channels {
				rows = append(rows, []telego.InlineKeyboardButton{
					{Text: "📣 " + ch.Title, CallbackData: fmt.Sprintf("pb-import-apply:%d", ch.ID)},
				})
			}
			rows = append(rows, []telego.InlineKeyboardButton{
				{Text: "🔙 Voltar", CallbackData: "pb-start"},
			})

			kb := &telego.InlineKeyboardMarkup{InlineKeyboard: rows}
			text := "📥 <b>Importar de Canal</b>\n\nEscolha o canal de onde deseja copiar a legenda padrão, reações e botões:"

			if state.MenuMessageID != 0 {
				_, err := bot.EditMessageText(ctx, &telego.EditMessageTextParams{
					ChatID:      telego.ChatID{ID: chatID},
					MessageID:   state.MenuMessageID,
					Text:        text,
					ParseMode:   telego.ModeHTML,
					ReplyMarkup: kb,
				})
				if err == nil {
					return nil
				}
			}

			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID:      telego.ChatID{ID: chatID},
				Text:        text,
				ParseMode:   telego.ModeHTML,
				ReplyMarkup: kb,
			})
		case "pb-edit-title":
			state.Step = "awaiting_title"
			messageID := update.CallbackQuery.Message.GetMessageID()
			_, _ = bot.EditMessageText(ctx, &telego.EditMessageTextParams{
				ChatID:      telego.ChatID{ID: chatID},
				MessageID:   messageID,
				Text:        "📝 Envie o <b>Título</b> da postagem (suporta formatação):",
				ParseMode:   telego.ModeHTML,
				ReplyMarkup: promptBackKB(),
			})
			state.PromptMessageID = messageID
			c.CacheService.SetPostBuilderState(ctx, userID, *state)
		case "pb-edit-body":
			state.Step = "awaiting_body"
			messageID := update.CallbackQuery.Message.GetMessageID()
			_, _ = bot.EditMessageText(ctx, &telego.EditMessageTextParams{
				ChatID:      telego.ChatID{ID: chatID},
				MessageID:   messageID,
				Text:        "📄 Envie o <b>Corpo</b> da postagem (suporta formatação):",
				ParseMode:   telego.ModeHTML,
				ReplyMarkup: promptBackKB(),
			})
			state.PromptMessageID = messageID
			c.CacheService.SetPostBuilderState(ctx, userID, *state)
		case "pb-edit-footer":
			state.Step = "awaiting_footer"
			messageID := update.CallbackQuery.Message.GetMessageID()
			_, _ = bot.EditMessageText(ctx, &telego.EditMessageTextParams{
				ChatID:      telego.ChatID{ID: chatID},
				MessageID:   messageID,
				Text:        "👣 Envie o <b>Rodapé</b> da postagem (suporta formatação):",
				ParseMode:   telego.ModeHTML,
				ReplyMarkup: promptBackKB(),
			})
			state.PromptMessageID = messageID
			c.CacheService.SetPostBuilderState(ctx, userID, *state)
		case "pb-edit-reactions":
			state.Step = "awaiting_reactions"
			messageID := update.CallbackQuery.Message.GetMessageID()
			_, _ = bot.EditMessageText(ctx, &telego.EditMessageTextParams{
				ChatID:      telego.ChatID{ID: chatID},
				MessageID:   messageID,
				Text:        "🎭 Envie as <b>Reações</b> separadas por vírgula (ex: 👍,👎,❤️):",
				ParseMode:   telego.ModeHTML,
				ReplyMarkup: promptBackKB(),
			})
			state.PromptMessageID = messageID
			c.CacheService.SetPostBuilderState(ctx, userID, *state)
		case "pb-add-button":
			state.Step = "awaiting_button"
			messageID := update.CallbackQuery.Message.GetMessageID()
			_, _ = bot.EditMessageText(ctx, &telego.EditMessageTextParams{
				ChatID:      telego.ChatID{ID: chatID},
				MessageID:   messageID,
				Text:        "🔘 Envie os dados do botão no formato:\n\n<code>Nome do Botão\nhttps://link.com</code>",
				ParseMode:   telego.ModeHTML,
				ReplyMarkup: promptBackKB(),
			})
			state.PromptMessageID = messageID
			c.CacheService.SetPostBuilderState(ctx, userID, *state)
		case "pb-autodelete":
			switch state.AutoDeleteMin {
			case 0:
				state.AutoDeleteMin = 60
			case 60:
				state.AutoDeleteMin = 360
			case 360:
				state.AutoDeleteMin = 720
			case 720:
				state.AutoDeleteMin = 1440
			case 1440:
				state.AutoDeleteMin = 2880
			default:
				state.AutoDeleteMin = 0
			}
			c.CacheService.SetPostBuilderState(ctx, userID, *state)
			showMenuTelego(ctx, chatID, userID, c, state)
		case "pb-preview":
			err := sendFinalPostTelego(ctx, chatID, userID, c, state, false)
			status := services.ChannelEventStatusSuccess
			if err != nil {
				status = services.ChannelEventStatusError
			}
			recordPostBuilderEvent(ctx, c, "postbuilder_preview_sent", status, userID, 0, "", map[string]any{"media_type": state.MediaType, "buttons": len(state.Buttons)}, err)
			// Reset MenuMessageID so showMenuTelego sends a NEW message below the preview
			state.MenuMessageID = 0
			c.CacheService.SetPostBuilderState(ctx, userID, *state)
			showMenuTelego(ctx, chatID, userID, c, state)
		case "pb-save":
			state.OwnerID = userID
			id, err := c.CacheService.SavePostBuilderSession(ctx, *state)
			if err != nil {
				logger.ErrorCtx(ctx.Context(), "BOT", "PostBuilder: Error saving session: %v", err)
				recordPostBuilderEvent(ctx, c, "postbuilder_failed", services.ChannelEventStatusError, userID, 0, "", map[string]any{"action": "save"}, err)
				_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
					ChatID: telego.ChatID{ID: chatID},
					Text:   "❌ Erro ao salvar postagem.",
				})
				return nil
			}
			botInfo, _ := bot.GetMe(ctx)

			query := "pb " + id
			kb := &telego.InlineKeyboardMarkup{
				InlineKeyboard: [][]telego.InlineKeyboardButton{
					{
						{Text: "🚀 Compartilhar", SwitchInlineQuery: &query},
					},
					{
						{Text: "📢 Enviar para Canais", CallbackData: "pb-send-to-channels:" + id},
					},
					{
						{Text: "📅 Agendar Envio", CallbackData: "pb-schedule:" + id},
					},
					{
						{Text: "💾 Salvar como Template", CallbackData: "pb-save-template:" + id},
					},
					{
						{Text: "❌ Cancelar", CallbackData: "pb-cancel", Style: "danger"},
					},
				},
			}

			recordPostBuilderEvent(ctx, c, "postbuilder_saved", services.ChannelEventStatusSuccess, userID, 0, id, map[string]any{"media_type": state.MediaType, "buttons": len(state.Buttons), "has_reactions": state.Reactions != ""}, nil)
			messageID := update.CallbackQuery.Message.GetMessageID()
			_, _ = bot.EditMessageText(ctx, &telego.EditMessageTextParams{
				ChatID:      telego.ChatID{ID: chatID},
				MessageID:   messageID,
				Text:        fmt.Sprintf("✅ <b>Postagem salva com sucesso!</b>\n\nUtilize o modo inline para enviar:\n<code>@%s pb %s</code>", botInfo.Username, id),
				ParseMode:   telego.ModeHTML,
				ReplyMarkup: kb,
			})
			c.CacheService.DeletePostBuilderState(ctx, userID)
		case "pb-list-templates":
			templates, err := c.UserCaptionTemplateService.List(ctx, userID)
			if err != nil || len(templates) == 0 {
				text := "📋 <b>Meus Templates</b>\n\nVocê não possui templates salvos ainda.\n\n💡 Salve um post como template no menu do Post Builder."
				if state.MenuMessageID != 0 {
					_, _ = bot.EditMessageText(ctx, &telego.EditMessageTextParams{
						ChatID:      telego.ChatID{ID: chatID},
						MessageID:   state.MenuMessageID,
						Text:        text,
						ParseMode:   telego.ModeHTML,
						ReplyMarkup: &telego.InlineKeyboardMarkup{InlineKeyboard: [][]telego.InlineKeyboardButton{{{Text: "🔙 Voltar ao Menu", CallbackData: "pb-start"}}}},
					})
				} else {
					_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
						ChatID:    telego.ChatID{ID: chatID},
						Text:      text,
						ParseMode: telego.ModeHTML,
					})
				}
				return nil
			}

			var rows [][]telego.InlineKeyboardButton
			for _, t := range templates {
				label := t.Code
				if len(label) > 30 {
					label = label[:27] + "..."
				}
				rows = append(rows, []telego.InlineKeyboardButton{
					{Text: "📄 " + label, CallbackData: "pb-load-template:" + t.ID},
				})
			}
			rows = append(rows, []telego.InlineKeyboardButton{
				{Text: "🗑 Gerenciar Templates", CallbackData: "pb-manage-templates"},
			})
			rows = append(rows, []telego.InlineKeyboardButton{
				{Text: "🔙 Voltar ao Menu", CallbackData: "pb-start"},
			})

			text := fmt.Sprintf("📋 <b>Meus Templates</b>\n\n%d template(s) salvo(s). Selecione um para carregar:", len(templates))
			if state.MenuMessageID != 0 {
				_, _ = bot.EditMessageText(ctx, &telego.EditMessageTextParams{
					ChatID:      telego.ChatID{ID: chatID},
					MessageID:   state.MenuMessageID,
					Text:        text,
					ParseMode:   telego.ModeHTML,
					ReplyMarkup: &telego.InlineKeyboardMarkup{InlineKeyboard: rows},
				})
			} else {
				msg, _ := bot.SendMessage(ctx, &telego.SendMessageParams{
					ChatID:      telego.ChatID{ID: chatID},
					Text:        text,
					ParseMode:   telego.ModeHTML,
					ReplyMarkup: &telego.InlineKeyboardMarkup{InlineKeyboard: rows},
				})
				if msg != nil {
					state.MenuMessageID = msg.MessageID
					c.CacheService.SetPostBuilderState(ctx, userID, *state)
				}
			}

		case "pb-manage-templates":
			templates, err := c.UserCaptionTemplateService.List(ctx, userID)
			if err != nil || len(templates) == 0 {
				_ = bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
					CallbackQueryID: update.CallbackQuery.ID,
					Text:            "Nenhum template para gerenciar.",
				})
				return nil
			}

			var rows [][]telego.InlineKeyboardButton
			for _, t := range templates {
				label := t.Code
				if len(label) > 25 {
					label = label[:22] + "..."
				}
				rows = append(rows, []telego.InlineKeyboardButton{
					{Text: "❌ " + label, CallbackData: "pb-del-template:" + t.ID},
				})
			}
			rows = append(rows, []telego.InlineKeyboardButton{
				{Text: "🔙 Voltar", CallbackData: "pb-list-templates"},
			})

			text := "🗑 <b>Gerenciar Templates</b>\n\nClique em um template para excluí-lo:"
			if state.MenuMessageID != 0 {
				_, _ = bot.EditMessageText(ctx, &telego.EditMessageTextParams{
					ChatID:      telego.ChatID{ID: chatID},
					MessageID:   state.MenuMessageID,
					Text:        text,
					ParseMode:   telego.ModeHTML,
					ReplyMarkup: &telego.InlineKeyboardMarkup{InlineKeyboard: rows},
				})
			}

		case "pb-cancel":
			c.CacheService.DeletePostBuilderState(ctx, userID)
			if update.CallbackQuery != nil && update.CallbackQuery.Message != nil {
				messageID := update.CallbackQuery.Message.GetMessageID()
				_, _ = bot.EditMessageText(ctx, &telego.EditMessageTextParams{
					ChatID:    telego.ChatID{ID: chatID},
					MessageID: messageID,
					Text:      "❌ Post Builder cancelado.",
				})
			} else {
				_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
					ChatID: telego.ChatID{ID: chatID},
					Text:   "❌ Post Builder cancelado.",
				})
			}
		}

		return nil
	}
}
