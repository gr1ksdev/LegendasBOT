package admin

import (
	"context"
	"fmt"
	"strings"

	"github.com/leirbagxis/FreddyBot/pkg/config"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
)

// Guardas de tier e auditoria dos comandos admin (auditoria S1).
// Owner-only: /backup, /setadmin e /maintence. Os demais comandos
// seguem admin+owner, mas toda ação de escrita é auditada.

// actorID extrai o ID de quem mandou a mensagem (0 se ausente).
func actorID(update telego.Update) int64 {
	if update.Message == nil || update.Message.From == nil {
		return 0
	}
	return update.Message.From.ID
}

// audit registra uma ação admin do Telegram (S1).
func (app Deps) audit(ctx context.Context, update telego.Update, action, target string, metadata map[string]any) {
	app.ChannelEventService.RecordAdminAudit(ctx, actorID(update), action, target, metadata)
}

// requireOwner barra quem não é o owner, avisa no chat e registra a
// tentativa. Retorna true se pode prosseguir.
func (app Deps) requireOwner(ctx *telegohandler.Context, update telego.Update, action string) bool {
	if actorID(update) == config.OwnerID && config.OwnerID != 0 {
		return true
	}
	logger.WarnCtx(ctx.Context(), "AUDIT", "actor=%d action=%s negada: tier owner-only", actorID(update), action)
	app.audit(ctx, update, action, "owner-only", map[string]any{"result": "denied_not_owner", "via": "telegram"})
	if update.Message != nil {
		_, _ = ctx.Bot().SendMessage(ctx, &telego.SendMessageParams{
			ChatID: update.Message.Chat.ChatID(),
			Text:   "⛔ Apenas o dono do bot pode executar este comando.",
		})
	}
	return false
}

// guardToggleTarget aplica as guardas de alvo do /setadmin (S1):
// ninguém altera o owner nem a si mesmo. Avisa e retorna false
// quando barrado.
func (app Deps) guardToggleTarget(ctx *telegohandler.Context, update telego.Update, action string, targetID int64) bool {
	reason := ""
	switch {
	case targetID == config.OwnerID:
		reason = "⛔ O dono do bot não pode ser alterado."
	case targetID == actorID(update):
		reason = "⛔ Você não pode alterar o próprio status."
	}
	if reason == "" {
		return true
	}
	logger.WarnCtx(ctx.Context(), "AUDIT", "actor=%d action=%s target=user:%d negada", actorID(update), action, targetID)
	app.audit(ctx, update, action, fmt.Sprintf("user:%d", targetID),
		map[string]any{"result": "denied_guard", "via": "telegram"})
	if update.Message != nil {
		_, _ = ctx.Bot().SendMessage(ctx, &telego.SendMessageParams{
			ChatID: update.Message.Chat.ChatID(),
			Text:   reason,
		})
	}
	return false
}

// commandArgs devolve os argumentos depois do comando, tolerando a
// forma /comando@NomeDoBot (B7: fatiar Text[len("/comando"):] quebra
// com o sufixo e pode panicar em texto curto).
func commandArgs(text, command string) string {
	rest := strings.TrimPrefix(text, "/"+command)
	if strings.HasPrefix(rest, "@") {
		if i := strings.IndexAny(rest, " \t\n"); i >= 0 {
			rest = rest[i:]
		} else {
			rest = ""
		}
	}
	return strings.TrimSpace(rest)
}
