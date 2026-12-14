package postbuilder

import (
	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/core/services"
	channelpost "github.com/leirbagxis/FreddyBot/internal/telegram/events/channelPost"
	addchannel "github.com/leirbagxis/FreddyBot/internal/telegram/handlers/events/addChannel"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
)

func ProcessIncomingContentTelego(ctx *telegohandler.Context, update telego.Update, c Deps) error {
	if update.Message == nil || update.Message.From == nil {
		return nil
	}

	bot := ctx.Bot()
	userID := update.Message.From.ID

	logger.BotCtx(ctx.Context(), "PostBuilder: Processando mensagem recebida de UserID=%d | TextLen=%d | CaptionLen=%d | Photo=%v | Video=%v | ForwardOrigin=%v",
		userID, len(update.Message.Text), len(update.Message.Caption), update.Message.Photo != nil, update.Message.Video != nil, update.Message.ForwardOrigin != nil)

	// Check Blacklist
	user, err := c.UserService.GetUserByID(ctx, userID)
	if err == nil && user != nil && user.IsBlacklisted {
		logger.BotCtx(ctx.Context(), "PostBuilder: Usuario %d esta na blacklist. Ignorando.", userID)
		return nil
	}

	// Detect media
	var mediaID string
	var mediaType string

	// Se o usuário estiver configurando um sticker separador, o PostBuilder não deve interceptar
	awaitingStickerChannel, _ := c.CacheService.GetAwaitingStickerSeparator(ctx, userID)
	if awaitingStickerChannel != 0 && update.Message.Sticker != nil {
		return nil
	}

	if update.Message.Photo != nil {
		mediaID = update.Message.Photo[len(update.Message.Photo)-1].FileID
		mediaType = "photo"
	} else if update.Message.Video != nil {
		mediaID = update.Message.Video.FileID
		mediaType = "video"
	} else if update.Message.Animation != nil {
		mediaID = update.Message.Animation.FileID
		mediaType = "animation"
	} else if update.Message.Audio != nil {
		mediaID = update.Message.Audio.FileID
		mediaType = "audio"
	} else if update.Message.Document != nil {
		mediaID = update.Message.Document.FileID
		mediaType = "document"
	} else if update.Message.Sticker != nil {
		mediaID = update.Message.Sticker.FileID
		mediaType = "sticker"
	}

	// Primeiro verifica se o usuário está em uma etapa de entrada ativa (ex: digitando título, agendamento)
	scheduleState, _ := c.CacheService.GetScheduleState(ctx, userID)
	if scheduleState != nil && scheduleState.SessionID != "" {
		logger.BotCtx(ctx.Context(), "PostBuilder: Usuario %d em fluxo de agendamento ativo", userID)
		handleScheduleTextInput(ctx, update.Message.Chat.ID, userID, update.Message.Text, scheduleState, c)
		return nil
	}
	activeState, _ := c.CacheService.GetPostBuilderState(ctx, userID)
	if activeState != nil && activeState.Step != "" {
		logger.BotCtx(ctx.Context(), "PostBuilder: Usuario %d em etapa de entrada ativa '%s'", userID, activeState.Step)
		return handleTextInputTelego(ctx, update, c, activeState)
	}

	// Verificar se é mensagem encaminhada de um canal para prompt de adicionar canal
	if update.Message.ForwardOrigin != nil {
		if origin, ok := update.Message.ForwardOrigin.(*telego.MessageOriginChannel); ok {
			channelID := origin.Chat.ID
			existingChannel, _ := c.ChannelService.GetChannelByID(ctx, channelID)
			if existingChannel == nil {
				// Canal NÃO está configurado no banco. Verificar se o bot é admin no canal.
				botInfo, _ := bot.GetMe(ctx)
				if botInfo != nil {
					botMember, err := bot.GetChatMember(ctx, &telego.GetChatMemberParams{
						ChatID: telego.ChatID{ID: channelID},
						UserID: botInfo.ID,
					})
					if err == nil && isBotAdminTelego(botMember) {
						logger.BotCtx(ctx.Context(), "PostBuilder: Mensagem encaminhada do canal %d. Bot e admin porem canal NAO esta configurado no banco. Disparando prompt de vinculacao.", channelID)
						return addchannel.SendAddChannelPromptTelego(ctx, bot, userID, channelID, origin.Chat.Title, update.Message.From.FirstName)
					}
				}
				logger.BotCtx(ctx.Context(), "PostBuilder: Mensagem encaminhada do canal %d. Bot NAO e admin no canal.", channelID)
			} else {
				logger.BotCtx(ctx.Context(), "PostBuilder: Mensagem encaminhada do canal %d que JA ESTA configurado no banco.", channelID)
			}
		}
	}

	// Post Builder é acionado exclusivamente para mídias (fotos, vídeos, animações, áudios, documentos ou stickers).
	// Mensagens de texto simples ou textos encaminhados/citando canais não devem acionar o Post Builder.
	if mediaID == "" {
		logger.BotCtx(ctx.Context(), "PostBuilder: Mensagem de texto sem mídia recebida para o usuario %d. Ignorando para o PostBuilder.", userID)
		return nil
	}

	// Conteúdo/Mídia detectado, oferecer Post Builder
	kb := &telego.InlineKeyboardMarkup{
		InlineKeyboard: [][]telego.InlineKeyboardButton{
			{
				{Text: "🛠️ Post Builder", CallbackData: "pb-start"},
			},
		},
	}

	// Capturar legenda ou texto existente na mídia/mensagem
	var captionText string
	if update.Message.Caption != "" {
		captionText = channelpost.ProcessTextWithFormattingTelego(update.Message.Caption, update.Message.CaptionEntities)
	} else if update.Message.Text != "" {
		captionText = channelpost.ProcessTextWithFormattingTelego(update.Message.Text, update.Message.Entities)
	}

	// Extrair botões inline pré-existentes na mídia recebida
	var initialButtons []cache.PostBuilderButton
	if update.Message.ReplyMarkup != nil {
		for _, row := range update.Message.ReplyMarkup.InlineKeyboard {
			for _, btn := range row {
				if btn.URL != "" {
					initialButtons = append(initialButtons, cache.PostBuilderButton{
						Text:          btn.Text,
						URL:           btn.URL,
						CustomEmojiID: btn.IconCustomEmojiID,
					})
				}
			}
		}
	}

	// Store initial state
	state := cache.PostBuilderState{
		MediaType:   mediaType,
		MediaFileID: mediaID,
		Body:        captionText,
		Buttons:     initialButtons,
		Step:        "",
	}
	c.CacheService.SetPostBuilderState(ctx, userID, state)
	recordPostBuilderEvent(ctx, c, "postbuilder_started", services.ChannelEventStatusInfo, userID, 0, "", map[string]any{"media_type": mediaType, "chat_id": update.Message.Chat.ID, "has_caption": captionText != ""}, nil)

	logger.BotCtx(ctx.Context(), "PostBuilder: Rascunho inicial criado com sucesso para UserID=%d | MediaType=%s | MediaID=%s | BodyLen=%d | Buttons=%d",
		userID, mediaType, mediaID, len(captionText), len(initialButtons))

	msgText := "✨ Conteúdo detectado! Deseja usar o <b>Post Builder</b> para criar uma postagem personalizada?"
	if captionText != "" {
		msgText += "\n\n📝 <b>Texto/Legenda detectado!</b> Você poderá editá-lo no Post Builder."
	}

	_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
		ChatID:      update.Message.Chat.ChatID(),
		Text:        msgText,
		ParseMode:   telego.ModeHTML,
		ReplyMarkup: kb,
		ReplyParameters: &telego.ReplyParameters{
			MessageID: update.Message.MessageID,
		},
	})

	return nil
}

func HandlerTelego(c Deps) telegohandler.Handler {
	return func(ctx *telegohandler.Context, update telego.Update) error {
		return ProcessIncomingContentTelego(ctx, update, c)
	}
}
