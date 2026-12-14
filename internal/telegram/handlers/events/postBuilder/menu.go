package postbuilder

import (
	"fmt"
	"strings"

	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
)

func ShowMenuTelego(ctx *telegohandler.Context, chatID, userID int64, c Deps, state *cache.PostBuilderState, replyToMessageID ...int) {
	showMenuTelego(ctx, chatID, userID, c, state, replyToMessageID...)
}

func SendPreviewTelego(ctx *telegohandler.Context, chatID, userID int64, c Deps, state *cache.PostBuilderState) error {
	return sendFinalPostTelego(ctx, chatID, userID, c, state, false)
}

func showMenuTelego(ctx *telegohandler.Context, chatID, userID int64, c Deps, state *cache.PostBuilderState, replyToMessageID ...int) {
	var sb strings.Builder
	bot := ctx.Bot()

	isSticker := state.MediaType == "sticker"

	check := func(filled bool) string {
		if filled {
			return "✅"
		}
		return "❌"
	}

	sb.WriteString("🛠️ <b>Post Builder - Menu</b>\n\n")
	if isSticker {
		sb.WriteString("📝 <b>Texto:</b> não suportado para stickers\n")
	} else {
		sb.WriteString(fmt.Sprintf("📝 <b>Título:</b> %s\n", check(state.Title != "")))
		sb.WriteString(fmt.Sprintf("📄 <b>Corpo:</b> %s\n", check(state.Body != "")))
		sb.WriteString(fmt.Sprintf("👣 <b>Rodapé:</b> %s\n", check(state.Footer != "")))
	}
	sb.WriteString(fmt.Sprintf("🎭 <b>Reações:</b> %s\n", check(state.Reactions != "")))
	sb.WriteString(fmt.Sprintf("🔘 <b>Botões:</b> %s\n\n", check(len(state.Buttons) > 0)))
	sb.WriteString("Escolha o que deseja editar:")

	var kbRows [][]telego.InlineKeyboardButton
	if isSticker {
		kbRows = [][]telego.InlineKeyboardButton{
			{
				{Text: fmt.Sprintf("🎭 Reações %s", check(state.Reactions != "")), CallbackData: "pb-edit-reactions"},
			},
			{
				{Text: fmt.Sprintf("🔘 Botões %s", check(len(state.Buttons) > 0)), CallbackData: "pb-manage-buttons"},
				{Text: "📥 Importar Canal", CallbackData: "pb-import-channel"},
			},
			{
				{Text: "👁️ Preview", CallbackData: "pb-preview"},
			},
			{
				{Text: "✅ Salvar", CallbackData: "pb-save"},
				{Text: "❌ Cancelar", CallbackData: "pb-cancel", Style: "danger"},
			},
		}
	} else {
		kbRows = [][]telego.InlineKeyboardButton{
			{
				{Text: fmt.Sprintf("📝 Título %s", check(state.Title != "")), CallbackData: "pb-edit-title"},
				{Text: fmt.Sprintf("📄 Corpo %s", check(state.Body != "")), CallbackData: "pb-edit-body"},
			},
			{
				{Text: fmt.Sprintf("👣 Rodapé %s", check(state.Footer != "")), CallbackData: "pb-edit-footer"},
				{Text: fmt.Sprintf("🎭 Reações %s", check(state.Reactions != "")), CallbackData: "pb-edit-reactions"},
			},
			{
				{Text: fmt.Sprintf("🔘 Botões %s", check(len(state.Buttons) > 0)), CallbackData: "pb-manage-buttons"},
				{Text: "📥 Importar Canal", CallbackData: "pb-import-channel"},
			},
			{
				{Text: "📋 Templates", CallbackData: "pb-list-templates"},
				{Text: "💾 Salvar Rascunho", CallbackData: "pb-save-template:current"},
			},
			{
				{Text: "👁️ Preview", CallbackData: "pb-preview"},
				{Text: "✅ Salvar", CallbackData: "pb-save"},
			},
			{
				{Text: "❌ Cancelar", CallbackData: "pb-cancel", Style: "danger"},
			},
		}
	}

	kb := &telego.InlineKeyboardMarkup{InlineKeyboard: kbRows}

	if len(replyToMessageID) > 0 && replyToMessageID[0] != 0 {
		msg, _ := bot.SendMessage(ctx, &telego.SendMessageParams{
			ChatID:      telego.ChatID{ID: chatID},
			Text:        sb.String(),
			ParseMode:   telego.ModeHTML,
			ReplyMarkup: kb,
			ReplyParameters: &telego.ReplyParameters{
				MessageID: replyToMessageID[0],
			},
		})
		if msg != nil {
			state.MenuMessageID = msg.MessageID
			c.CacheService.SetPostBuilderState(ctx, userID, *state)
		}
		return
	}

	if state.MenuMessageID != 0 {
		_, err := bot.EditMessageText(ctx, &telego.EditMessageTextParams{
			ChatID:      telego.ChatID{ID: chatID},
			MessageID:   state.MenuMessageID,
			Text:        sb.String(),
			ParseMode:   telego.ModeHTML,
			ReplyMarkup: kb,
		})
		if err == nil {
			return
		}
	}

	msg, _ := bot.SendMessage(ctx, &telego.SendMessageParams{
		ChatID:      telego.ChatID{ID: chatID},
		Text:        sb.String(),
		ParseMode:   telego.ModeHTML,
		ReplyMarkup: kb,
	})

	if msg != nil {
		state.MenuMessageID = msg.MessageID
		c.CacheService.SetPostBuilderState(ctx, userID, *state)
	}
}

func showButtonManagerTelego(ctx *telegohandler.Context, chatID, userID int64, c Deps, state *cache.PostBuilderState) {
	var sb strings.Builder
	bot := ctx.Bot()

	sb.WriteString("🔘 <b>Gerenciamento de Botões</b>\n\n")
	if len(state.Buttons) == 0 {
		sb.WriteString("<i>Nenhum botão adicionado ainda.</i>")
	} else {
		sb.WriteString("Clique em um botão para <b>excluí-lo</b>:")
	}

	var rows [][]telego.InlineKeyboardButton

	for i, btn := range state.Buttons {
		rows = append(rows, []telego.InlineKeyboardButton{
			{Text: "❌ " + btn.Text, CallbackData: fmt.Sprintf("pb-del-button:%d", i)},
		})
	}

	rows = append(rows, []telego.InlineKeyboardButton{
		{Text: "➕ Adicionar Novo Botão", CallbackData: "pb-add-button"},
	})
	rows = append(rows, []telego.InlineKeyboardButton{
		{Text: "🔙 Voltar ao Menu", CallbackData: "pb-start"},
	})

	kb := &telego.InlineKeyboardMarkup{InlineKeyboard: rows}

	if state.MenuMessageID != 0 {
		_, err := bot.EditMessageText(ctx, &telego.EditMessageTextParams{
			ChatID:      telego.ChatID{ID: chatID},
			MessageID:   state.MenuMessageID,
			Text:        sb.String(),
			ParseMode:   telego.ModeHTML,
			ReplyMarkup: kb,
		})
		if err == nil {
			return
		}
	}

	msg, _ := bot.SendMessage(ctx, &telego.SendMessageParams{
		ChatID:      telego.ChatID{ID: chatID},
		Text:        sb.String(),
		ParseMode:   telego.ModeHTML,
		ReplyMarkup: kb,
	})

	if msg != nil {
		state.MenuMessageID = msg.MessageID
		c.CacheService.SetPostBuilderState(ctx, userID, *state)
	}
}

func showSavedPostMenu(ctx *telegohandler.Context, chatID, userID int64, messageID int, sessionID string, c Deps) {
	bot := ctx.Bot()
	state, err := c.CacheService.GetPostBuilderSession(ctx, sessionID)
	if err != nil || state == nil {
		if messageID != 0 {
			_, _ = bot.EditMessageText(ctx, &telego.EditMessageTextParams{
				ChatID:    telego.ChatID{ID: chatID},
				MessageID: messageID,
				Text:      "❌ Sessão da postagem expirada ou não encontrada.",
			})
		} else {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: telego.ChatID{ID: chatID},
				Text:   "❌ Sessão da postagem expirada ou não encontrada.",
			})
		}
		return
	}

	botInfo, _ := bot.GetMe(ctx)
	query := "pb " + sessionID
	kb := &telego.InlineKeyboardMarkup{
		InlineKeyboard: [][]telego.InlineKeyboardButton{
			{
				{Text: "🚀 Compartilhar", SwitchInlineQuery: &query},
			},
			{
				{Text: "📢 Enviar para Canais", CallbackData: "pb-send-to-channels:" + sessionID},
			},
			{
				{Text: "📅 Agendar Envio", CallbackData: "pb-schedule:" + sessionID},
			},
			{
				{Text: "💾 Salvar como Template", CallbackData: "pb-save-template:" + sessionID},
			},
			{
				{Text: "❌ Cancelar", CallbackData: "pb-cancel", Style: "danger"},
			},
		},
	}

	text := fmt.Sprintf("✅ <b>Postagem salva com sucesso!</b>\n\nUtilize o modo inline para enviar:\n<code>@%s pb %s</code>", botInfo.Username, sessionID)

	if messageID != 0 {
		_, _ = bot.EditMessageText(ctx, &telego.EditMessageTextParams{
			ChatID:      telego.ChatID{ID: chatID},
			MessageID:   messageID,
			Text:        text,
			ParseMode:   telego.ModeHTML,
			ReplyMarkup: kb,
		})
	} else {
		_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
			ChatID:      telego.ChatID{ID: chatID},
			Text:        text,
			ParseMode:   telego.ModeHTML,
			ReplyMarkup: kb,
		})
	}
}
