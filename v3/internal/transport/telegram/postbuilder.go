package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"go.uber.org/zap"

	"github.com/leirbagxis/FreddyBot/v3/internal/domains/channelpost"
	"github.com/leirbagxis/FreddyBot/v3/internal/domains/postbuilder"
	"github.com/leirbagxis/FreddyBot/v3/internal/domains/scheduling"
)

const pbMenuText = "<b>🧩 Post Builder</b>\n\nMonte seu post com mídia, texto, botões e reações."

// PostBuilderCallback trata as ações pb-*.
func (h *Handlers) PostBuilderCallback(ctx context.Context, cq *gotgbot.CallbackQuery) error {
	_, _ = h.Bot.AnswerCallbackQueryWithContext(ctx, cq.Id, &gotgbot.AnswerCallbackQueryOpts{})

	userID := cq.From.Id
	chatID := cq.From.Id
	data := cq.Data

	switch {
	case data == "pb-start" || data == "pb-menu":
		session, err := h.PostBuilder.Start(ctx, userID)
		if err != nil {
			return err
		}
		return h.sendPostBuilderMenu(ctx, chatID, session)

	case data == "pb-title" || data == "pb-body" || data == "pb-footer":
		field := postbuilder.Field(strings.TrimPrefix(data, "pb-"))
		if _, err := h.PostBuilder.BeginText(ctx, userID, field); err != nil {
			return h.postBuilderError(ctx, chatID, err)
		}
		name := map[postbuilder.Field]string{
			postbuilder.FieldTitle:  "título",
			postbuilder.FieldBody:   "corpo",
			postbuilder.FieldFooter: "rodapé",
		}[field]
		return h.sendText(ctx, chatID, fmt.Sprintf("✏️ Envie o <b>%s</b> do post:", name))

	case data == "pb-media":
		if _, err := h.PostBuilder.BeginMedia(ctx, userID); err != nil {
			return h.postBuilderError(ctx, chatID, err)
		}
		return h.sendText(ctx, chatID, "🖼 Envie a <b>mídia</b> do post (foto, vídeo, gif, documento ou áudio):")

	case data == "pb-reactions":
		if _, err := h.PostBuilder.BeginReactions(ctx, userID); err != nil {
			return h.postBuilderError(ctx, chatID, err)
		}
		return h.sendText(ctx, chatID, "🎭 Envie as <b>reações</b> separadas por espaço ou vírgula (ex.: 🔥 ❤️ 👀):")

	case data == "pb-add-button":
		if _, err := h.PostBuilder.BeginButton(ctx, userID); err != nil {
			return h.postBuilderError(ctx, chatID, err)
		}
		return h.sendText(ctx, chatID, "🔗 Envie o <b>texto</b> do botão:")

	case strings.HasPrefix(data, "pb-del-button:"):
		index, _ := strconv.Atoi(strings.TrimPrefix(data, "pb-del-button:"))
		session, err := h.PostBuilder.RemoveButton(ctx, userID, index)
		if err != nil {
			return h.postBuilderError(ctx, chatID, err)
		}
		return h.sendPostBuilderMenu(ctx, chatID, session)

	case data == "pb-clear":
		session, err := h.PostBuilder.Start(ctx, userID)
		if err != nil {
			return err
		}
		return h.sendPostBuilderMenu(ctx, chatID, session)

	case data == "pb-cancel":
		if err := h.PostBuilder.Cancel(ctx, userID); err != nil {
			return err
		}
		return h.sendText(ctx, chatID, "❌ Post Builder cancelado.")

	case data == "pb-preview":
		session, err := h.PostBuilder.Get(ctx, userID)
		if err != nil || session == nil {
			return h.postBuilderError(ctx, chatID, postbuilder.ErrNoSession)
		}
		return h.sendPostBuilderPreview(ctx, chatID, session)

	case data == "pb-save-template":
		if _, err := h.PostBuilder.BeginTemplateName(ctx, userID); err != nil {
			return h.postBuilderError(ctx, chatID, err)
		}
		return h.sendText(ctx, chatID, "💾 Envie um <b>nome</b> para salvar o template:")

	case data == "pb-templates":
		return h.sendTemplateList(ctx, chatID, userID)

	case strings.HasPrefix(data, "pb-load-template:"):
		session, err := h.PostBuilder.LoadTemplate(ctx, userID, strings.TrimPrefix(data, "pb-load-template:"))
		if err != nil {
			return h.postBuilderError(ctx, chatID, err)
		}
		return h.sendPostBuilderMenu(ctx, chatID, session)

	case strings.HasPrefix(data, "pb-del-template:"):
		if err := h.PostBuilder.DeleteTemplate(ctx, userID, strings.TrimPrefix(data, "pb-del-template:")); err != nil {
			_ = h.sendText(ctx, chatID, "❌ "+err.Error())
		}
		return h.sendTemplateList(ctx, chatID, userID)

	case data == "pb-send":
		return h.sendChannelPicker(ctx, chatID, userID, "pb-send-to:")

	case strings.HasPrefix(data, "pb-send-to:"):
		channelID, err := strconv.ParseInt(strings.TrimPrefix(data, "pb-send-to:"), 10, 64)
		if err != nil {
			return h.sendText(ctx, chatID, "❌ Canal inválido.")
		}
		return h.sendPostToChannel(ctx, chatID, userID, channelID)

	case data == "pb-schedule":
		return h.sendChannelPicker(ctx, chatID, userID, "pb-schedule-to:")

	case strings.HasPrefix(data, "pb-schedule-to:"):
		channelID, err := strconv.ParseInt(strings.TrimPrefix(data, "pb-schedule-to:"), 10, 64)
		if err != nil {
			return h.sendText(ctx, chatID, "❌ Canal inválido.")
		}
		if _, err := h.PostBuilder.BeginScheduleTime(ctx, userID, channelID); err != nil {
			return h.postBuilderError(ctx, chatID, err)
		}
		return h.sendText(ctx, chatID, "🗓 Envie a <b>data e hora</b> do agendamento (ex.: <code>25/12/2026 18:30</code>):")
	}

	return nil
}

// sendTemplateList mostra os templates salvos com carregar/excluir.
func (h *Handlers) sendTemplateList(ctx context.Context, chatID, userID int64) error {
	templates, err := h.PostBuilder.ListTemplates(ctx, userID)
	if err != nil {
		return err
	}
	if len(templates) == 0 {
		return h.sendText(ctx, chatID, "📂 Nenhum template salvo ainda.")
	}

	rows := make([][]gotgbot.InlineKeyboardButton, 0, len(templates))
	for _, tpl := range templates {
		rows = append(rows, []gotgbot.InlineKeyboardButton{
			{Text: "📂 " + tpl.Name, CallbackData: "pb-load-template:" + tpl.ID},
			{Text: "🗑", CallbackData: "pb-del-template:" + tpl.ID},
		})
	}

	_, err = h.Bot.SendMessageWithContext(ctx, chatID, "📂 <b>Seus templates</b>", &gotgbot.SendMessageOpts{
		ParseMode:   parseHTML,
		ReplyMarkup: gotgbot.InlineKeyboardMarkup{InlineKeyboard: rows},
	})
	return err
}

// sendChannelPicker lista os canais do usuário para envio/agendamento.
func (h *Handlers) sendChannelPicker(ctx context.Context, chatID, userID int64, callbackPrefix string) error {
	list, err := h.Channels.ListByOwner(ctx, userID)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		return h.sendText(ctx, chatID, "📢 Você não tem canais vinculados.")
	}

	rows := make([][]gotgbot.InlineKeyboardButton, 0, len(list))
	for _, ch := range list {
		rows = append(rows, []gotgbot.InlineKeyboardButton{
			{Text: "📢 " + ch.Title, CallbackData: fmt.Sprintf("%s%d", callbackPrefix, ch.ID)},
		})
	}

	_, err = h.Bot.SendMessageWithContext(ctx, chatID, "📤 <b>Enviar para qual canal?</b>", &gotgbot.SendMessageOpts{
		ParseMode:   parseHTML,
		ReplyMarkup: gotgbot.InlineKeyboardMarkup{InlineKeyboard: rows},
	})
	return err
}

// sendPostToChannel envia o rascunho atual para o canal escolhido.
func (h *Handlers) sendPostToChannel(ctx context.Context, chatID, userID, channelID int64) error {
	session, err := h.PostBuilder.Get(ctx, userID)
	if err != nil {
		return err
	}
	if session == nil {
		return h.postBuilderError(ctx, chatID, postbuilder.ErrNoSession)
	}

	preview := h.PostBuilder.Preview(session)
	if preview.Empty() {
		return h.sendText(ctx, chatID, "❌ O post está vazio.")
	}

	var keyboard *channelpost.Keyboard
	if len(preview.Buttons) > 0 {
		keyboard = &channelpost.Keyboard{}
		for _, b := range preview.Buttons {
			keyboard.Rows = append(keyboard.Rows, []channelpost.KeyboardButton{{Label: b.Text, URL: b.URL}})
		}
	}

	if preview.MediaFileID != "" {
		_, err = h.Executor.SendMedia(ctx, channelpost.MediaMessageRequest{
			ChatID:      channelID,
			MediaType:   preview.MediaType,
			MediaFileID: preview.MediaFileID,
			Caption:     preview.Text,
			ParseMode:   parseHTML,
			Keyboard:    keyboard,
		})
	} else {
		_, err = h.Executor.SendMessage(ctx, channelpost.MessageRequest{
			ChatID:    channelID,
			Text:      preview.Text,
			ParseMode: parseHTML,
			Keyboard:  keyboard,
		})
	}
	if err != nil {
		return h.sendText(ctx, chatID, "❌ Falha ao enviar: "+err.Error())
	}
	return h.sendText(ctx, chatID, "✅ Post enviado ao canal.")
}

// PostBuilderText consome texto quando a sessão está esperando entrada.
func (h *Handlers) PostBuilderText(ctx context.Context, msg *gotgbot.Message) (bool, error) {
	session, err := h.PostBuilder.Get(ctx, msg.From.Id)
	if err != nil || session == nil {
		return false, err
	}

	if session.Step == postbuilder.StepScheduleTime {
		return true, h.schedulePost(ctx, msg, session)
	}

	switch session.Step {
	case postbuilder.StepTitle, postbuilder.StepBody, postbuilder.StepFooter,
		postbuilder.StepButton, postbuilder.StepButtonURL, postbuilder.StepReactions,
		postbuilder.StepTemplateName:
	default:
		return false, nil
	}

	session, err = h.PostBuilder.InputText(ctx, msg.From.Id, msg.Text)
	if err != nil {
		_ = h.sendText(ctx, msg.Chat.Id, "❌ "+err.Error())
		return true, nil
	}

	if session.Step == postbuilder.StepButtonURL {
		return true, h.sendText(ctx, msg.Chat.Id, "Agora envie a <b>URL</b> do botão (@canal, t.me/canal ou link):")
	}
	return true, h.sendPostBuilderMenu(ctx, msg.Chat.Id, session)
}

// PostBuilderMedia consome uma mídia quando a sessão está na etapa de mídia.
func (h *Handlers) PostBuilderMedia(ctx context.Context, msg *gotgbot.Message) error {
	session, err := h.PostBuilder.Get(ctx, msg.From.Id)
	if err != nil || session == nil || session.Step != postbuilder.StepMedia {
		return err
	}

	mediaType, fileID := mediaFromMessage(msg)
	if fileID == "" {
		return nil
	}

	session, err = h.PostBuilder.InputMedia(ctx, msg.From.Id, mediaType, fileID)
	if err != nil {
		return err
	}
	return h.sendPostBuilderMenu(ctx, msg.Chat.Id, session)
}

func mediaFromMessage(msg *gotgbot.Message) (mediaType, fileID string) {
	switch {
	case len(msg.Photo) > 0:
		return "photo", msg.Photo[len(msg.Photo)-1].FileId
	case msg.Video != nil:
		return "video", msg.Video.FileId
	case msg.Animation != nil:
		return "animation", msg.Animation.FileId
	case msg.Document != nil:
		return "document", msg.Document.FileId
	case msg.Audio != nil:
		return "audio", msg.Audio.FileId
	default:
		return "", ""
	}
}

func (h *Handlers) sendPostBuilderMenu(ctx context.Context, chatID int64, session *postbuilder.Session) error {
	preview := h.PostBuilder.Preview(session)

	text := pbMenuText
	if !preview.Empty() {
		text += "\n\n<b>Rascunho atual:</b>\n" + preview.Text
		if session.Post.MediaFileID != "" {
			text += fmt.Sprintf("\n🖼 mídia: %s", session.Post.MediaType)
		}
		if len(session.Post.Reactions) > 0 {
			text += "\n🎭 " + strings.Join(session.Post.Reactions, " ")
		}
	}

	_, err := h.Bot.SendMessageWithContext(ctx, chatID, text, &gotgbot.SendMessageOpts{
		ParseMode:   parseHTML,
		ReplyMarkup: postBuilderMenuKeyboard(session),
	})
	return err
}

func postBuilderMenuKeyboard(session *postbuilder.Session) gotgbot.InlineKeyboardMarkup {
	btn := func(text, data string) gotgbot.InlineKeyboardButton {
		return gotgbot.InlineKeyboardButton{Text: text, CallbackData: data}
	}

	rows := [][]gotgbot.InlineKeyboardButton{
		{btn("🖼 Mídia", "pb-media"), btn("✏️ Título", "pb-title")},
		{btn("📝 Corpo", "pb-body"), btn("🔻 Rodapé", "pb-footer")},
		{btn("🎭 Reações", "pb-reactions"), btn("🔗 Adicionar Botão", "pb-add-button")},
		{btn("📤 Enviar", "pb-send"), btn("🗓 Agendar", "pb-schedule")},
		{btn("💾 Salvar", "pb-save-template"), btn("📂 Templates", "pb-templates")},
		{btn("👀 Preview", "pb-preview"), btn("🧹 Limpar", "pb-clear")},
		{btn("❌ Cancelar", "pb-cancel")},
	}

	for i, b := range session.Post.Buttons {
		rows = append(rows, []gotgbot.InlineKeyboardButton{
			btn(fmt.Sprintf("🗑 %s", b.Text), fmt.Sprintf("pb-del-button:%d", i)),
		})
	}

	return gotgbot.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func (h *Handlers) sendPostBuilderPreview(ctx context.Context, chatID int64, session *postbuilder.Session) error {
	preview := h.PostBuilder.Preview(session)
	if preview.Empty() {
		return h.sendText(ctx, chatID, "👀 Nada para pré-visualizar ainda.")
	}

	var b strings.Builder
	b.WriteString("<b>👀 Preview</b>\n\n")
	b.WriteString(preview.Text)
	if preview.MediaFileID != "" {
		b.WriteString(fmt.Sprintf("\n\n🖼 mídia: %s", preview.MediaType))
	}
	if len(preview.Buttons) > 0 {
		b.WriteString("\n\n🔗 Botões:")
		for _, btn := range preview.Buttons {
			b.WriteString(fmt.Sprintf("\n• %s → %s", btn.Text, btn.URL))
		}
	}
	if len(preview.Reactions) > 0 {
		b.WriteString("\n🎭 " + strings.Join(preview.Reactions, " "))
	}
	return h.sendText(ctx, chatID, b.String())
}

// schedulePost grava o agendamento e o adiciona à fila.
func (h *Handlers) schedulePost(ctx context.Context, msg *gotgbot.Message, session *postbuilder.Session) error {
	at, err := scheduling.ParseWhen(strings.TrimSpace(msg.Text), brazilLocation())
	if err != nil {
		return h.sendText(ctx, msg.Chat.Id, "❌ "+err.Error())
	}

	payload, err := json.Marshal(session.Post)
	if err != nil {
		return err
	}

	id, err := h.Scheduler.Insert(ctx, scheduling.NewPost{
		ChannelID: session.ScheduleChannelID,
		OwnerID:   msg.From.Id,
		Payload:   payload,
		At:        at,
	})
	if err != nil {
		return h.sendText(ctx, msg.Chat.Id, "❌ Falha ao agendar: "+err.Error())
	}
	if err := h.ScheduleQueue.Add(ctx, id, at); err != nil {
		h.Log.Error("adicionar à fila do agendamento", zap.Error(err))
	}
	if _, err := h.PostBuilder.ResetStep(ctx, msg.From.Id); err != nil {
		return err
	}
	return h.sendText(ctx, msg.Chat.Id, fmt.Sprintf("✅ Post agendado para %s", at.Format("02/01/2006 15:04")))
}

// brazilLocation devolve o fuso de Brasília com fallback fixo UTC-3.
func brazilLocation() *time.Location {
	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		return time.FixedZone("BRT", -3*60*60)
	}
	return loc
}

func (h *Handlers) postBuilderError(ctx context.Context, chatID int64, err error) error {
	text := err.Error()
	if err == postbuilder.ErrNoSession {
		text = "Sessão expirada. Use /pb para começar."
	}
	return h.sendText(ctx, chatID, "❌ "+text)
}

func (h *Handlers) sendText(ctx context.Context, chatID int64, text string) error {
	_, err := h.Bot.SendMessageWithContext(ctx, chatID, text, &gotgbot.SendMessageOpts{ParseMode: parseHTML})
	return err
}
