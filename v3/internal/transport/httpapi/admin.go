package httpapi

import (
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/leirbagxis/FreddyBot/v3/internal/domains/admin"
	"github.com/leirbagxis/FreddyBot/v3/internal/transport/httpapi/auth"
)

// requireAdmin exige que o usuário do token seja owner ou admin.
func requireAdmin(svc *admin.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := c.GetInt64(auth.ContextUserID)
		if userID == 0 || !svc.IsAdmin(c.Request.Context(), userID) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "acesso restrito a administradores"})
			return
		}
		c.Next()
	}
}

func adminOverview(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()

		_, usersTotal, err := d.Admin.ListUsers(ctx, admin.Page{Limit: 1})
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "falha ao contar usuários"})
			return
		}
		_, channelsTotal, err := d.Admin.ListChannels(ctx, admin.Page{Limit: 1})
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "falha ao contar canais"})
			return
		}

		c.JSON(http.StatusOK, gin.H{"users": usersTotal, "channels": channelsTotal})
	}
}

func adminUsers(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		list, total, err := d.Admin.ListUsers(c.Request.Context(), pageFromQuery(c))
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "falha ao listar usuários"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"items": list, "total": total})
	}
}

func adminChannels(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		list, total, err := d.Admin.ListChannels(c.Request.Context(), pageFromQuery(c))
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "falha ao listar canais"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"items": list, "total": total})
	}
}

func adminSettings(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		settings, err := d.Admin.Settings(c.Request.Context())
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "falha ao listar configurações"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"items": settings})
	}
}

func adminUpdateSetting(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		raw, err := io.ReadAll(io.LimitReader(c.Request.Body, 64<<10))
		if err != nil || len(raw) == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "corpo inválido"})
			return
		}

		err = d.Admin.SetSetting(c.Request.Context(), c.Param("key"), string(raw))
		switch {
		case errors.Is(err, admin.ErrInvalidValue):
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		case err != nil:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "falha ao salvar configuração"})
		default:
			c.JSON(http.StatusOK, gin.H{"ok": true})
		}
	}
}

func adminDeleteSetting(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		err := d.Admin.DeleteSetting(c.Request.Context(), c.Param("key"))
		switch {
		case errors.Is(err, admin.ErrSettingNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		case err != nil:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "falha ao remover configuração"})
		default:
			c.JSON(http.StatusOK, gin.H{"ok": true})
		}
	}
}

func pageFromQuery(c *gin.Context) admin.Page {
	limit, _ := strconv.Atoi(c.Query("limit"))
	offset, _ := strconv.Atoi(c.Query("offset"))
	return admin.Page{Limit: limit, Offset: offset}
}
