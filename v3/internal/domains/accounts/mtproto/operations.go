package mtproto

import (
	"context"
	"fmt"

	"github.com/gotd/td/tg"
)

// EditMessage edita o texto de uma mensagem usando a conta do usuário.
func (e *Executor) EditMessage(ctx context.Context, userID int64, req EditRequest) error {
	return e.withClient(ctx, userID, e.editMessageCallback(req))
}

// EditCaption edita a legenda de uma mídia (mesma operação no MTProto).
func (e *Executor) EditCaption(ctx context.Context, userID int64, req EditRequest) error {
	return e.EditMessage(ctx, userID, req)
}

// SendMessage envia uma mensagem de texto usando a conta do usuário.
func (e *Executor) SendMessage(ctx context.Context, userID int64, req SendRequest) error {
	return e.withClient(ctx, userID, e.sendMessageCallback(req))
}

// EditReplyMarkup edita apenas os botões de uma mensagem.
func (e *Executor) EditReplyMarkup(ctx context.Context, userID, chatID int64, messageID int, kb *InlineKeyboardMarkup) error {
	return e.withClient(ctx, userID, e.editReplyMarkupCallback(chatID, messageID, kb))
}

// --- Variantes com sessão explícita (conta admin gerenciada) ---

// EditMessageWithSession edita usando uma sessão arbitrária.
func (e *Executor) EditMessageWithSession(ctx context.Context, sessionData []byte, accountID string, req EditRequest) error {
	return e.WithSession(ctx, sessionData, accountID, e.editMessageCallback(req))
}

// EditCaptionWithSession edita legenda usando uma sessão arbitrária.
func (e *Executor) EditCaptionWithSession(ctx context.Context, sessionData []byte, accountID string, req EditRequest) error {
	return e.EditMessageWithSession(ctx, sessionData, accountID, req)
}

// SetReaction reage a uma mensagem usando a conta do usuário.
func (e *Executor) SetReaction(ctx context.Context, userID, chatID int64, messageID int, emoji string) error {
	return e.withClient(ctx, userID, e.setReactionCallback(chatID, messageID, emoji))
}

// SetReactionWithSession reage usando uma sessão arbitrária.
func (e *Executor) SetReactionWithSession(ctx context.Context, sessionData []byte, accountID string, chatID int64, messageID int, emoji string) error {
	return e.WithSession(ctx, sessionData, accountID, e.setReactionCallback(chatID, messageID, emoji))
}

func (e *Executor) setReactionCallback(chatID int64, messageID int, emoji string) func(ctx context.Context, api *tg.Client, accountID string) error {
	return func(ctx context.Context, api *tg.Client, accountID string) error {
		peer, err := e.resolvePeer(ctx, api, accountID, chatID)
		if err != nil {
			return fmt.Errorf("resolver peer: %w", err)
		}

		_, err = api.MessagesSendReaction(ctx, &tg.MessagesSendReactionRequest{
			Peer:     peer,
			MsgID:    messageID,
			Reaction: []tg.ReactionClass{&tg.ReactionEmoji{Emoticon: emoji}},
		})
		return err
	}
}

// SendMessageWithSession envia usando uma sessão arbitrária.
func (e *Executor) SendMessageWithSession(ctx context.Context, sessionData []byte, accountID string, req SendRequest) error {
	return e.WithSession(ctx, sessionData, accountID, e.sendMessageCallback(req))
}

// EditReplyMarkupWithSession edita botões usando uma sessão arbitrária.
func (e *Executor) EditReplyMarkupWithSession(ctx context.Context, sessionData []byte, accountID string, chatID int64, messageID int, kb *InlineKeyboardMarkup) error {
	return e.WithSession(ctx, sessionData, accountID, e.editReplyMarkupCallback(chatID, messageID, kb))
}

// --- Callbacks executados dentro de um cliente MTProto ---

func (e *Executor) editMessageCallback(req EditRequest) func(ctx context.Context, api *tg.Client, accountID string) error {
	return func(ctx context.Context, api *tg.Client, accountID string) error {
		peer, err := e.resolvePeer(ctx, api, accountID, req.ChatID)
		if err != nil {
			return fmt.Errorf("resolver peer: %w", err)
		}

		edit := &tg.MessagesEditMessageRequest{Peer: peer, ID: req.MessageID}
		edit.SetMessage(req.Text)

		if req.EntitiesJSON != "" {
			entities, err := entitiesJSONToGotd(req.EntitiesJSON)
			if err != nil {
				return fmt.Errorf("entities: %w", err)
			}
			if len(entities) > 0 {
				edit.SetEntities(entities)
			}
		}
		if req.DisableLinkPreview {
			edit.NoWebpage = true
			edit.Flags.Set(0)
		}
		if kb := convertKeyboard(req.Keyboard); kb != nil {
			edit.SetReplyMarkup(kb)
		}

		_, err = api.MessagesEditMessage(ctx, edit)
		return err
	}
}

func (e *Executor) sendMessageCallback(req SendRequest) func(ctx context.Context, api *tg.Client, accountID string) error {
	return func(ctx context.Context, api *tg.Client, accountID string) error {
		peer, err := e.resolvePeer(ctx, api, accountID, req.ChatID)
		if err != nil {
			return fmt.Errorf("resolver peer: %w", err)
		}

		send := &tg.MessagesSendMessageRequest{
			Peer:     peer,
			Message:  req.Text,
			RandomID: randomID(),
		}

		if req.EntitiesJSON != "" {
			entities, err := entitiesJSONToGotd(req.EntitiesJSON)
			if err != nil {
				return fmt.Errorf("entities: %w", err)
			}
			if len(entities) > 0 {
				send.SetEntities(entities)
			}
		}
		if kb := convertKeyboard(req.Keyboard); kb != nil {
			send.SetReplyMarkup(kb)
		}

		_, err = api.MessagesSendMessage(ctx, send)
		return err
	}
}

func (e *Executor) editReplyMarkupCallback(chatID int64, messageID int, kb *InlineKeyboardMarkup) func(ctx context.Context, api *tg.Client, accountID string) error {
	return func(ctx context.Context, api *tg.Client, accountID string) error {
		peer, err := e.resolvePeer(ctx, api, accountID, chatID)
		if err != nil {
			return fmt.Errorf("resolver peer: %w", err)
		}

		edit := &tg.MessagesEditMessageRequest{Peer: peer, ID: messageID}
		if markup := convertKeyboard(kb); markup != nil {
			edit.ReplyMarkup = markup
			edit.Flags.Set(2)
		}

		_, err = api.MessagesEditMessage(ctx, edit)
		return err
	}
}
