package admin

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/container"
	"github.com/leirbagxis/FreddyBot/internal/utils"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/leirbagxis/FreddyBot/pkg/parser"
	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
)

// Broadcast pelo Telegram enfileira na fila durável (auditoria B1):
// mesmo caminho do POST /notice — rate limit, retry_after, retry e
// dead-letter da BroadcastQueue, em vez de loop síncrono no handler
// (sem espaçamento, 429 virava falha definitiva e crash no meio
// duplicava ao reexecutar). A resposta é "enfileirado para N".

// formatBroadcastText aplica o parser único (escape de HTML cru,
// **bold**, links) e confere o teto de 4096 visíveis no texto
// final. Antes o texto cru ia em ModeHTML: '<' virava parse error
// por destinatário até dead-letter.
func formatBroadcastText(raw string) (string, bool) {
	formatted := utils.MarkdownToTelegramHTML(raw)
	return formatted, utils.FitsTelegramLimit(formatted, false)
}

func replyBroadcastTooLong(ctx *telegohandler.Context, update telego.Update) {
	_, _ = ctx.Bot().SendMessage(ctx, &telego.SendMessageParams{
		ChatID: update.Message.Chat.ChatID(),
		Text:   "❌ Mensagem acima do limite de 4096 caracteres do Telegram (contando a formatação).",
	})
}

// enqueueBroadcastJobs enfileira um job por destinatário e devolve
// quantos entraram. Fila ausente (não deveria acontecer em produção)
// é erro explícito, nunca envio direto silencioso.
func (app Deps) enqueueBroadcastJobs(ctx context.Context, ids []int64, job container.BroadcastJob) (int, error) {
	if app.BroadcastQueue == nil {
		return 0, fmt.Errorf("fila de broadcast não configurada")
	}
	enqueued := 0
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id == 0 || seen[id] {
			continue
		}
		seen[id] = true
		job.ChatID = id
		enqueueCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		err := app.BroadcastQueue.Enqueue(enqueueCtx, job)
		cancel()
		if err != nil {
			logger.ErrorCtx(ctx, "ADMIN", "Erro ao enfileirar broadcast para %d: %v", id, err)
			continue
		}
		enqueued++
	}
	return enqueued, nil
}

// replyEnqueued responde o resultado do enqueue no chat do admin.
func replyEnqueued(ctx *telegohandler.Context, update telego.Update, enqueued int, noun string) {
	_, _ = ctx.Bot().SendMessage(ctx, &telego.SendMessageParams{
		ChatID:    update.Message.Chat.ChatID(),
		Text:      fmt.Sprintf("📨 Broadcast enfileirado para <b>%d</b> %s.", enqueued, noun),
		ParseMode: telego.ModeHTML,
		ReplyParameters: &telego.ReplyParameters{
			MessageID: update.Message.MessageID,
		},
	})
}

func NoticeCommandHandlerTelego(app Deps) telegohandler.Handler {
	return func(ctx *telegohandler.Context, update telego.Update) error {
		bot := ctx.Bot()
		if update.Message == nil {
			return nil
		}

		text := update.Message.Text
		if text == "" {
			return nil
		}

		lines := strings.Split(text, "\n")
		if len(lines) <= 1 {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ A mensagem de aviso está vazia.",
			})
			return nil
		}

		noticeText := strings.TrimSpace(strings.Join(lines[1:], "\n"))
		if noticeText == "" {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ A mensagem de aviso está vazia.",
			})
			return nil
		}

		formattedText, fits := formatBroadcastText(noticeText)
		if !fits {
			replyBroadcastTooLong(ctx, update)
			return nil
		}

		users, err := app.UserService.GetAllUsers(ctx)
		if err != nil || len(users) == 0 {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ Nenhum usuário encontrado.",
			})
			return nil
		}

		ids := make([]int64, 0, len(users))
		for _, user := range users {
			ids = append(ids, user.UserId)
		}
		enqueued, err := app.enqueueBroadcastJobs(ctx, ids, container.BroadcastJob{Text: formattedText})
		if err != nil {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ Fila de broadcast indisponível.",
			})
			return nil
		}
		app.audit(ctx, update, "broadcast_notice", "target:users",
			map[string]any{"enqueued": enqueued, "via": "telegram"})
		replyEnqueued(ctx, update, enqueued, "usuários")
		return nil
	}
}

func NoticeChannelsHandlerTelego(app Deps) telegohandler.Handler {
	return func(ctx *telegohandler.Context, update telego.Update) error {
		bot := ctx.Bot()
		if update.Message == nil {
			return nil
		}
		// B7: GetMe pode falhar — sem checar, user.Username panicava.
		me, err := bot.GetMe(ctx)
		if err != nil || me == nil {
			logger.ErrorCtx(ctx.Context(), "ADMIN", "Erro ao buscar dados do bot no /publi: %v", err)
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ Não foi possível buscar os dados do bot.",
			})
			return nil
		}

		text, kb := parser.GetMessageTelego("publi", map[string]string{
			"botUsername": me.Username,
		})

		channels, err := app.ChannelService.GetAllChannels(ctx)
		if err != nil || len(channels) == 0 {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ Nenhum canal encontrado.",
			})
			return nil
		}

		var buttons []container.BroadcastButton
		if kb != nil {
			for _, row := range kb.InlineKeyboard {
				for _, btn := range row {
					switch {
					case btn.URL != "":
						buttons = append(buttons, container.BroadcastButton{Text: btn.Text, Type: "url", Value: btn.URL})
					case btn.CallbackData != "":
						buttons = append(buttons, container.BroadcastButton{Text: btn.Text, Type: "callback", Value: btn.CallbackData})
					}
				}
			}
		}

		ids := make([]int64, 0, len(channels))
		for _, ch := range channels {
			ids = append(ids, ch.ID)
		}
		enqueued, err := app.enqueueBroadcastJobs(ctx, ids, container.BroadcastJob{Text: text, Buttons: buttons})
		if err != nil {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ Fila de broadcast indisponível.",
			})
			return nil
		}
		app.audit(ctx, update, "broadcast_publi", "target:channels",
			map[string]any{"enqueued": enqueued, "via": "telegram"})
		replyEnqueued(ctx, update, enqueued, "canais")
		return nil
	}
}

func SendMessageToIdHandlerTelego(app Deps) telegohandler.Handler {
	return func(ctx *telegohandler.Context, update telego.Update) error {
		bot := ctx.Bot()
		if update.Message == nil || update.Message.Text == "" {
			return nil
		}

		lines := strings.Split(update.Message.Text, "\n")
		if len(lines) < 2 {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ Uso inválido. Envie no formato:\n/send <id>\n<mensagem>",
			})
			return nil
		}

		idStr := commandArgs(lines[0], "send")
		targetID, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ ID inválido.",
			})
			return nil
		}

		message := strings.TrimSpace(strings.Join(lines[1:], "\n"))
		if message == "" {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ Mensagem vazia.",
			})
			return nil
		}
		formattedText, fits := formatBroadcastText(message)
		if !fits {
			replyBroadcastTooLong(ctx, update)
			return nil
		}

		_, err = bot.SendMessage(ctx, &telego.SendMessageParams{
			ChatID:    telego.ChatID{ID: targetID},
			Text:      formattedText,
			ParseMode: telego.ModeHTML,
		})
		if err != nil {
			logger.ErrorCtx(ctx.Context(), "ADMIN", "Erro ao enviar mensagem para %d: %v", targetID, err)
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID:    update.Message.Chat.ChatID(),
				Text:      fmt.Sprintf("❌ Falha ao enviar para <code>%d</code>.", targetID),
				ParseMode: telego.ModeHTML,
			})
			return nil
		}

		app.audit(ctx, update, "send_message", fmt.Sprintf("chat:%d", targetID),
			map[string]any{"via": "telegram"})
		_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
			ChatID:    update.Message.Chat.ChatID(),
			Text:      fmt.Sprintf("✅ Mensagem enviada para <code>%d</code> com sucesso.", targetID),
			ParseMode: telego.ModeHTML,
		})
		return nil
	}
}

func NoticeUsersReplyHandlerTelego(app Deps) telegohandler.Handler {
	return func(ctx *telegohandler.Context, update telego.Update) error {
		bot := ctx.Bot()
		if update.Message == nil {
			return nil
		}

		if update.Message.ReplyToMessage == nil {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ Responda a uma message para enviar o aviso aos usuários.",
			})
			return nil
		}

		noticeText := update.Message.ReplyToMessage.Text
		if noticeText == "" {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ A mensagem respondida está vazia.",
			})
			return nil
		}

		formattedText, fits := formatBroadcastText(noticeText)
		if !fits {
			replyBroadcastTooLong(ctx, update)
			return nil
		}

		users, err := app.UserService.GetAllUsers(ctx)
		if err != nil || len(users) == 0 {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ Nenhum usuário encontrado.",
			})
			return nil
		}

		ids := make([]int64, 0, len(users))
		for _, user := range users {
			ids = append(ids, user.UserId)
		}
		enqueued, err := app.enqueueBroadcastJobs(ctx, ids, container.BroadcastJob{Text: formattedText})
		if err != nil {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ Fila de broadcast indisponível.",
			})
			return nil
		}
		app.audit(ctx, update, "broadcast_allusers", "target:users",
			map[string]any{"enqueued": enqueued, "via": "telegram"})
		replyEnqueued(ctx, update, enqueued, "usuários")
		return nil
	}
}

func NoticeChannelsReplyHandlerTelego(app Deps) telegohandler.Handler {
	return func(ctx *telegohandler.Context, update telego.Update) error {
		bot := ctx.Bot()
		if update.Message == nil {
			return nil
		}

		if update.Message.ReplyToMessage == nil {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ Responda a uma mensagem para enviar o aviso aos canais.",
			})
			return nil
		}

		noticeText := update.Message.ReplyToMessage.Text
		if noticeText == "" {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ A mensagem respondida está vazia.",
			})
			return nil
		}
		formattedText, fits := formatBroadcastText(noticeText)
		if !fits {
			replyBroadcastTooLong(ctx, update)
			return nil
		}

		channels, err := app.ChannelService.GetAllChannels(ctx)
		if err != nil || len(channels) == 0 {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ Nenhum canal encontrado.",
			})
			return nil
		}

		ids := make([]int64, 0, len(channels))
		for _, ch := range channels {
			ids = append(ids, ch.ID)
		}
		enqueued, err := app.enqueueBroadcastJobs(ctx, ids, container.BroadcastJob{Text: formattedText})
		if err != nil {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ Fila de broadcast indisponível.",
			})
			return nil
		}
		app.audit(ctx, update, "broadcast_allchannels", "target:channels",
			map[string]any{"enqueued": enqueued, "via": "telegram"})
		replyEnqueued(ctx, update, enqueued, "canais")
		return nil
	}
}
