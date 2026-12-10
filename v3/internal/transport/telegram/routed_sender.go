package telegram

import (
	"context"
	"time"

	"github.com/leirbagxis/FreddyBot/v3/internal/domains/accounts/mtproto"
	"github.com/leirbagxis/FreddyBot/v3/internal/domains/channelpost"
)

// OwnerResolver resolve o dono de um canal.
type OwnerResolver interface {
	GetOwnerID(ctx context.Context, channelID int64) (int64, bool, error)
}

// SessionChecker informa se o usuário tem conta MTProto conectada.
type SessionChecker interface {
	HasActiveAccount(ctx context.Context, userID int64) bool
}

// AdminSessionProvider fornece a sessão da conta admin gerenciada.
type AdminSessionProvider interface {
	AdminSession(ctx context.Context) ([]byte, string, error)
}

// PremiumChecker informa se o usuário tem assinatura premium ativa.
type PremiumChecker func(ctx context.Context, userID int64) bool

// mtprotoOps é a parte do executor MTProto usada pelo roteador.
type mtprotoOps interface {
	EditMessage(ctx context.Context, userID int64, req mtproto.EditRequest) error
	EditCaption(ctx context.Context, userID int64, req mtproto.EditRequest) error
	SendMessage(ctx context.Context, userID int64, req mtproto.SendRequest) error
	EditReplyMarkup(ctx context.Context, userID, chatID int64, messageID int, kb *mtproto.InlineKeyboardMarkup) error
	SetReaction(ctx context.Context, userID, chatID int64, messageID int, emoji string) error

	EditMessageWithSession(ctx context.Context, sessionData []byte, accountID string, req mtproto.EditRequest) error
	EditCaptionWithSession(ctx context.Context, sessionData []byte, accountID string, req mtproto.EditRequest) error
	SendMessageWithSession(ctx context.Context, sessionData []byte, accountID string, req mtproto.SendRequest) error
	EditReplyMarkupWithSession(ctx context.Context, sessionData []byte, accountID string, chatID int64, messageID int, kb *mtproto.InlineKeyboardMarkup) error
	SetReactionWithSession(ctx context.Context, sessionData []byte, accountID string, chatID int64, messageID int, emoji string) error
}

// RoutedSender escolhe por canal: conta conectada do dono → MTProto próprio;
// premium → conta admin; senão → Bot API.
type RoutedSender struct {
	Fallback channelpost.NewPackSender
	MTProto  mtprotoOps
	Owners   OwnerResolver
	Sessions SessionChecker
	Admin    AdminSessionProvider
	Premium  PremiumChecker
}

var (
	_ channelpost.Sender         = (*RoutedSender)(nil)
	_ channelpost.NewPackSender  = (*RoutedSender)(nil)
	_ channelpost.SeparatorGuard = (*RoutedSender)(nil)
)

// NewRoutedSender monta o roteador. mt pode ser nil (sempre Bot API).
func NewRoutedSender(
	fallback channelpost.NewPackSender,
	mt *mtproto.Executor,
	owners OwnerResolver,
	sessions SessionChecker,
	admin AdminSessionProvider,
	premium PremiumChecker,
) *RoutedSender {
	r := &RoutedSender{
		Fallback: fallback,
		Owners:   owners,
		Sessions: sessions,
		Admin:    admin,
		Premium:  premium,
	}
	if mt != nil {
		r.MTProto = mt
	}
	return r
}

// route decide o caminho para um chat.
func (s *RoutedSender) route(ctx context.Context, chatID int64) (ownerID int64, useUser, useAdmin bool, adminSession []byte, adminID string) {
	if s.MTProto == nil || s.Owners == nil {
		return 0, false, false, nil, ""
	}

	owner, ok, err := s.Owners.GetOwnerID(ctx, chatID)
	if err != nil || !ok {
		return 0, false, false, nil, ""
	}

	if s.Sessions != nil && s.Sessions.HasActiveAccount(ctx, owner) {
		return owner, true, false, nil, ""
	}

	if s.Premium != nil && s.Admin != nil && s.Premium(ctx, owner) {
		session, id, err := s.Admin.AdminSession(ctx)
		if err == nil && len(session) > 0 {
			return owner, false, true, session, id
		}
	}

	return owner, false, false, nil, ""
}

func convertKeyboard(kb *channelpost.Keyboard) *mtproto.InlineKeyboardMarkup {
	if kb == nil {
		return nil
	}
	out := &mtproto.InlineKeyboardMarkup{InlineKeyboard: make([][]mtproto.InlineKeyboardButton, 0, len(kb.Rows))}
	for _, row := range kb.Rows {
		line := make([]mtproto.InlineKeyboardButton, 0, len(row))
		for _, b := range row {
			line = append(line, mtproto.InlineKeyboardButton{Text: b.Label, URL: b.URL, CallbackData: b.CallbackData})
		}
		out.InlineKeyboard = append(out.InlineKeyboard, line)
	}
	return out
}

func (s *RoutedSender) EditMessage(ctx context.Context, req channelpost.EditMessageRequest) error {
	owner, useUser, useAdmin, session, id := s.route(ctx, req.ChatID)
	mtReq := mtproto.EditRequest{
		ChatID:             req.ChatID,
		MessageID:          req.MessageID,
		Text:               req.Text,
		EntitiesJSON:       req.EntitiesJSON,
		Keyboard:           convertKeyboard(req.Keyboard),
		DisableLinkPreview: req.DisableLinkPreview,
	}

	if useUser {
		return s.MTProto.EditMessage(ctx, owner, mtReq)
	}
	if useAdmin {
		return s.MTProto.EditMessageWithSession(ctx, session, id, mtReq)
	}
	return s.Fallback.EditMessage(ctx, req)
}

func (s *RoutedSender) EditCaption(ctx context.Context, req channelpost.EditCaptionRequest) error {
	owner, useUser, useAdmin, session, id := s.route(ctx, req.ChatID)
	mtReq := mtproto.EditRequest{
		ChatID:       req.ChatID,
		MessageID:    req.MessageID,
		Text:         req.Caption,
		EntitiesJSON: req.EntitiesJSON,
		Keyboard:     convertKeyboard(req.Keyboard),
	}

	if useUser {
		return s.MTProto.EditCaption(ctx, owner, mtReq)
	}
	if useAdmin {
		return s.MTProto.EditCaptionWithSession(ctx, session, id, mtReq)
	}
	return s.Fallback.EditCaption(ctx, req)
}

func (s *RoutedSender) EditReplyMarkup(ctx context.Context, req channelpost.EditMarkupRequest) error {
	owner, useUser, useAdmin, session, id := s.route(ctx, req.ChatID)
	kb := convertKeyboard(req.Keyboard)

	if useUser {
		return s.MTProto.EditReplyMarkup(ctx, owner, req.ChatID, req.MessageID, kb)
	}
	if useAdmin {
		return s.MTProto.EditReplyMarkupWithSession(ctx, session, id, req.ChatID, req.MessageID, kb)
	}
	return s.Fallback.EditReplyMarkup(ctx, req)
}

func (s *RoutedSender) SendMessage(ctx context.Context, req channelpost.MessageRequest) (int, error) {
	owner, useUser, useAdmin, session, id := s.route(ctx, req.ChatID)
	mtReq := mtproto.SendRequest{
		ChatID:   req.ChatID,
		Text:     req.Text,
		Keyboard: convertKeyboard(req.Keyboard),
	}

	if useUser {
		return 0, s.MTProto.SendMessage(ctx, owner, mtReq)
	}
	if useAdmin {
		return 0, s.MTProto.SendMessageWithSession(ctx, session, id, mtReq)
	}
	return s.Fallback.SendMessage(ctx, req)
}

func (s *RoutedSender) SetReaction(ctx context.Context, req channelpost.ReactionRequest) error {
	owner, useUser, useAdmin, session, id := s.route(ctx, req.ChatID)

	if useUser {
		return s.MTProto.SetReaction(ctx, owner, req.ChatID, req.MessageID, req.Emoji)
	}
	if useAdmin {
		return s.MTProto.SetReactionWithSession(ctx, session, id, req.ChatID, req.MessageID, req.Emoji)
	}
	return s.Fallback.SetReaction(ctx, req)
}

// Operações sem equivalente MTProto momentâneo delegam para a Bot API.

func (s *RoutedSender) SendSeparator(ctx context.Context, req channelpost.SeparatorRequest) error {
	return s.Fallback.SendSeparator(ctx, req)
}

func (s *RoutedSender) SendMedia(ctx context.Context, req channelpost.MediaMessageRequest) (int, error) {
	return s.Fallback.SendMedia(ctx, req)
}

func (s *RoutedSender) DeleteMessage(ctx context.Context, chatID int64, messageID int) error {
	return s.Fallback.DeleteMessage(ctx, chatID, messageID)
}

func (s *RoutedSender) GetStickerSet(ctx context.Context, name string) (*channelpost.StickerSet, error) {
	return s.Fallback.GetStickerSet(ctx, name)
}

// RecentlySent delega para o fallback (guarda de separador do Bot API sender).
func (s *RoutedSender) RecentlySent(channelID int64, within time.Duration) bool {
	if guard, ok := s.Fallback.(channelpost.SeparatorGuard); ok {
		return guard.RecentlySent(channelID, within)
	}
	return false
}
