package admin

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/leirbagxis/FreddyBot/internal/container"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/utils"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/leirbagxis/FreddyBot/pkg/parser"
	"github.com/leirbagxis/FreddyBot/pkg/tgerr"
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

// broadcastDispatchResult é a conta do dispatch pelo Telegram,
// mesma semântica do painel: total = enqueued + discarded, onde
// discarded é quem nem entrou na fila (blacklist/inalcançável/
// duplicado/falha de enqueue). Sem Idempotency-Key não há retry
// que complete: falha de enqueue conta descartado para o lote
// fechar, e a resposta ao admin diz isso explicitamente.
type broadcastDispatchResult struct {
	enqueued     int
	discarded    int
	enqueueFails int
	broadcastID  string
}

func (r broadcastDispatchResult) total() int { return r.enqueued + r.discarded }

// enqueueBroadcastJobs cria o lote (sempre, como no painel),
// enfileira um job por destinatário e fecha o dispatch com a
// conta total/enqueued/descartados (CompleteBroadcastDispatch
// retenta e o erro PROPAGA: lote preso em dispatching sem aviso
// era o defeito). Fila ou serviço do lote ausente é erro
// explícito, nunca envio direto silencioso nem órfão sem lote.
func (app Deps) enqueueBroadcastJobs(ctx context.Context, actorID int64, target string, ids []int64, discarded int, job container.BroadcastJob) (broadcastDispatchResult, error) {
	if app.BroadcastQueue == nil || app.AdminPanelService == nil {
		return broadcastDispatchResult{}, fmt.Errorf("fila/lote de broadcast não configurado")
	}
	broadcastID := uuid.NewString()
	if err := app.AdminPanelService.StartBroadcastBatch(ctx, &models.BroadcastBatch{
		ID: broadcastID, ActorID: actorID, Target: target,
	}); err != nil {
		return broadcastDispatchResult{}, fmt.Errorf("criar lote de broadcast: %w", err)
	}
	result := broadcastDispatchResult{discarded: discarded, broadcastID: broadcastID}
	job.BroadcastID = broadcastID
	job.ActorID = actorID
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id == 0 || seen[id] {
			result.discarded++
			continue
		}
		seen[id] = true
		job.ChatID = id
		job.ID = "" // ID novo por job (a fila gera; job é reusado no loop)
		enqueueCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		err := app.BroadcastQueue.Enqueue(enqueueCtx, job)
		cancel()
		if err != nil {
			logger.ErrorCtx(ctx, "ADMIN", "Erro ao enfileirar broadcast para %d: %v", id, err)
			result.discarded++
			result.enqueueFails++
			continue
		}
		result.enqueued++
	}
	if err := app.AdminPanelService.CompleteBroadcastDispatch(ctx, broadcastID, actorID,
		result.total(), result.enqueued, result.discarded); err != nil {
		logger.ErrorCtx(ctx, "ADMIN", "Erro ao fechar dispatch do lote %s: %v", broadcastID, err)
		return result, fmt.Errorf("fechar dispatch do lote %s: %w", broadcastID, err)
	}
	return result, nil
}

// broadcastUserIDs filtra os usuários do broadcast em massa:
// blacklist e inalcançável (bloqueou/desativou) ficam fora e
// contam como descartados do dispatch.
func broadcastUserIDs(users []models.User) (ids []int64, discarded int) {
	ids = make([]int64, 0, len(users))
	for _, user := range users {
		if user.IsBlacklisted || user.BroadcastUnreachableAt != nil {
			discarded++
			continue
		}
		ids = append(ids, user.UserId)
	}
	return ids, discarded
}

// broadcastChannelIDs filtra os canais do broadcast em massa:
// canal inalcançável (erro permanente anterior) e canal de dono
// na blacklist ficam fora e contam descartados, igual ao painel.
func broadcastChannelIDs(channels []models.Channel, blockedOwners map[int64]bool) (ids []int64, discarded int) {
	ids = make([]int64, 0, len(channels))
	for _, ch := range channels {
		if ch.BroadcastUnreachableAt != nil || blockedOwners[ch.OwnerID] {
			discarded++
			continue
		}
		ids = append(ids, ch.ID)
	}
	return ids, discarded
}

// blockedOwnerIDs carrega os donos na blacklist (fail-closed:
// erro aborta o broadcast em vez de enviar para canal bloqueado).
func (app Deps) blockedOwnerIDs(ctx context.Context) (map[int64]bool, error) {
	users, err := app.UserService.GetAllUsers(ctx)
	if err != nil {
		return nil, err
	}
	blocked := make(map[int64]bool)
	for _, user := range users {
		if user.IsBlacklisted {
			blocked[user.UserId] = true
		}
	}
	return blocked, nil
}

// replyEnqueued responde o resultado do enqueue no chat do admin,
// com a conta completa quando houve descarte/falha de enqueue.
func replyEnqueued(ctx *telegohandler.Context, update telego.Update, result broadcastDispatchResult, noun string) {
	text := fmt.Sprintf("📨 Broadcast enfileirado para <b>%d</b> %s.", result.enqueued, noun)
	if result.discarded > 0 {
		text += fmt.Sprintf("\nTotal considerado: <b>%d</b> · descartados: <b>%d</b>", result.total(), result.discarded)
		if result.enqueueFails > 0 {
			text += fmt.Sprintf(" (falha ao enfileirar: <b>%d</b>)", result.enqueueFails)
		}
		text += "."
	}
	_, _ = ctx.Bot().SendMessage(ctx, &telego.SendMessageParams{
		ChatID:    update.Message.Chat.ChatID(),
		Text:      text,
		ParseMode: telego.ModeHTML,
		ReplyParameters: &telego.ReplyParameters{
			MessageID: update.Message.MessageID,
		},
	})
}

// replyBroadcastDispatchError avisa falha explícita do dispatch
// (fila/lote/fechamento), sem fingir sucesso.
func replyBroadcastDispatchError(ctx *telegohandler.Context, update telego.Update, result broadcastDispatchResult) {
	text := "❌ Fila de broadcast indisponível."
	if result.broadcastID != "" {
		text = fmt.Sprintf("⚠️ Broadcast enfileirado para <b>%d</b> destinatário(s), mas o lote <code>%s</code> não fechou o dispatch. A reconciliação fecha depois; confira o Monitoramento.",
			result.enqueued, result.broadcastID)
	}
	_, _ = ctx.Bot().SendMessage(ctx, &telego.SendMessageParams{
		ChatID:    update.Message.Chat.ChatID(),
		Text:      text,
		ParseMode: telego.ModeHTML,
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

		ids, discarded := broadcastUserIDs(users)
		result, err := app.enqueueBroadcastJobs(ctx, actorID(update), "users", ids, discarded, container.BroadcastJob{Text: formattedText})
		if err != nil {
			replyBroadcastDispatchError(ctx, update, result)
			return nil
		}
		app.audit(ctx, update, "broadcast_notice", "target:users",
			map[string]any{"title": "Broadcast enfileirado", "status": "enqueued", "enqueued": result.enqueued, "total": result.total(), "discarded": result.discarded, "broadcast_id": result.broadcastID, "via": "telegram"})
		replyEnqueued(ctx, update, result, "usuários")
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

		blockedOwners, err := app.blockedOwnerIDs(ctx)
		if err != nil {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ Não foi possível carregar a blacklist; broadcast abortado.",
			})
			return nil
		}
		ids, discarded := broadcastChannelIDs(channels, blockedOwners)
		result, err := app.enqueueBroadcastJobs(ctx, actorID(update), "channels", ids, discarded, container.BroadcastJob{Text: text, Buttons: buttons})
		if err != nil {
			replyBroadcastDispatchError(ctx, update, result)
			return nil
		}
		app.audit(ctx, update, "broadcast_publi", "target:channels",
			map[string]any{"title": "Broadcast enfileirado", "status": "enqueued", "enqueued": result.enqueued, "total": result.total(), "discarded": result.discarded, "broadcast_id": result.broadcastID, "via": "telegram"})
		replyEnqueued(ctx, update, result, "canais")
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
			// Envio direto com erro permanente marca o destino
			// inalcançável (sai da massa); transitório não marca.
			if app.AdminPanelService != nil {
				app.AdminPanelService.RecordDirectSendOutcome(ctx, targetID, false, tgerr.Classify(err).Blocked)
			}
			logger.ErrorCtx(ctx.Context(), "ADMIN", "Erro ao enviar mensagem para %d: %v", targetID, err)
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID:    update.Message.Chat.ChatID(),
				Text:      fmt.Sprintf("❌ Falha ao enviar para <code>%d</code>.", targetID),
				ParseMode: telego.ModeHTML,
			})
			return nil
		}

		// Entrega direta limpa a marca de inalcançável.
		if app.AdminPanelService != nil {
			app.AdminPanelService.RecordDirectSendOutcome(ctx, targetID, true, false)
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

		ids, discarded := broadcastUserIDs(users)
		result, err := app.enqueueBroadcastJobs(ctx, actorID(update), "users", ids, discarded, container.BroadcastJob{Text: formattedText})
		if err != nil {
			replyBroadcastDispatchError(ctx, update, result)
			return nil
		}
		app.audit(ctx, update, "broadcast_allusers", "target:users",
			map[string]any{"title": "Broadcast enfileirado", "status": "enqueued", "enqueued": result.enqueued, "total": result.total(), "discarded": result.discarded, "broadcast_id": result.broadcastID, "via": "telegram"})
		replyEnqueued(ctx, update, result, "usuários")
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

		blockedOwners, err := app.blockedOwnerIDs(ctx)
		if err != nil {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ Não foi possível carregar a blacklist; broadcast abortado.",
			})
			return nil
		}
		ids, discarded := broadcastChannelIDs(channels, blockedOwners)
		result, err := app.enqueueBroadcastJobs(ctx, actorID(update), "channels", ids, discarded, container.BroadcastJob{Text: formattedText})
		if err != nil {
			replyBroadcastDispatchError(ctx, update, result)
			return nil
		}
		app.audit(ctx, update, "broadcast_allchannels", "target:channels",
			map[string]any{"title": "Broadcast enfileirado", "status": "enqueued", "enqueued": result.enqueued, "total": result.total(), "discarded": result.discarded, "broadcast_id": result.broadcastID, "via": "telegram"})
		replyEnqueued(ctx, update, result, "canais")
		return nil
	}
}
