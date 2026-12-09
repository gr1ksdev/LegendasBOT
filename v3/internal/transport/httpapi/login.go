package httpapi

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/leirbagxis/FreddyBot/v3/internal/transport/httpapi/auth"
)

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
