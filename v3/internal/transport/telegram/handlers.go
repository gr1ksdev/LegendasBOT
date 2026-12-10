package telegram

import (
	"context"
	"strconv"
	"strings"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"go.uber.org/zap"

	"github.com/leirbagxis/FreddyBot/v3/internal/domains/broadcast"
	"github.com/leirbagxis/FreddyBot/v3/internal/domains/channelpost"
	"github.com/leirbagxis/FreddyBot/v3/internal/domains/channels"
	"github.com/leirbagxis/FreddyBot/v3/internal/domains/postbuilder"
	"github.com/leirbagxis/FreddyBot/v3/internal/domains/scheduling"
	"github.com/leirbagxis/FreddyBot/v3/internal/domains/subscriptions"
	"github.com/leirbagxis/FreddyBot/v3/internal/domains/users"
)

const parseHTML = "HTML"

// Handlers processa os updates de conversa do bot (comandos, callbacks,
// entrada/saída de canais).
type Handlers struct {
	Bot           *gotgbot.Bot
	Messages      *Messages
	Channels      *channels.Service
	ChannelRead   channelpost.ChannelProvider
	Users         *users.Repository
	PostBuilder   *postbuilder.Service
	Executor      channelpost.NewPackSender
	Scheduler     *scheduling.ScheduledRepository
	ScheduleQueue scheduling.Queue
	Subscriptions *subscriptions.Service
	BasePrice     func(ctx context.Context) int
	Broadcast     *broadcast.Service
	AdminGate     AdminGate
	Sessions      *Sessions
	Log           *zap.Logger

	BotID       int64
	BotUsername string
	MiniAppURL  string

	GlobalDefaultCaption string
	GlobalNewPackCaption string
}

// StartCommand responde /start no privado.
func (h *Handlers) StartCommand(ctx context.Context, msg *gotgbot.Message) error {
	if msg.Chat.Type != "private" {
		return nil
	}

	var firstName string
	if msg.From != nil {
		firstName = msg.From.FirstName
	}
	text, buttons, err := h.Messages.Render("start", map[string]string{
		"firstName":   firstName,
		"botUsername": h.BotUsername,
	})
	if err != nil {
		return err
	}

	_, err = h.Bot.SendMessageWithContext(ctx, msg.Chat.Id, text, &gotgbot.SendMessageOpts{
		ParseMode:   parseHTML,
		ReplyMarkup: ButtonsToKeyboard(buttons),
	})
	return err
}

// PrivateMessage roteia mensagens do privado entre os fluxos ativos:
// entrada do Post Builder (texto/mídia) e, por último, transferência de canal.
func (h *Handlers) PrivateMessage(ctx context.Context, msg *gotgbot.Message) error {
	if msg.From == nil {
		return nil
	}

	if msg.Text != "" {
		if handled, err := h.PostBuilderText(ctx, msg); handled || err != nil {
			return err
		}
		return h.TextMessage(ctx, msg)
	}
	return h.PostBuilderMedia(ctx, msg)
}

// StartPostBuilder abre o builder no privado (/pb).
func (h *Handlers) StartPostBuilder(ctx context.Context, msg *gotgbot.Message) error {
	if msg.Chat.Type != "private" || msg.From == nil {
		return nil
	}
	session, err := h.PostBuilder.Start(ctx, msg.From.Id)
	if err != nil {
		return err
	}
	return h.sendPostBuilderMenu(ctx, msg.Chat.Id, session)
}

// TextMessage trata texto livre no privado: hoje, o ID do novo dono durante a
// transferência de um canal.
func (h *Handlers) TextMessage(ctx context.Context, msg *gotgbot.Message) error {
	if msg.Chat.Type != "private" || msg.From == nil || msg.Text == "" {
		return nil
	}

	channelID, waiting := h.Sessions.TakeAwaitingTransfer(ctx, msg.From.Id)
	if !waiting {
		return nil
	}

	newOwnerID, err := strconv.ParseInt(strings.TrimSpace(msg.Text), 10, 64)
	if err != nil || newOwnerID <= 0 {
		_, sendErr := h.Bot.SendMessageWithContext(ctx, msg.Chat.Id,
			"❌ ID de usuário inválido! Tente novamente com um ID válido.",
			&gotgbot.SendMessageOpts{ReplyParameters: &gotgbot.ReplyParameters{MessageId: msg.MessageId}})
		return sendErr
	}

	ch, err := h.ChannelRead.GetChannel(ctx, channelID)
	if err != nil || ch == nil || ch.OwnerID != msg.From.Id {
		return h.reply(ctx, msg.Chat.Id, "notfound-message", nil)
	}

	target, err := h.Users.Get(ctx, newOwnerID)
	if err != nil || target == nil {
		return h.reply(ctx, msg.Chat.Id, "notfound-message", nil)
	}

	if err := h.Channels.Transfer(ctx, msg.From.Id, channelID, newOwnerID, false); err != nil {
		h.Log.Error("transferir canal", zap.Error(err))
		return h.reply(ctx, msg.Chat.Id, "notfound-message", nil)
	}

	if err := h.reply(ctx, msg.Chat.Id, "success-old-paccess-message", map[string]string{
		"channelName":  ch.Title,
		"channelId":    strconv.FormatInt(channelID, 10),
		"newOwnerName": target.FirstName,
		"newOwnerId":   strconv.FormatInt(newOwnerID, 10),
	}); err != nil {
		return err
	}

	return h.reply(ctx, newOwnerID, "success-new-paccess-message", map[string]string{
		"channelName": ch.Title,
		"channelId":   strconv.FormatInt(channelID, 10),
		"miniAppUrl":  h.MiniAppURL,
	})
}

// MyChatMember trata a adição do bot a um canal: se ainda não cadastrado,
// pergunta ao usuário que adicionou se pode vincular.
func (h *Handlers) MyChatMember(ctx context.Context, mc *gotgbot.ChatMemberUpdated) error {
	if mc.Chat.Type != "channel" {
		return nil
	}

	oldStatus := mc.OldChatMember.GetStatus()
	newStatus := mc.NewChatMember.GetStatus()
	added := (oldStatus == "left" || oldStatus == "kicked") && (newStatus == "administrator" || newStatus == "member")
	if !added {
		return nil
	}

	vars := map[string]string{
		"firstName":   mc.From.FirstName,
		"channelName": mc.Chat.Title,
		"channelId":   strconv.FormatInt(mc.Chat.Id, 10),
		"botId":       strconv.FormatInt(h.BotID, 10),
		"sessionKey":  strconv.FormatInt(mc.Chat.Id, 10),
	}

	if existing, err := h.ChannelRead.GetChannel(ctx, mc.Chat.Id); err == nil && existing != nil {
		return h.reply(ctx, mc.From.Id, "toadd-exist-channel", vars)
	}

	if newStatus != "administrator" {
		return h.reply(ctx, mc.From.Id, "toadd-notfound-permissions-message", vars)
	}

	if err := h.Sessions.SetPendingAdd(ctx, mc.Chat.Id, PendingAdd{
		ChannelID: mc.Chat.Id,
		OwnerID:   mc.From.Id,
		Title:     mc.Chat.Title,
		Username:  mc.Chat.Username,
	}); err != nil {
		return err
	}

	return h.reply(ctx, mc.From.Id, "toadd-require-message", vars)
}

// Callback trata os callbacks de conversa.
func (h *Handlers) Callback(ctx context.Context, cq *gotgbot.CallbackQuery) error {
	if strings.HasPrefix(cq.Data, "pb-") {
		return h.PostBuilderCallback(ctx, cq)
	}

	_, _ = h.Bot.AnswerCallbackQueryWithContext(ctx, cq.Id, &gotgbot.AnswerCallbackQueryOpts{})

	vars := map[string]string{
		"firstName":  cq.From.FirstName,
		"botId":      strconv.FormatInt(h.BotID, 10),
		"miniAppUrl": h.MiniAppURL,
	}

	if key, ok := strings.CutPrefix(cq.Data, "add-yes:"); ok {
		channelID, _ := strconv.ParseInt(key, 10, 64)
		pending, found := h.Sessions.TakePendingAdd(ctx, channelID)
		if !found || pending.OwnerID != cq.From.Id {
			return h.reply(ctx, cq.From.Id, "notfound-message", vars)
		}

		info := channels.ChannelInfo{
			ID:             pending.ChannelID,
			Title:          pending.Title,
			Username:       pending.Username,
			InviteURL:      inviteURL(pending.Username),
			NewPackCaption: h.GlobalNewPackCaption,
			DefaultCaption: strings.ReplaceAll(h.GlobalDefaultCaption, "{usernameBot}", h.BotUsername),
		}
		if err := h.Channels.Create(ctx, info, pending.OwnerID); err != nil {
			h.Log.Error("criar canal no callback", zap.Error(err))
			return h.reply(ctx, cq.From.Id, "toadd-exist-channel", vars)
		}
		return h.reply(ctx, cq.From.Id, "toadd-success-message", vars)
	}

	if key, ok := strings.CutPrefix(cq.Data, "add-not:"); ok {
		if channelID, err := strconv.ParseInt(key, 10, 64); err == nil {
			_, _ = h.Sessions.TakePendingAdd(ctx, channelID)
		}
		return h.reply(ctx, cq.From.Id, "toadd-cancel-message", vars)
	}

	if id, ok := strings.CutPrefix(cq.Data, "config:"); ok {
		channelID, err := strconv.ParseInt(id, 10, 64)
		if err != nil {
			return h.reply(ctx, cq.From.Id, "notfound-message", vars)
		}
		ch, err := h.ChannelRead.GetChannel(ctx, channelID)
		if err != nil || ch == nil || ch.OwnerID != cq.From.Id {
			return h.reply(ctx, cq.From.Id, "notfound-message", vars)
		}
		_ = h.Sessions.SetSelectedChannel(ctx, cq.From.Id, channelID)
		vars["title"] = ch.Title
		vars["channelId"] = id
		vars["webAppUrl"] = h.MiniAppURL
		return h.reply(ctx, cq.From.Id, "config-channel", vars)
	}

	if cq.Data == "paccess-info" {
		channelID, ok := h.Sessions.GetSelectedChannel(ctx, cq.From.Id)
		if !ok {
			return h.reply(ctx, cq.From.Id, "notfound-message", vars)
		}
		ch, err := h.ChannelRead.GetChannel(ctx, channelID)
		if err != nil || ch == nil || ch.OwnerID != cq.From.Id {
			return h.reply(ctx, cq.From.Id, "notfound-message", vars)
		}
		vars["channelId"] = strconv.FormatInt(channelID, 10)
		return h.reply(ctx, cq.From.Id, "ask-paccess-message", vars)
	}

	if cq.Data == "transfer" {
		channelID, ok := h.Sessions.GetSelectedChannel(ctx, cq.From.Id)
		if !ok {
			return h.reply(ctx, cq.From.Id, "notfound-message", vars)
		}
		ch, err := h.ChannelRead.GetChannel(ctx, channelID)
		if err != nil || ch == nil || ch.OwnerID != cq.From.Id {
			return h.reply(ctx, cq.From.Id, "notfound-message", vars)
		}
		if err := h.Sessions.SetAwaitingTransfer(ctx, cq.From.Id, channelID); err != nil {
			return err
		}
		vars["channelName"] = ch.Title
		vars["channelId"] = strconv.FormatInt(channelID, 10)
		vars["ownerId"] = strconv.FormatInt(cq.From.Id, 10)
		vars["ownerName"] = cq.From.FirstName
		return h.reply(ctx, cq.From.Id, "require-paccess-message", vars)
	}

	if key, ok := strings.CutPrefix(cq.Data, "accept-claim:"); ok {
		session, found := h.Sessions.TakeClaim(ctx, key)
		if !found {
			return h.reply(ctx, cq.From.Id, "notfound-message", vars)
		}
		if err := h.Channels.Transfer(ctx, session.OwnerID, session.ChannelID, session.NewOwnerID, false); err != nil {
			h.Log.Error("transferir canal no claim", zap.Error(err))
			return h.reply(ctx, cq.From.Id, "notfound-message", vars)
		}

		vars["channelId"] = strconv.FormatInt(session.ChannelID, 10)
		if ch, err := h.ChannelRead.GetChannel(ctx, session.ChannelID); err == nil && ch != nil {
			vars["channelName"] = ch.Title
		}
		return h.reply(ctx, cq.From.Id, "success-new-paccess-message", vars)
	}

	if cq.Data == "start" {
		text, buttons, err := h.Messages.Render("start", map[string]string{
			"firstName":   cq.From.FirstName,
			"botUsername": h.BotUsername,
		})
		if err != nil {
			return err
		}
		_, err = h.Bot.SendMessageWithContext(ctx, cq.From.Id, text, &gotgbot.SendMessageOpts{
			ParseMode:   parseHTML,
			ReplyMarkup: ButtonsToKeyboard(buttons),
		})
		return err
	}

	return nil
}

func (h *Handlers) reply(ctx context.Context, chatID int64, name string, vars map[string]string) error {
	text, buttons, err := h.Messages.Render(name, vars)
	if err != nil {
		return err
	}
	_, err = h.Bot.SendMessageWithContext(ctx, chatID, text, &gotgbot.SendMessageOpts{
		ParseMode:   parseHTML,
		ReplyMarkup: ButtonsToKeyboard(buttons),
	})
	return err
}

func inviteURL(username string) string {
	if username == "" {
		return ""
	}
	return "https://t.me/" + username
}
