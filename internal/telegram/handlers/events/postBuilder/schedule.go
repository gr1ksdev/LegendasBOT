package postbuilder

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/core/services"
	"github.com/leirbagxis/FreddyBot/internal/utils"
	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
)

func handleSchedulePost(ctx *telegohandler.Context, chatID, userID int64, messageID int, sessionID, callbackQueryID string, c Deps) {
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
			Text:            "⚠️ Você não possui nenhum canal cadastrado para usar esta funcionalidade!",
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
			Text:        "⚠️ <b>Nenhum Canal Cadastrado</b>\n\nVocê precisa cadastrar pelo menos um canal no bot para agendar postagens.",
			ParseMode:   telego.ModeHTML,
			ReplyMarkup: backKB,
		})
		return
	}

	_ = bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
		CallbackQueryID: callbackQueryID,
	})

	var buttons [][]telego.InlineKeyboardButton
	for _, ch := range channels {
		buttons = append(buttons, []telego.InlineKeyboardButton{
			{Text: ch.Title, CallbackData: "pb-sch:" + sessionID + ":" + fmt.Sprintf("%d", ch.ID)},
		})
	}
	buttons = append(buttons, []telego.InlineKeyboardButton{
		{Text: "🔙 Voltar ao Post", CallbackData: "pb-saved-menu:" + sessionID},
	})

	_, _ = bot.EditMessageText(ctx, &telego.EditMessageTextParams{
		ChatID:      telego.ChatID{ID: chatID},
		MessageID:   messageID,
		Text:        "📅 <b>Agendar Envio</b>\n\nSelecione o canal de destino:",
		ParseMode:   telego.ModeHTML,
		ReplyMarkup: &telego.InlineKeyboardMarkup{InlineKeyboard: buttons},
	})
}

func handleScheduleTypeSelection(ctx *telegohandler.Context, chatID, userID int64, messageID int, sessionID, channelID string, c Deps) {
	bot := ctx.Bot()

	buttons := [][]telego.InlineKeyboardButton{
		{
			{Text: "📌 Agendar uma vez", CallbackData: "pb-sch-type:" + sessionID + ":" + channelID + ":once"},
		},
		{
			{Text: "🔄 Recorrente (diário)", CallbackData: "pb-sch-type:" + sessionID + ":" + channelID + ":daily"},
		},
		{
			{Text: "📅 Recorrente (semanal)", CallbackData: "pb-sch-type:" + sessionID + ":" + channelID + ":weekly"},
		},
		{
			{Text: "⏱️ Intervalo fixo", CallbackData: "pb-sch-type:" + sessionID + ":" + channelID + ":interval"},
		},
		{
			{Text: "📋 Fila de envio", CallbackData: "pb-sch-type:" + sessionID + ":" + channelID + ":queue"},
		},
		{
			{Text: "🔙 Voltar ao Canal", CallbackData: "pb-schedule:" + sessionID},
			{Text: "🔙 Voltar ao Post", CallbackData: "pb-saved-menu:" + sessionID},
		},
	}

	_, _ = bot.EditMessageText(ctx, &telego.EditMessageTextParams{
		ChatID:      telego.ChatID{ID: chatID},
		MessageID:   messageID,
		Text:        "📅 <b>Tipo de Agendamento</b>\n\nEscolha como deseja agendar:",
		ParseMode:   telego.ModeHTML,
		ReplyMarkup: &telego.InlineKeyboardMarkup{InlineKeyboard: buttons},
	})
}

func handleScheduleTypeAction(ctx *telegohandler.Context, chatID, userID int64, messageID int, sessionID, channelID, scheduleType string, c Deps) {
	bot := ctx.Bot()

	scheduleState := cache.ScheduleState{
		SessionID:    sessionID,
		ChannelID:    channelID,
		ScheduleType: scheduleType,
	}
	_ = c.CacheService.SetScheduleState(ctx, userID, scheduleState)

	var prompt string
	switch scheduleType {
	case "once":
		prompt = "📅 <b>Agendar uma vez</b>\n\nEnvie a data e hora no formato:\n<code>DD/MM/AAAA HH:MM</code>\n\nExemplo: <code>25/07/2026 14:30</code>"
	case "daily":
		prompt = "🔄 <b>Recorrência Diária</b>\n\nEnvie o horário diário no formato:\n<code>HH:MM</code>\n\nExemplo: <code>14:30</code>"
	case "weekly":
		prompt = "📅 <b>Recorrência Semanal</b>\n\nEnvie o horário e dias da semana:\n<code>HH:MM</code>\n<code>1,3,5</code> (seg,qua,sex)"
	case "interval":
		prompt = "⏱️ <b>Intervalo Fixo</b>\n\nEnvie o intervalo em minutos e, opcionalmente, a janela de horário:\n\n<b>Linha 1:</b> intervalo em minutos\n<b>Linha 2:</b> horário início-fim (opcional)\n\nExemplos:\n<code>30</code>\n→ A cada 30 minutos, 24h/dia\n\n<code>60\n08:00-22:00</code>\n→ A cada 1 hora, das 08:00 às 22:00"
	case "queue":
		prompt = "📋 <b>Fila de Envio</b>\n\nOs posts da fila saem um por dia, na ordem das posições, neste horário.\n\nEnvie a posição na fila (número inteiro):\n<code>1</code> = próximo\n<code>2</code> = depois do próximo"
	default:
		return
	}

	buttons := [][]telego.InlineKeyboardButton{
		{
			{Text: "🔙 Voltar", CallbackData: "pb-sch:" + sessionID + ":" + channelID},
			{Text: "🔙 Voltar ao Post", CallbackData: "pb-saved-menu:" + sessionID},
		},
	}

	_, _ = bot.EditMessageText(ctx, &telego.EditMessageTextParams{
		ChatID:      telego.ChatID{ID: chatID},
		MessageID:   messageID,
		Text:        prompt,
		ParseMode:   telego.ModeHTML,
		ReplyMarkup: &telego.InlineKeyboardMarkup{InlineKeyboard: buttons},
	})
}

func handleScheduleConfirm(ctx *telegohandler.Context, chatID, userID int64, messageID int, scheduleID string, channelID int64, sessionID string, c Deps) {
	bot := ctx.Bot()

	schedule, err := c.SchedulerService.GetScheduleByID(ctx, scheduleID)
	if err != nil || schedule == nil {
		_, _ = bot.EditMessageText(ctx, &telego.EditMessageTextParams{
			ChatID:    telego.ChatID{ID: chatID},
			MessageID: messageID,
			Text:      "❌ Agendamento não encontrado.",
		})
		return
	}

	_ = channelID

	autoDelStr := "Desativada"
	if schedule.AutoDeleteMin > 0 {
		if schedule.AutoDeleteMin%60 == 0 {
			autoDelStr = fmt.Sprintf("%dh pós-envio ⏱️", schedule.AutoDeleteMin/60)
		} else {
			autoDelStr = fmt.Sprintf("%dmin pós-envio ⏱️", schedule.AutoDeleteMin)
		}
	}

	text := fmt.Sprintf(
		"✅ <b>Agendamento Criado com Sucesso!</b>\n\n"+
			"📢 <b>Canal:</b> %s\n"+
			"🗓️ <b>Próximo Envio:</b> %s (BRT)\n"+
			"⏱️ <b>Auto-Destruição:</b> %s\n\n"+
			"<i>Você pode personalizar a auto-destruição ou salvar este post nos rascunhos abaixo:</i>",
		schedule.ChannelTitle,
		schedule.NextRunAt.In(utils.BrazilTZ()).Format("02/01/2006 às 15:04"),
		autoDelStr,
	)

	kb := &telego.InlineKeyboardMarkup{
		InlineKeyboard: [][]telego.InlineKeyboardButton{
			{
				{Text: fmt.Sprintf("⏱️ Auto-Destruição: %s", autoDelStr), CallbackData: fmt.Sprintf("pb-sch-autodel:%s:%s", scheduleID, sessionID)},
			},
			{
				{Text: "💾 Salvar como Rascunho", CallbackData: "pb-save-template:" + sessionID},
			},
			{
				{Text: "📋 Meus Agendamentos", CallbackData: "my-schedules"},
				{Text: "🔙 Voltar ao Post", CallbackData: "pb-saved-menu:" + sessionID},
			},
		},
	}

	_, _ = bot.EditMessageText(ctx, &telego.EditMessageTextParams{
		ChatID:      telego.ChatID{ID: chatID},
		MessageID:   messageID,
		Text:        text,
		ParseMode:   telego.ModeHTML,
		ReplyMarkup: kb,
	})
}

func handleScheduleTextInput(ctx *telegohandler.Context, chatID, userID int64, text string, scheduleState *cache.ScheduleState, c Deps) {
	bot := ctx.Bot()

	// Get PostBuilder state from session
	pbState, err := c.CacheService.GetPostBuilderSession(ctx, scheduleState.SessionID)
	if err != nil || pbState == nil {
		_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
			ChatID: telego.ChatID{ID: chatID},
			Text:   "❌ Sessão do PostBuilder expirada.",
		})
		c.CacheService.DeleteScheduleState(ctx, userID)
		return
	}

	channelID, _ := strconv.ParseInt(scheduleState.ChannelID, 10, 64)
	brazilTZ := utils.BrazilTZ()
	postData := mustMarshal(pbState)

	completionKB := &telego.InlineKeyboardMarkup{
		InlineKeyboard: [][]telego.InlineKeyboardButton{
			{
				{Text: "🔙 Voltar ao Post", CallbackData: "pb-saved-menu:" + scheduleState.SessionID},
				{Text: "📋 Meus Agendamentos", CallbackData: "my-schedules"},
			},
		},
	}

	switch scheduleState.ScheduleType {
	case "once":
		// Parse "DD/MM/AAAA HH:MM"
		parsedTime, err := time.ParseInLocation("02/01/2006 15:04", text, brazilTZ)
		if err != nil {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID:    telego.ChatID{ID: chatID},
				Text:      "❌ Formato inválido. Envie no formato:\n<code>DD/MM/AAAA HH:MM</code>",
				ParseMode: telego.ModeHTML,
			})
			return
		}

		schedule, err := c.SchedulerService.CreateScheduledPost(ctx, userID, channelID, postData, services.ScheduleOptions{
			ScheduleType: "once",
			ScheduledAt:  &parsedTime,
		})
		if err != nil {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: telego.ChatID{ID: chatID},
				Text:   fmt.Sprintf("❌ Erro ao criar agendamento: %s", err.Error()),
			})
			return
		}

		_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
			ChatID:      telego.ChatID{ID: chatID},
			Text:        fmt.Sprintf("✅ <b>Agendamento criado!</b>\n\nEnvio único em: %s", parsedTime.Format("02/01/2006 15:04")),
			ParseMode:   telego.ModeHTML,
			ReplyMarkup: completionKB,
		})
		_ = schedule

	case "daily":
		// Parse "HH:MM"
		parsedTime, err := time.ParseInLocation("15:04", text, brazilTZ)
		if err != nil {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID:    telego.ChatID{ID: chatID},
				Text:      "❌ Formato inválido. Envie no formato:\n<code>HH:MM</code>",
				ParseMode: telego.ModeHTML,
			})
			return
		}

		scheduleTime := parsedTime.Format("15:04")
		schedule, err := c.SchedulerService.CreateScheduledPost(ctx, userID, channelID, postData, services.ScheduleOptions{
			ScheduleType: "daily",
			ScheduleTime: scheduleTime,
		})
		if err != nil {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: telego.ChatID{ID: chatID},
				Text:   fmt.Sprintf("❌ Erro ao criar agendamento: %s", err.Error()),
			})
			return
		}

		_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
			ChatID:      telego.ChatID{ID: chatID},
			Text:        fmt.Sprintf("✅ <b>Agendamento diário criado!</b>\n\nHorário: %s", scheduleTime),
			ParseMode:   telego.ModeHTML,
			ReplyMarkup: completionKB,
		})
		_ = schedule

	case "weekly":
		// Parse "HH:MM\n1,3,5"
		lines := strings.Split(text, "\n")
		if len(lines) < 2 {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID:    telego.ChatID{ID: chatID},
				Text:      "❌ Formato inválido. Envie:\n<code>HH:MM</code>\n<code>1,3,5</code>",
				ParseMode: telego.ModeHTML,
			})
			return
		}
		parsedTime, err := time.ParseInLocation("15:04", strings.TrimSpace(lines[0]), brazilTZ)
		if err != nil {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID:    telego.ChatID{ID: chatID},
				Text:      "❌ Horário inválido.",
				ParseMode: telego.ModeHTML,
			})
			return
		}
		scheduleDays := strings.TrimSpace(lines[1])
		scheduleTime := parsedTime.Format("15:04")

		// Parse days string to []int
		var days []int
		for _, d := range strings.Split(scheduleDays, ",") {
			d = strings.TrimSpace(d)
			if num, err := strconv.Atoi(d); err == nil {
				days = append(days, num)
			}
		}

		schedule, err := c.SchedulerService.CreateScheduledPost(ctx, userID, channelID, postData, services.ScheduleOptions{
			ScheduleType: "weekly",
			ScheduleTime: scheduleTime,
			ScheduleDays: days,
		})
		if err != nil {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: telego.ChatID{ID: chatID},
				Text:   fmt.Sprintf("❌ Erro ao criar agendamento: %s", err.Error()),
			})
			return
		}

		_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
			ChatID:      telego.ChatID{ID: chatID},
			Text:        fmt.Sprintf("✅ <b>Agendamento semanal criado!</b>\n\nHorário: %s\nDias: %s", scheduleTime, scheduleDays),
			ParseMode:   telego.ModeHTML,
			ReplyMarkup: completionKB,
		})
		_ = schedule

	case "interval":
		lines := strings.Split(text, "\n")
		intervalMin, err := strconv.Atoi(strings.TrimSpace(lines[0]))
		if err != nil || intervalMin < 5 {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID:    telego.ChatID{ID: chatID},
				Text:      "❌ Intervalo inválido. Envie um número em minutos (mínimo 5).",
				ParseMode: telego.ModeHTML,
			})
			return
		}

		var windowStart, windowEnd string
		if len(lines) >= 2 && strings.TrimSpace(lines[1]) != "" {
			windowParts := strings.Split(strings.TrimSpace(lines[1]), "-")
			if len(windowParts) == 2 {
				windowStart = strings.TrimSpace(windowParts[0])
				windowEnd = strings.TrimSpace(windowParts[1])
			} else {
				_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
					ChatID:    telego.ChatID{ID: chatID},
					Text:      "❌ Janela de horário inválida. Use o formato:\n<code>HH:MM-HH:MM</code>",
					ParseMode: telego.ModeHTML,
				})
				return
			}
		}

		opts := services.ScheduleOptions{
			ScheduleType: "interval",
			IntervalMin:  intervalMin,
			WindowStart:  windowStart,
			WindowEnd:    windowEnd,
		}
		schedule, err := c.SchedulerService.CreateScheduledPost(ctx, userID, channelID, postData, opts)
		if err != nil {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: telego.ChatID{ID: chatID},
				Text:   fmt.Sprintf("❌ Erro ao criar agendamento: %s", err.Error()),
			})
			return
		}

		confirmText := fmt.Sprintf("✅ <b>Agendamento por intervalo criado!</b>\n\nA cada %d minutos", intervalMin)
		if windowStart != "" {
			confirmText += fmt.Sprintf("\nJanela: %s às %s", windowStart, windowEnd)
		}
		_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
			ChatID:      telego.ChatID{ID: chatID},
			Text:        confirmText,
			ParseMode:   telego.ModeHTML,
			ReplyMarkup: completionKB,
		})
		_ = schedule

	case "queue":
		// Parse position
		pos, err := strconv.Atoi(strings.TrimSpace(text))
		if err != nil || pos < 1 {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID:    telego.ChatID{ID: chatID},
				Text:      "❌ Posição inválida. Envie um número inteiro (1, 2, 3...).",
				ParseMode: telego.ModeHTML,
			})
			return
		}

		// Grupo estável por dono+canal: posições diferentes entram
		// na mesma fila (antes grupo novo por segundo = cada post
		// disparava na hora, fora de ordem).
		groupID := fmt.Sprintf("queue_%d_%d", userID, channelID)
		schedule, err := c.SchedulerService.CreateScheduledPost(ctx, userID, channelID, postData, services.ScheduleOptions{
			ScheduleType:  "queue",
			QueueGroupID:  groupID,
			QueuePosition: pos,
		})
		if err != nil {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: telego.ChatID{ID: chatID},
				Text:   fmt.Sprintf("❌ Erro ao criar fila: %s", err.Error()),
			})
			return
		}

		_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
			ChatID:      telego.ChatID{ID: chatID},
			Text:        fmt.Sprintf("✅ <b>Fila criada!</b>\n\nPosição na fila: %d", pos),
			ParseMode:   telego.ModeHTML,
			ReplyMarkup: completionKB,
		})
		_ = schedule
	}

	c.CacheService.DeleteScheduleState(ctx, userID)
}
