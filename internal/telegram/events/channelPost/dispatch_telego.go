package channelpost

import (
	"context"
	"fmt"
	"time"

	dbmodels "github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/telegram/executor"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/leirbagxis/FreddyBot/pkg/tgerr"
	"github.com/mymmrac/telego"
)

func ProcessTextDispatchTelego(pCtx *ProcessingContextTelego) error {
	post := pCtx.Update.ChannelPost

	// ── Sem permissao de edicao: so botoes via Bot API ──
	if !pCtx.Permissions.CanEdit {
		if pCtx.FinalKeyboard != nil {
			_, err := pCtx.Bot.EditMessageReplyMarkup(pCtx.Ctx, &telego.EditMessageReplyMarkupParams{
				ChatID:      telego.ChatID{ID: post.Chat.ID},
				MessageID:   post.MessageID,
				ReplyMarkup: pCtx.FinalKeyboard,
			})
			return err
		}
		return nil
	}

	// ── PASSO 1: Bot API edita texto com HTML + keyboard ──
	// Fluxo original: Bot API sempre funciona para texto formatado e botoes.
	botAPI := executor.NewBotAPIExecutor(pCtx.Bot)
	botOpts := &executor.EditOptions{
		DisableLinkPreview: pCtx.DisableLinkPreview,
	}
	keyboard := toExecutorKeyboard(pCtx.FinalKeyboard)
	err := botAPI.EditMessage(pCtx.Ctx, post.Chat.ID, post.MessageID,
		pCtx.FormattedText, telego.ModeHTML, keyboard, botOpts)
	if err != nil {
		return err
	}

	HandleSeparatorAfterDispatchTelego(pCtx)
	return nil
}

// toExecutorKeyboard converte *telego.InlineKeyboardMarkup para *executor.InlineKeyboardMarkup.
func toExecutorKeyboard(tk *telego.InlineKeyboardMarkup) *executor.InlineKeyboardMarkup {
	if tk == nil {
		return nil
	}

	rows := make([][]executor.InlineKeyboardButton, len(tk.InlineKeyboard))
	for i, row := range tk.InlineKeyboard {
		buttons := make([]executor.InlineKeyboardButton, len(row))
		for j, btn := range row {
			b := executor.InlineKeyboardButton{
				Text:  btn.Text,
				Style: btn.Style,
			}
			if btn.URL != "" {
				b.URL = btn.URL
			}
			if btn.CallbackData != "" {
				b.CallbackData = btn.CallbackData
			}
			buttons[j] = b
		}
		rows[i] = buttons
	}
	return &executor.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func ProcessMediaDispatchTelego(pCtx *ProcessingContextTelego) error {
	post := pCtx.Update.ChannelPost

	// ── Sem permissao de edicao: so botoes via Bot API ──
	if !pCtx.Permissions.CanEdit {
		if pCtx.FinalKeyboard != nil {
			_, err := pCtx.Bot.EditMessageReplyMarkup(pCtx.Ctx, &telego.EditMessageReplyMarkupParams{
				ChatID:      telego.ChatID{ID: post.Chat.ID},
				MessageID:   post.MessageID,
				ReplyMarkup: pCtx.FinalKeyboard,
			})
			return err
		}
		return nil
	}

	// ── PASSO 1: Bot API edita caption com HTML + keyboard ──
	botAPI := executor.NewBotAPIExecutor(pCtx.Bot)
	keyboard := toExecutorKeyboard(pCtx.FinalKeyboard)
	err := botAPI.EditCaption(pCtx.Ctx, post.Chat.ID, post.MessageID,
		pCtx.FormattedText, telego.ModeHTML, keyboard, &executor.EditOptions{})
	if err != nil {
		return err
	}

	HandleSeparatorAfterDispatchTelego(pCtx)
	return nil
}

func ProcessStickerDispatchTelego(pCtx *ProcessingContextTelego) error {
	post := pCtx.Update.ChannelPost

	if pCtx.FinalKeyboard == nil {
		return nil
	}

	// Stickers: Bot API para reply markup (nao tem caption, nao precisa de entities)
	_, err := pCtx.Bot.EditMessageReplyMarkup(pCtx.Ctx, &telego.EditMessageReplyMarkupParams{
		ChatID:      telego.ChatID{ID: post.Chat.ID},
		MessageID:   post.MessageID,
		ReplyMarkup: pCtx.FinalKeyboard,
	})
	if err == nil {
		HandleSeparatorAfterDispatchTelego(pCtx)
	}
	return err
}

func ProcessMediaGroupDispatchTelego(pCtx *ProcessingContextTelego) error {
	if len(pCtx.GroupMessages) == 0 {
		return nil
	}

	logger.BotCtx(pCtx.Ctx, "📦 MediaGroup dispatch: type=%s, messages=%d", pCtx.MessageType, len(pCtx.GroupMessages))

	if pCtx.MessageType == MessageTypeAudio || pCtx.MessageType == MessageTypeDocument {
		return dispatchReSendMediaGroupTelego(pCtx)
	}

	// ── Photos/Videos: editar caption da primeira mensagem com legenda ──
	targetMessage := pCtx.GroupMessages[0]
	for _, message := range pCtx.GroupMessages {
		if message.HasCaption {
			targetMessage = message
			break
		}
	}

	// ── PASSO 1: Bot API edita caption com HTML + keyboard ──
	botAPI := executor.NewBotAPIExecutor(pCtx.Bot)
	keyboard := toExecutorKeyboard(pCtx.FinalKeyboard)
	err := botAPI.EditCaption(pCtx.Ctx, pCtx.Channel.ID, targetMessage.MessageID,
		pCtx.FormattedText, telego.ModeHTML, keyboard, &executor.EditOptions{})
	if err != nil {
		return err
	}

	logger.BotCtx(pCtx.Ctx, "✅ Media Group %s (Photos/Videos) processed", pCtx.MediaGroupID)
	HandleSeparatorAfterDispatchTelego(pCtx)
	return nil
}

func dispatchReSendMediaGroupTelego(pCtx *ProcessingContextTelego) error {
	// Sem sleeps entre itens nem antes de deletar (antes: 200+i*150ms
	// entre envios + 200ms antes do delete, segurando o lock do
	// canal). Não são anti-flood essenciais: os envios já são
	// sequenciais (um RTT cada, ordem preservada) e flood control
	// de verdade vem como 429 com retry_after, tratado pelo
	// processWithRetryTelego do stage de envio. Deletar logo após o
	// envio confirmar é seguro — o Send já retornou a mensagem nova.
	for _, m := range pCtx.GroupMessages {

		var err error

		if pCtx.MessageType == MessageTypeAudio {
			params := &telego.SendAudioParams{
				ChatID:    telego.ChatID{ID: pCtx.Channel.ID},
				Audio:     telego.InputFile{FileID: m.FileID},
				Caption:   pCtx.FormattedText,
				ParseMode: telego.ModeHTML,
			}
			if pCtx.FinalKeyboard != nil {
				params.ReplyMarkup = pCtx.FinalKeyboard
			}
			_, err = pCtx.Bot.SendAudio(pCtx.Ctx, params)
		} else {
			params := &telego.SendDocumentParams{
				ChatID:    telego.ChatID{ID: pCtx.Channel.ID},
				Document:  telego.InputFile{FileID: m.FileID},
				Caption:   pCtx.FormattedText,
				ParseMode: telego.ModeHTML,
			}
			if pCtx.FinalKeyboard != nil {
				params.ReplyMarkup = pCtx.FinalKeyboard
			}
			_, err = pCtx.Bot.SendDocument(pCtx.Ctx, params)
		}

		if err != nil {
			logger.ErrorCtx(pCtx.Ctx, "BOT", "❌ Failed to re-send media %d in group %s: %v", m.MessageID, pCtx.MediaGroupID, err)
			continue
		}

		_ = pCtx.Bot.DeleteMessage(pCtx.Ctx, &telego.DeleteMessageParams{
			ChatID:    telego.ChatID{ID: pCtx.Channel.ID},
			MessageID: m.MessageID,
		})
	}

	logger.BotCtx(pCtx.Ctx, "✅ Media Group %s (Re-sent) processed", pCtx.MediaGroupID)
	HandleSeparatorAfterDispatchTelego(pCtx)
	return nil
}

func HandleSeparatorAfterDispatchTelego(pCtx *ProcessingContextTelego) {
	if pCtx.Channel == nil || pCtx.Channel.Separator == nil {
		hasChannel := pCtx.Channel != nil
		hasSep := hasChannel && pCtx.Channel.Separator != nil
		logger.BotCtx(pCtx.Ctx, "🔹 Separator: nao configurado (channel=%v, separator=%v)", hasChannel, hasSep)
		return
	}

	sep := pCtx.Channel.Separator
	logger.BotCtx(pCtx.Ctx, "🔹 Separator: type=%s, agendando envio em 1s", sep.Type)

	time.AfterFunc(1*time.Second, func() {
		defer func() {
			if r := recover(); r != nil {
				logger.ErrorCtx(pCtx.Ctx, "SEPARATOR", "Panic recuperado no timer do separador: %v", r)
			}
		}()
		// Contexto desacoplado: o ctx do job é cancelado quando ele
		// termina, e o timer de 1s derivava dele — o separador sumia
		// sem retry. Prazo próprio cobre retry_after + 1 retentativa.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(pCtx.Ctx), 60*time.Second)
		defer cancel()
		err := ProcessSeparatorTelego(ctx, pCtx.Bot, pCtx.Channel, nil)
		if err != nil {
			logger.WarnCtx(pCtx.Ctx, "SEPARATOR", "erro ao enviar (%v), retentando uma vez", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
			err = ProcessSeparatorTelego(ctx, pCtx.Bot, pCtx.Channel, nil)
		}
		if err != nil {
			logger.WarnCtx(pCtx.Ctx, "SEPARATOR", "erro ao enviar: %v", err)
		} else {
			logger.BotCtx(pCtx.Ctx, "🔹 Separator: enviado com sucesso")
		}
	})
}

func ProcessSeparatorTelego(ctx context.Context, b *telego.Bot, channel *dbmodels.Channel, post *telego.Message) error {
	if channel == nil || channel.Separator == nil {
		return nil
	}

	if post != nil && post.MediaGroupID != "" && post.Audio != nil {
		return nil
	}

	var chatID int64
	if post != nil {
		chatID = post.Chat.ID
	} else {
		chatID = channel.ID
	}

	// ── Anti-loop: rate limit por canal ──
	// Se enviou um separador para este canal nos ultimos 3 segundos, ignora.
	// Isso evita que o ChannelPost do proprio separador dispare outro envio.
	if separatorSentRecently(chatID, time.Now(), separatorRateLimit) {
		logger.BotCtx(ctx, "🔹 Separator: ignorado (rate limit para canal %d)", chatID)
		return nil
	}
	// A marca só é gravada APÓS o envio confirmar: antes, falha de
	// envio deixava a marca e o anti-loop descartava o próximo post
	// legítimo do canal.

	sep := channel.Separator

	// ── Sticker: via Bot API ──
	if sep.Type == "" || sep.Type == "sticker" {
		if sep.SeparatorID == "" {
			return nil
		}

		maxRetries := 2
		for attempt := 0; attempt < maxRetries; attempt++ {
			// Timeout por tentativa: um retry_after maior que o timeout
			// total antigo (10s) condenava a retentativa antes dela sair.
			sendCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			sent, err := b.SendSticker(sendCtx, &telego.SendStickerParams{
				ChatID:  telego.ChatID{ID: chatID},
				Sticker: telego.InputFile{FileID: sep.SeparatorID},
			})
			cancel()
			if err == nil {
				messageID := 0
				if sent != nil {
					messageID = sent.MessageID
				}
				recordSeparatorSent(chatID, messageID, time.Now())
				return nil
			}
			if !tgerr.IsRateLimit(err) || attempt == maxRetries-1 {
				return err
			}
			wait, ok := tgerr.RetryAfter(err)
			if !ok {
				wait = time.Duration(attempt+1) * 2 * time.Second
			}
			if !tgerr.Wait(ctx, wait) {
				return ctx.Err()
			}
		}
		return fmt.Errorf("failed after %d attempts", maxRetries)
	}

	// ── Custom Emoji: envia o caractere unicode do emoji via Bot API ──
	if sep.Type == "custom_emoji" {
		if sep.EmojiText == "" {
			return nil
		}
		sent, err := b.SendMessage(ctx, &telego.SendMessageParams{
			ChatID: telego.ChatID{ID: chatID},
			Text:   sep.EmojiText,
		})
		if err != nil {
			logger.WarnCtx(ctx, "SEPARATOR", "⚠️ Bot API custom emoji falhou: %v", err)
			return err
		}
		messageID := 0
		if sent != nil {
			messageID = sent.MessageID
		}
		recordSeparatorSent(chatID, messageID, time.Now())
		return nil
	}

	return nil
}
