// Package telegram adapta a gotgbot para as portas do domínio.
package telegram

import (
	"context"
	"sync"
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"

	"github.com/leirbagxis/FreddyBot/v3/internal/domains/channelpost"
)

// BotAPISender implementa channelpost.Sender e channelpost.SeparatorGuard
// usando a Bot API (gotgbot).
type BotAPISender struct {
	bot *gotgbot.Bot

	mu            sync.Mutex
	lastSeparator map[int64]time.Time
}

// NewBotAPISender cria o sender a partir do bot da gotgbot.
func NewBotAPISender(bot *gotgbot.Bot) *BotAPISender {
	return &BotAPISender{bot: bot, lastSeparator: map[int64]time.Time{}}
}

var _ channelpost.SeparatorGuard = (*BotAPISender)(nil)

// RecentlySent informa se o bot enviou um separador no canal há pouco tempo.
func (s *BotAPISender) RecentlySent(channelID int64, within time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	at, ok := s.lastSeparator[channelID]
	return ok && time.Since(at) <= within
}

func (s *BotAPISender) markSeparator(channelID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for id, at := range s.lastSeparator {
		if now.Sub(at) > time.Hour {
			delete(s.lastSeparator, id)
		}
	}
	s.lastSeparator[channelID] = now
}

func (s *BotAPISender) EditMessage(ctx context.Context, req channelpost.EditMessageRequest) error {
	entities, err := entitiesToGotgbot(req.EntitiesJSON)
	if err != nil {
		return err
	}

	opts := &gotgbot.EditMessageTextOpts{
		ChatId:      req.ChatID,
		MessageId:   int64(req.MessageID),
		Text:        req.Text,
		Entities:    entities,
		ReplyMarkup: keyboardToGotgbot(req.Keyboard),
	}
	if req.DisableLinkPreview {
		opts.LinkPreviewOptions = &gotgbot.LinkPreviewOptions{IsDisabled: true}
	}

	_, _, err = s.bot.EditMessageTextWithContext(ctx, opts)
	return err
}

func (s *BotAPISender) EditCaption(ctx context.Context, req channelpost.EditCaptionRequest) error {
	entities, err := entitiesToGotgbot(req.EntitiesJSON)
	if err != nil {
		return err
	}

	_, _, err = s.bot.EditMessageCaptionWithContext(ctx, &gotgbot.EditMessageCaptionOpts{
		ChatId:          req.ChatID,
		MessageId:       int64(req.MessageID),
		Caption:         req.Caption,
		CaptionEntities: entities,
		ReplyMarkup:     keyboardToGotgbot(req.Keyboard),
	})
	return err
}

func (s *BotAPISender) EditReplyMarkup(ctx context.Context, req channelpost.EditMarkupRequest) error {
	_, _, err := s.bot.EditMessageReplyMarkupWithContext(ctx, &gotgbot.EditMessageReplyMarkupOpts{
		ChatId:      req.ChatID,
		MessageId:   int64(req.MessageID),
		ReplyMarkup: keyboardToGotgbot(req.Keyboard),
	})
	return err
}

func (s *BotAPISender) SetReaction(ctx context.Context, req channelpost.ReactionRequest) error {
	_, err := s.bot.SetMessageReactionWithContext(ctx, req.ChatID, int64(req.MessageID), &gotgbot.SetMessageReactionOpts{
		Reaction: []gotgbot.ReactionType{gotgbot.ReactionTypeEmoji{Emoji: req.Emoji}},
	})
	return err
}

func (s *BotAPISender) SendSeparator(ctx context.Context, req channelpost.SeparatorRequest) error {
	s.markSeparator(req.ChatID)

	if req.Separator.Type == "custom_emoji" {
		if req.Separator.EmojiText == "" {
			return nil
		}
		_, err := s.bot.SendMessageWithContext(ctx, req.ChatID, req.Separator.EmojiText, &gotgbot.SendMessageOpts{})
		return err
	}

	if req.Separator.StickerFileID == "" {
		return nil
	}
	_, err := s.bot.SendStickerWithContext(ctx, req.ChatID, gotgbot.InputFileByID(req.Separator.StickerFileID), &gotgbot.SendStickerOpts{})
	return err
}

func (s *BotAPISender) SendMessage(ctx context.Context, req channelpost.MessageRequest) (int, error) {
	opts := &gotgbot.SendMessageOpts{ReplyMarkup: keyboardToGotgbot(req.Keyboard), ParseMode: req.ParseMode}
	if req.DisableLinkPreview {
		opts.LinkPreviewOptions = &gotgbot.LinkPreviewOptions{IsDisabled: true}
	}
	if req.ReplyToMessageID != 0 {
		opts.ReplyParameters = &gotgbot.ReplyParameters{
			MessageId:                int64(req.ReplyToMessageID),
			AllowSendingWithoutReply: true,
		}
	}

	msg, err := s.bot.SendMessageWithContext(ctx, req.ChatID, req.Text, opts)
	if err != nil {
		return 0, err
	}
	return int(msg.MessageId), nil
}

func (s *BotAPISender) SendMedia(ctx context.Context, req channelpost.MediaMessageRequest) (int, error) {
	file := gotgbot.InputFileByID(req.MediaFileID)
	keyboard := keyboardToGotgbot(req.Keyboard)

	var (
		msg *gotgbot.Message
		err error
	)
	switch req.MediaType {
	case "video":
		msg, err = s.bot.SendVideoWithContext(ctx, req.ChatID, file, &gotgbot.SendVideoOpts{Caption: req.Caption, ParseMode: req.ParseMode, ReplyMarkup: keyboard})
	case "animation":
		msg, err = s.bot.SendAnimationWithContext(ctx, req.ChatID, file, &gotgbot.SendAnimationOpts{Caption: req.Caption, ParseMode: req.ParseMode, ReplyMarkup: keyboard})
	case "document":
		msg, err = s.bot.SendDocumentWithContext(ctx, req.ChatID, file, &gotgbot.SendDocumentOpts{Caption: req.Caption, ParseMode: req.ParseMode, ReplyMarkup: keyboard})
	case "audio":
		msg, err = s.bot.SendAudioWithContext(ctx, req.ChatID, file, &gotgbot.SendAudioOpts{Caption: req.Caption, ParseMode: req.ParseMode, ReplyMarkup: keyboard})
	default:
		msg, err = s.bot.SendPhotoWithContext(ctx, req.ChatID, file, &gotgbot.SendPhotoOpts{Caption: req.Caption, ParseMode: req.ParseMode, ReplyMarkup: keyboard})
	}
	if err != nil {
		return 0, err
	}
	return int(msg.MessageId), nil
}

func (s *BotAPISender) DeleteMessage(ctx context.Context, chatID int64, messageID int) error {
	_, err := s.bot.DeleteMessageWithContext(ctx, chatID, int64(messageID), &gotgbot.DeleteMessageOpts{})
	return err
}

func (s *BotAPISender) GetStickerSet(ctx context.Context, name string) (*channelpost.StickerSet, error) {
	set, err := s.bot.GetStickerSetWithContext(ctx, name, &gotgbot.GetStickerSetOpts{})
	if err != nil {
		return nil, err
	}
	return &channelpost.StickerSet{Name: set.Name, Title: set.Title, Count: len(set.Stickers)}, nil
}

// keyboardToGotgbot converte o teclado do domínio. Nunca retorna nil: uma
// slice vazia remove o teclado anterior com segurança.
func keyboardToGotgbot(kb *channelpost.Keyboard) gotgbot.InlineKeyboardMarkup {
	markup := gotgbot.InlineKeyboardMarkup{InlineKeyboard: [][]gotgbot.InlineKeyboardButton{}}
	if kb == nil {
		return markup
	}
	for _, row := range kb.Rows {
		line := make([]gotgbot.InlineKeyboardButton, 0, len(row))
		for _, b := range row {
			line = append(line, gotgbot.InlineKeyboardButton{
				Text:         b.Label,
				Url:          b.URL,
				CallbackData: b.CallbackData,
				Style:        b.Style,
			})
		}
		markup.InlineKeyboard = append(markup.InlineKeyboard, line)
	}
	return markup
}

// entitiesToGotgbot converte o JSON de entities do domínio.
func entitiesToGotgbot(raw string) ([]gotgbot.MessageEntity, error) {
	if raw == "" {
		return nil, nil
	}
	entities, err := channelpost.EntitiesFromJSON(raw)
	if err != nil {
		return nil, err
	}

	out := make([]gotgbot.MessageEntity, 0, len(entities))
	for _, e := range entities {
		me := gotgbot.MessageEntity{
			Type:          e.Type,
			Offset:        int64(e.Offset),
			Length:        int64(e.Length),
			Url:           e.URL,
			Language:      e.Language,
			CustomEmojiId: e.CustomEmojiID,
		}
		if e.UserID != 0 {
			me.User = &gotgbot.User{Id: e.UserID}
		}
		out = append(out, me)
	}
	return out, nil
}
