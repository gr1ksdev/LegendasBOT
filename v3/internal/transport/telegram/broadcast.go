package telegram

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/PaulSonOfLars/gotgbot/v2"

	"github.com/leirbagxis/FreddyBot/v3/internal/domains/broadcast"
	"github.com/leirbagxis/FreddyBot/v3/internal/domains/channelpost"
)

// AdminGate verifica permissão administrativa do usuário.
type AdminGate interface {
	IsAdmin(ctx context.Context, userID int64) bool
}

func (h *Handlers) requireAdmin(ctx context.Context, msg *gotgbot.Message) (bool, error) {
	if msg.Chat.Type != "private" || msg.From == nil {
		return false, nil
	}
	if h.AdminGate != nil && h.AdminGate.IsAdmin(ctx, msg.From.Id) {
		return true, nil
	}
	err := h.sendText(ctx, msg.Chat.Id, "❌ Acesso restrito a administradores.")
	return false, err
}

// NoticeUsers enfileira um aviso para todos os usuários (/notice <texto>).
func (h *Handlers) NoticeUsers(ctx context.Context, msg *gotgbot.Message) error {
	admin, err := h.requireAdmin(ctx, msg)
	if err != nil || !admin {
		return err
	}
	text := strings.TrimSpace(commandArgs(msg.Text))
	if text == "" {
		return h.sendText(ctx, msg.Chat.Id, "❌ Uso: /notice <mensagem>")
	}
	return h.enqueueBroadcast(ctx, msg, broadcast.JobInput{
		Audience: broadcast.AudienceUsers,
		Message:  broadcast.Message{Text: text},
	})
}

// NoticeChannels enfileira o aviso público para todos os canais (/publi).
func (h *Handlers) NoticeChannels(ctx context.Context, msg *gotgbot.Message) error {
	admin, err := h.requireAdmin(ctx, msg)
	if err != nil || !admin {
		return err
	}

	text := strings.TrimSpace(commandArgs(msg.Text))
	var buttons []broadcast.Button
	if text == "" {
		rendered, rows, err := h.Messages.Render("publi", map[string]string{"botUsername": h.BotUsername})
		if err != nil {
			return err
		}
		text = rendered
		for _, row := range rows {
			for _, b := range row {
				buttons = append(buttons, broadcast.Button{Label: b.Text, URL: b.URL, CallbackData: b.CallbackData, Style: b.Style})
			}
		}
	}

	return h.enqueueBroadcast(ctx, msg, broadcast.JobInput{
		Audience: broadcast.AudienceChannels,
		Message:  broadcast.Message{Text: text, Buttons: buttons},
	})
}

// ReplyBroadcast enfileira o conteúdo da mensagem respondida (/allusers, /allchannels).
func (h *Handlers) ReplyBroadcast(ctx context.Context, msg *gotgbot.Message, audience string) error {
	admin, err := h.requireAdmin(ctx, msg)
	if err != nil || !admin {
		return err
	}
	if msg.ReplyToMessage == nil {
		return h.sendText(ctx, msg.Chat.Id, "❌ Responda a uma mensagem para enviar o aviso.")
	}

	return h.enqueueBroadcast(ctx, msg, broadcast.JobInput{
		Audience: audience,
		Message:  messageFromTelegram(msg.ReplyToMessage),
	})
}

// SendToID envia uma mensagem para um ID específico (/send <id>\n<mensagem>).
func (h *Handlers) SendToID(ctx context.Context, msg *gotgbot.Message) error {
	admin, err := h.requireAdmin(ctx, msg)
	if err != nil || !admin {
		return err
	}

	lines := strings.Split(msg.Text, "\n")
	if len(lines) < 2 {
		return h.sendText(ctx, msg.Chat.Id, "❌ Uso inválido. Envie no formato:\n/send <id>\n<mensagem>")
	}

	idStr := strings.TrimSpace(commandArgs(lines[0]))
	targetID, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || targetID == 0 {
		return h.sendText(ctx, msg.Chat.Id, "❌ ID inválido.")
	}

	text := strings.TrimSpace(strings.Join(lines[1:], "\n"))
	if text == "" {
		return h.sendText(ctx, msg.Chat.Id, "❌ Mensagem vazia.")
	}

	return h.enqueueBroadcast(ctx, msg, broadcast.JobInput{
		Audience: broadcast.AudienceSingle,
		TargetID: targetID,
		Message:  broadcast.Message{Text: text},
	})
}

func (h *Handlers) enqueueBroadcast(ctx context.Context, msg *gotgbot.Message, in broadcast.JobInput) error {
	if h.Broadcast == nil {
		return h.sendText(ctx, msg.Chat.Id, "❌ Broadcast não configurado neste ambiente.")
	}

	job, err := h.Broadcast.Enqueue(ctx, msg.From.Id, in)
	if err != nil {
		return h.sendText(ctx, msg.Chat.Id, "❌ "+err.Error())
	}

	return h.sendText(ctx, msg.Chat.Id, fmt.Sprintf(
		"📨 Broadcast enfileirado para <b>%d</b> destinatário(s).\nJob: <code>%s</code>",
		job.Total, job.ID,
	))
}

// messageFromTelegram converte uma mensagem do Telegram para o broadcast.
func messageFromTelegram(m *gotgbot.Message) broadcast.Message {
	text := m.Text
	entities := m.Entities
	if text == "" {
		text = m.Caption
		entities = m.CaptionEntities
	}

	mediaType, fileID := mediaFromMessage(m)
	return broadcast.Message{
		Text:         text,
		EntitiesJSON: channelpost.EntitiesToJSON(entitiesFromGotgbot(entities)),
		MediaType:    mediaType,
		MediaFileID:  fileID,
	}
}

// commandArgs devolve o texto após o primeiro token ("/notice oi" -> "oi").
func commandArgs(text string) string {
	text = strings.TrimSpace(text)
	_, rest, ok := strings.Cut(text, " ")
	if !ok {
		return ""
	}
	return strings.TrimSpace(rest)
}
