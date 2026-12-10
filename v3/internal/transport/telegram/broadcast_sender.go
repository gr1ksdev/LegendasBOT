package telegram

import (
	"context"

	"github.com/PaulSonOfLars/gotgbot/v2"

	"github.com/leirbagxis/FreddyBot/v3/internal/domains/broadcast"
)

// BroadcastSender entrega avisos via Bot API (gotgbot).
type BroadcastSender struct {
	bot *gotgbot.Bot
}

// NewBroadcastSender cria o sender a partir do bot.
func NewBroadcastSender(bot *gotgbot.Bot) *BroadcastSender {
	return &BroadcastSender{bot: bot}
}

var _ broadcast.Sender = (*BroadcastSender)(nil)

// Send envia a mensagem para um usuário/canal.
func (s *BroadcastSender) Send(ctx context.Context, _ string, targetID int64, msg broadcast.Message) error {
	entities, err := entitiesToGotgbot(msg.EntitiesJSON)
	if err != nil {
		return err
	}
	keyboard := broadcastKeyboard(msg.Buttons)

	if msg.MediaFileID != "" {
		return s.sendMedia(ctx, targetID, msg, entities, keyboard)
	}

	opts := &gotgbot.SendMessageOpts{
		Entities:    entities,
		ReplyMarkup: keyboard,
	}
	if len(entities) == 0 && msg.Text != "" {
		opts.ParseMode = parseHTML
	}
	if msg.DisableLinkPreview {
		opts.LinkPreviewOptions = &gotgbot.LinkPreviewOptions{IsDisabled: true}
	}

	_, err = s.bot.SendMessageWithContext(ctx, targetID, msg.Text, opts)
	return err
}

func (s *BroadcastSender) sendMedia(ctx context.Context, targetID int64, msg broadcast.Message, entities []gotgbot.MessageEntity, keyboard gotgbot.ReplyMarkup) error {
	file := gotgbot.InputFileByID(msg.MediaFileID)

	switch msg.MediaType {
	case "video":
		_, err := s.bot.SendVideoWithContext(ctx, targetID, file, &gotgbot.SendVideoOpts{Caption: msg.Text, CaptionEntities: entities, ReplyMarkup: keyboard})
		return err
	case "animation":
		_, err := s.bot.SendAnimationWithContext(ctx, targetID, file, &gotgbot.SendAnimationOpts{Caption: msg.Text, CaptionEntities: entities, ReplyMarkup: keyboard})
		return err
	case "document":
		_, err := s.bot.SendDocumentWithContext(ctx, targetID, file, &gotgbot.SendDocumentOpts{Caption: msg.Text, CaptionEntities: entities, ReplyMarkup: keyboard})
		return err
	case "audio":
		_, err := s.bot.SendAudioWithContext(ctx, targetID, file, &gotgbot.SendAudioOpts{Caption: msg.Text, CaptionEntities: entities, ReplyMarkup: keyboard})
		return err
	default:
		_, err := s.bot.SendPhotoWithContext(ctx, targetID, file, &gotgbot.SendPhotoOpts{Caption: msg.Text, CaptionEntities: entities, ReplyMarkup: keyboard})
		return err
	}
}

// broadcastKeyboard monta um teclado com um botão por linha.
func broadcastKeyboard(buttons []broadcast.Button) gotgbot.ReplyMarkup {
	if len(buttons) == 0 {
		return nil
	}

	rows := make([][]gotgbot.InlineKeyboardButton, 0, len(buttons))
	for _, b := range buttons {
		btn := gotgbot.InlineKeyboardButton{
			Text:         b.Label,
			Url:          b.URL,
			CallbackData: b.CallbackData,
			Style:        b.Style,
		}
		if btn.Text == "" || (btn.Url == "" && btn.CallbackData == "") {
			continue
		}
		rows = append(rows, []gotgbot.InlineKeyboardButton{btn})
	}
	if len(rows) == 0 {
		return nil
	}
	return gotgbot.InlineKeyboardMarkup{InlineKeyboard: rows}
}
