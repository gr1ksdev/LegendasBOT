package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/leirbagxis/FreddyBot/v3/internal/domains/channelpost"
	"github.com/leirbagxis/FreddyBot/v3/internal/domains/channels"
	"github.com/leirbagxis/FreddyBot/v3/internal/transport/httpapi/auth"
)

// ChannelManager é a porta dos canais para a API do usuário.
type ChannelManager interface {
	ListSummaries(ctx context.Context, ownerID int64) ([]channels.Summary, error)
	GetForOwner(ctx context.Context, actorID, channelID int64) (*channelpost.Channel, error)
	UpdateCaption(ctx context.Context, actorID, channelID int64, text string, linkPreview bool) error
}

type channelButtonResponse struct {
	Label string `json:"label"`
	URL   string `json:"url"`
	Row   int    `json:"row"`
	Col   int    `json:"col"`
}

type channelCaptionResponse struct {
	Text        string                  `json:"text"`
	LinkPreview bool                    `json:"linkPreview"`
	Buttons     []channelButtonResponse `json:"buttons"`
}

type customCaptionResponse struct {
	Code        string                  `json:"code"`
	Text        string                  `json:"text"`
	LinkPreview bool                    `json:"linkPreview"`
	Buttons     []channelButtonResponse `json:"buttons"`
}

type channelResponse struct {
	ChannelID              int64                   `json:"channelId"`
	Title                  string                  `json:"title"`
	OwnerID                int64                   `json:"ownerId"`
	DynamicLinks           bool                    `json:"dynamicLinks"`
	NativeReactionsEnabled bool                    `json:"nativeReactionsEnabled"`
	DefaultCaption         *channelCaptionResponse `json:"defaultCaption"`
	Buttons                []channelButtonResponse `json:"buttons"`
	CustomCaptions         []customCaptionResponse `json:"customCaptions"`
}

func myChannels(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		list, err := d.Channels.ListSummaries(c.Request.Context(), c.GetInt64(auth.ContextUserID))
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "falha ao listar canais"})
			return
		}
		if list == nil {
			list = []channels.Summary{}
		}
		c.JSON(http.StatusOK, gin.H{"items": list})
	}
}

func getChannel(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		ch, ok := loadOwnedChannel(c, d)
		if !ok {
			return
		}
		c.JSON(http.StatusOK, toChannelResponse(ch))
	}
}

func updateChannelCaption(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req struct {
			Text        string `json:"text"`
			LinkPreview bool   `json:"linkPreview"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "dados inválidos"})
			return
		}

		channelID, ok := parseChannelID(c)
		if !ok {
			return
		}

		err := d.Channels.UpdateCaption(c.Request.Context(), c.GetInt64(auth.ContextUserID), channelID, req.Text, req.LinkPreview)
		if respondChannelError(c, err) {
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

func loadOwnedChannel(c *gin.Context, d Deps) (*channelpost.Channel, bool) {
	channelID, ok := parseChannelID(c)
	if !ok {
		return nil, false
	}

	ch, err := d.Channels.GetForOwner(c.Request.Context(), c.GetInt64(auth.ContextUserID), channelID)
	if respondChannelError(c, err) {
		return nil, false
	}
	return ch, true
}

func parseChannelID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("channelId"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "channelId inválido"})
		return 0, false
	}
	return id, true
}

// respondChannelError escreve a resposta de erro e indica se houve erro.
func respondChannelError(c *gin.Context, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, channels.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "canal não encontrado"})
	default:
		c.JSON(http.StatusForbidden, gin.H{"error": "sem permissão para este canal"})
	}
	return true
}

func toChannelResponse(ch *channelpost.Channel) channelResponse {
	resp := channelResponse{
		ChannelID:              ch.ID,
		Title:                  ch.Title,
		OwnerID:                ch.OwnerID,
		DynamicLinks:           ch.DynamicLinks,
		NativeReactionsEnabled: ch.NativeReactionsEnabled,
		Buttons:                toButtonResponses(ch.Buttons),
		CustomCaptions:         []customCaptionResponse{},
	}
	if ch.DefaultCaption != nil {
		resp.DefaultCaption = &channelCaptionResponse{
			Text:        ch.DefaultCaption.Text,
			LinkPreview: ch.DefaultCaption.LinkPreview,
			Buttons:     toButtonResponses(ch.DefaultCaption.Buttons),
		}
	}
	for _, cc := range ch.CustomCaptions {
		resp.CustomCaptions = append(resp.CustomCaptions, customCaptionResponse{
			Code:        cc.Code,
			Text:        cc.Text,
			LinkPreview: cc.LinkPreview,
			Buttons:     toButtonResponses(cc.Buttons),
		})
	}
	return resp
}

func toButtonResponses(buttons []channelpost.Button) []channelButtonResponse {
	out := make([]channelButtonResponse, 0, len(buttons))
	for _, b := range buttons {
		out = append(out, channelButtonResponse{Label: b.Label, URL: b.URL, Row: b.Row, Col: b.Col})
	}
	return out
}
