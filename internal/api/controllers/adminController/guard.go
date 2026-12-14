package admincontroller

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/leirbagxis/FreddyBot/internal/api/auth"
	"github.com/leirbagxis/FreddyBot/internal/api/types"
	"github.com/leirbagxis/FreddyBot/pkg/config"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
)

// Tier owner-only (auditoria S1): admin comum não executa backup,
// setadmin, toggles de admin/blacklist, config global nem delete de
// logs. As guardas vivem nos handlers (não só na rota) para valer
// também se a rota for remontada em outro escopo.

// actorID devolve o ID do usuário autenticado (0 se ausente).
func actorID(ctx *gin.Context) int64 {
	return auth.GetUserID(ctx)
}

// isOwner diz se o ator é o dono do bot (OWNER_ID).
func isOwner(ctx *gin.Context) bool {
	return actorID(ctx) != 0 && actorID(ctx) == config.OwnerID
}

// audit registra uma ação admin (S1) no log e na tabela de eventos.
func (c *UsersAdminController) audit(ctx *gin.Context, action, target string, metadata map[string]any) {
	c.container.ChannelEventService.RecordAdminAudit(ctx.Request.Context(), actorID(ctx), action, target, metadata)
}

// requireOwner barra quem não é owner com 403 e registra a tentativa.
// Retorna true se pode prosseguir.
func requireOwner(ctx *gin.Context, deps Deps, action string) bool {
	if isOwner(ctx) {
		return true
	}
	logger.WarnCtx(ctx.Request.Context(), "AUDIT", "actor=%d action=%s negada: tier owner-only", actorID(ctx), action)
	deps.ChannelEventService.RecordAdminAudit(ctx.Request.Context(), actorID(ctx), action, "owner-only",
		map[string]any{"result": "denied_not_owner"})
	ctx.AbortWithStatusJSON(http.StatusForbidden, types.NewErrorResponse("Apenas o dono do bot pode executar esta ação"))
	return false
}

// guardToggleTarget aplica as guardas de alvo dos toggles de
// admin/blacklist (S1): ninguém altera o owner e ninguém altera a si
// mesmo (evita admin se rebaixando/blacklistando e o lockout do
// owner). Responde 403 e retorna false quando barrado.
func guardToggleTarget(ctx *gin.Context, deps Deps, action string, targetID int64) bool {
	actor := actorID(ctx)
	reason := ""
	switch {
	case targetID == config.OwnerID:
		reason = "O dono do bot não pode ser alterado"
	case targetID == actor:
		reason = "Você não pode alterar o próprio status"
	}
	if reason == "" {
		return true
	}
	logger.WarnCtx(ctx.Request.Context(), "AUDIT", "actor=%d action=%s target=user:%d negada: %s", actor, action, targetID, reason)
	deps.ChannelEventService.RecordAdminAudit(ctx.Request.Context(), actor, action,
		fmt.Sprintf("user:%d", targetID), map[string]any{"result": "denied_guard"})
	ctx.AbortWithStatusJSON(http.StatusForbidden, types.NewErrorResponse(reason))
	return false
}
