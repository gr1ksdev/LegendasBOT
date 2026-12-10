package httpapi

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/leirbagxis/FreddyBot/v3/internal/domains/accounts"
	"github.com/leirbagxis/FreddyBot/v3/internal/domains/accounts/mtproto"
	"github.com/leirbagxis/FreddyBot/v3/internal/transport/httpapi/auth"
)

// AccountStore é o acesso à conta conectada do usuário.
type AccountStore interface {
	LoadSession(ctx context.Context, userID int64) ([]byte, *accounts.ConnectedAccount, error)
	Delete(ctx context.Context, userID int64) (bool, error)
}

// MTProtoAuth é o fluxo de autenticação MTProto.
type MTProtoAuth interface {
	SendCode(ctx context.Context, userID int64, phone string) (*mtproto.Status, error)
	VerifyCode(ctx context.Context, userID int64, code string) (*mtproto.Status, error)
	VerifyPassword(ctx context.Context, userID int64, password string) (*mtproto.Status, error)
	GetStatus(ctx context.Context, userID int64) (*mtproto.Status, error)
}

func accountInfo(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := c.GetInt64(auth.ContextUserID)
		_, acc, err := d.AccountStore.LoadSession(c.Request.Context(), userID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "falha ao carregar conta"})
			return
		}
		if acc == nil {
			c.JSON(http.StatusOK, gin.H{"connected": false})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"connected":      true,
			"telegramUserId": acc.TelegramUserID,
			"username":       acc.Username,
			"firstName":      acc.FirstName,
		})
	}
}

func accountStatus(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := c.GetInt64(auth.ContextUserID)
		status, err := d.MTProtoAuth.GetStatus(c.Request.Context(), userID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "falha ao consultar status"})
			return
		}
		c.JSON(http.StatusOK, status)
	}
}

func accountConnect(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req struct {
			Phone string `json:"phone" binding:"required"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "telefone é obrigatório"})
			return
		}

		userID := c.GetInt64(auth.ContextUserID)
		status, err := d.MTProtoAuth.SendCode(c.Request.Context(), userID, req.Phone)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "falha ao enviar código"})
			return
		}
		respondStatus(c, status)
	}
}

func accountVerify(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req struct {
			Code string `json:"code" binding:"required"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "código é obrigatório"})
			return
		}

		userID := c.GetInt64(auth.ContextUserID)
		status, err := d.MTProtoAuth.VerifyCode(c.Request.Context(), userID, req.Code)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "falha ao verificar código"})
			return
		}
		respondStatus(c, status)
	}
}

func accountPassword(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req struct {
			Password string `json:"password" binding:"required"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "senha é obrigatória"})
			return
		}

		userID := c.GetInt64(auth.ContextUserID)
		status, err := d.MTProtoAuth.VerifyPassword(c.Request.Context(), userID, req.Password)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "falha ao verificar senha"})
			return
		}
		respondStatus(c, status)
	}
}

func accountDisconnect(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := c.GetInt64(auth.ContextUserID)
		removed, err := d.AccountStore.Delete(c.Request.Context(), userID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "falha ao desconectar"})
			return
		}
		if !removed {
			c.JSON(http.StatusNotFound, gin.H{"error": "nenhuma conta conectada"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

// respondStatus devolve o passo atual; erros de fluxo viram 400.
func respondStatus(c *gin.Context, status *mtproto.Status) {
	if status != nil && status.Step == mtproto.StepError {
		c.JSON(http.StatusBadRequest, status)
		return
	}
	c.JSON(http.StatusOK, status)
}
