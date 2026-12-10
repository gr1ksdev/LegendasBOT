package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/leirbagxis/FreddyBot/v3/internal/domains/users"
	"github.com/leirbagxis/FreddyBot/v3/internal/transport/httpapi/auth"
)

// UserRoleProvider resolve a role a partir do banco (flag is_admin).
type UserRoleProvider interface {
	Get(ctx context.Context, userID int64) (*users.User, error)
}

type loginRequest struct {
	UserID int64 `json:"userID" binding:"required"`
}

// loginHandler troca o initData do Telegram por um JWT.
func loginHandler(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req loginRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "dados inválidos"})
			return
		}

		initData := c.GetHeader("x-telegram-init-data")
		if initData == "" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "initData ausente"})
			return
		}

		data, err := auth.ValidateInitData(initData, d.Config.TelegramBotToken, time.Hour)
		if err != nil {
			d.Logger.Warn("login rejeitado", zapString("motivo", err.Error()))
			c.JSON(http.StatusUnauthorized, gin.H{"error": "autenticação do Telegram falhou"})
			return
		}

		if data.User.ID != req.UserID {
			c.JSON(http.StatusForbidden, gin.H{"error": "usuário não corresponde ao initData"})
			return
		}

		role := auth.RoleUser
		if d.Config.OwnerID != 0 && req.UserID == d.Config.OwnerID {
			role = auth.RoleOwner
		} else if d.Users != nil {
			if user, err := d.Users.Get(c.Request.Context(), req.UserID); err == nil && user != nil && user.IsAdmin {
				role = auth.RoleAdmin
			}
		}

		token, expiresAt, err := d.Issuer.Issue(req.UserID, role)
		if err != nil {
			d.Logger.Error("falha ao emitir token", zapString("erro", err.Error()))
			c.JSON(http.StatusInternalServerError, gin.H{"error": "falha ao emitir token"})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"token":     token,
			"role":      role,
			"expiresAt": expiresAt.UTC(),
		})
	}
}

// authConfigHandler informa recursos opcionais de autenticação para o front
// (hoje: apenas o login de desenvolvimento).
func authConfigHandler(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"devLoginEnabled": d.Config.DevLoginEnabled(),
		})
	}
}

type devLoginRequest struct {
	UserID int64  `json:"userID"`
	Role   string `json:"role"`
}

// devLoginHandler emite um JWT para testes locais, sem initData.
// Só responde quando DevLoginEnabled(); caso contrário, 404.
func devLoginHandler(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !d.Config.DevLoginEnabled() {
			c.JSON(http.StatusNotFound, gin.H{"error": "endpoint não encontrado"})
			return
		}

		var req devLoginRequest
		if c.Request.Body != nil {
			_ = c.ShouldBindJSON(&req)
		}

		userID := req.UserID
		if userID <= 0 {
			userID = d.Config.DevUserID
		}

		roleStr := req.Role
		if roleStr == "" {
			roleStr = d.Config.DevRole
		}
		role, ok := parseRole(roleStr)
		if !ok {
			c.JSON(http.StatusBadRequest, gin.H{"error": "role inválida (use user, admin ou owner)"})
			return
		}

		token, expiresAt, err := d.Issuer.Issue(userID, role)
		if err != nil {
			d.Logger.Error("falha ao emitir token dev", zapString("erro", err.Error()))
			c.JSON(http.StatusInternalServerError, gin.H{"error": "falha ao emitir token"})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"token":     token,
			"role":      role,
			"expiresAt": expiresAt.UTC(),
		})
	}
}

func parseRole(s string) (auth.Role, bool) {
	switch auth.Role(s) {
	case auth.RoleUser, auth.RoleAdmin, auth.RoleOwner:
		return auth.Role(s), true
	default:
		return "", false
	}
}
