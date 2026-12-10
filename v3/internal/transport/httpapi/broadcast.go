package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/leirbagxis/FreddyBot/v3/internal/domains/broadcast"
	"github.com/leirbagxis/FreddyBot/v3/internal/transport/httpapi/auth"
)

// BroadcastManager é a porta do domínio broadcast para a API.
type BroadcastManager interface {
	Enqueue(ctx context.Context, actorID int64, in broadcast.JobInput) (*broadcast.Job, error)
	PreviewCount(ctx context.Context, audience string, targetID int64) (int, error)
	Get(ctx context.Context, id string) (*broadcast.Job, error)
	List(ctx context.Context, limit, offset int) ([]broadcast.Job, int64, error)
	Cancel(ctx context.Context, id string) error
	RetryFailed(ctx context.Context, id string) error
}

type broadcastRequest struct {
	Audience           string             `json:"audience" binding:"required"`
	TargetID           int64              `json:"targetId"`
	Text               string             `json:"text"`
	EntitiesJSON       string             `json:"entitiesJson"`
	MediaType          string             `json:"mediaType"`
	MediaFileID        string             `json:"mediaFileId"`
	Buttons            []broadcast.Button `json:"buttons"`
	DisableLinkPreview bool               `json:"disableLinkPreview"`
	SendAt             *time.Time         `json:"sendAt"`
}

func (r broadcastRequest) toInput() broadcast.JobInput {
	in := broadcast.JobInput{
		Audience: r.Audience,
		TargetID: r.TargetID,
		Message: broadcast.Message{
			Text:               r.Text,
			EntitiesJSON:       r.EntitiesJSON,
			MediaType:          r.MediaType,
			MediaFileID:        r.MediaFileID,
			Buttons:            r.Buttons,
			DisableLinkPreview: r.DisableLinkPreview,
		},
	}
	if r.SendAt != nil {
		in.SendAt = *r.SendAt
	}
	return in
}

func createBroadcast(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req broadcastRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "dados inválidos"})
			return
		}

		job, err := d.Broadcast.Enqueue(c.Request.Context(), c.GetInt64(auth.ContextUserID), req.toInput())
		if respondBroadcastError(c, err) {
			return
		}
		c.JSON(http.StatusAccepted, job)
	}
}

func previewBroadcastCount(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req struct {
			Audience string `json:"audience" binding:"required"`
			TargetID int64  `json:"targetId"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "dados inválidos"})
			return
		}

		n, err := d.Broadcast.PreviewCount(c.Request.Context(), req.Audience, req.TargetID)
		if respondBroadcastError(c, err) {
			return
		}
		c.JSON(http.StatusOK, gin.H{"count": n})
	}
}

func listBroadcasts(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		list, total, err := d.Broadcast.List(c.Request.Context(), pageFromQuery(c).Limit, pageFromQuery(c).Offset)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "falha ao listar broadcasts"})
			return
		}
		if list == nil {
			list = []broadcast.Job{}
		}
		c.JSON(http.StatusOK, gin.H{"items": list, "total": total})
	}
}

func getBroadcast(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		job, err := d.Broadcast.Get(c.Request.Context(), c.Param("id"))
		if respondBroadcastError(c, err) {
			return
		}
		c.JSON(http.StatusOK, job)
	}
}

func cancelBroadcast(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		if respondBroadcastError(c, d.Broadcast.Cancel(c.Request.Context(), c.Param("id"))) {
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

func retryBroadcast(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		if respondBroadcastError(c, d.Broadcast.RetryFailed(c.Request.Context(), c.Param("id"))) {
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

// respondBroadcastError mapeia erros do domínio para HTTP. Retorna true se houve erro.
func respondBroadcastError(c *gin.Context, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, broadcast.ErrEmptyMessage), errors.Is(err, broadcast.ErrNoRecipients), errors.Is(err, broadcast.ErrInvalidAudience):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	case errors.Is(err, broadcast.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	case errors.Is(err, broadcast.ErrInvalidState):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": "falha no broadcast"})
	}
	return true
}
