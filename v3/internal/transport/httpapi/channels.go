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
	CreateButton(ctx context.Context, actorID, channelID int64, in channels.ButtonInput) error
	UpdateButton(ctx context.Context, actorID, channelID int64, buttonID string, in channels.ButtonInput) error
	DeleteButton(ctx context.Context, actorID, channelID int64, buttonID string) error
	UpdateButtonsLayout(ctx context.Context, actorID, channelID int64, positions []channels.ButtonPosition) error
	UpdateMessagePermissions(ctx context.Context, actorID, channelID int64, perm channelpost.MessagePermissions) error
	UpdateButtonPermissions(ctx context.Context, actorID, channelID int64, perm channelpost.ButtonPermissions) error
}

type channelButtonResponse struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	URL   string `json:"url"`
	Row   int    `json:"row"`
	Col   int    `json:"col"`
}

type messagePermissionsResponse struct {
	LinkPreview bool `json:"linkPreview"`
	Message     bool `json:"message"`
	Audio       bool `json:"audio"`
	Video       bool `json:"video"`
	Photo       bool `json:"photo"`
	Document    bool `json:"document"`
	Sticker     bool `json:"sticker"`
	GIF         bool `json:"gif"`
	Reactions   bool `json:"reactions"`
}

type buttonPermissionsResponse struct {
	Message  bool `json:"message"`
	Audio    bool `json:"audio"`
	Video    bool `json:"video"`
	Photo    bool `json:"photo"`
	Document bool `json:"document"`
	Sticker  bool `json:"sticker"`
	GIF      bool `json:"gif"`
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
	ChannelID              int64                       `json:"channelId"`
	Title                  string                      `json:"title"`
	OwnerID                int64                       `json:"ownerId"`
	DynamicLinks           bool                        `json:"dynamicLinks"`
	NativeReactionsEnabled bool                        `json:"nativeReactionsEnabled"`
	DefaultCaption         *channelCaptionResponse     `json:"defaultCaption"`
	Buttons                []channelButtonResponse     `json:"buttons"`
	CustomCaptions         []customCaptionResponse     `json:"customCaptions"`
	MessagePermissions     *messagePermissionsResponse `json:"messagePermissions"`
	ButtonPermissions      *buttonPermissionsResponse  `json:"buttonPermissions"`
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

type buttonRequest struct {
	Label string `json:"label"`
	URL   string `json:"url"`
	Style string `json:"style"`
	Row   int    `json:"row"`
	Col   int    `json:"col"`
}

func (r buttonRequest) toInput() channels.ButtonInput {
	return channels.ButtonInput{Label: r.Label, URL: r.URL, Style: r.Style, Row: r.Row, Col: r.Col}
}

func createChannelButton(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		channelID, ok := parseChannelID(c)
		if !ok {
			return
		}
		var req buttonRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "dados inválidos"})
			return
		}
		if respondChannelError(c, d.Channels.CreateButton(c.Request.Context(), c.GetInt64(auth.ContextUserID), channelID, req.toInput())) {
			return
		}
		c.JSON(http.StatusCreated, gin.H{"ok": true})
	}
}

func updateChannelButton(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		channelID, ok := parseChannelID(c)
		if !ok {
			return
		}
		var req buttonRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "dados inválidos"})
			return
		}
		if respondChannelError(c, d.Channels.UpdateButton(c.Request.Context(), c.GetInt64(auth.ContextUserID), channelID, c.Param("buttonId"), req.toInput())) {
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

func deleteChannelButton(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		channelID, ok := parseChannelID(c)
		if !ok {
			return
		}
		if respondChannelError(c, d.Channels.DeleteButton(c.Request.Context(), c.GetInt64(auth.ContextUserID), channelID, c.Param("buttonId"))) {
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

func updateButtonsLayout(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		channelID, ok := parseChannelID(c)
		if !ok {
			return
		}
		var req struct {
			Positions []channels.ButtonPosition `json:"positions"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "dados inválidos"})
			return
		}
		if respondChannelError(c, d.Channels.UpdateButtonsLayout(c.Request.Context(), c.GetInt64(auth.ContextUserID), channelID, req.Positions)) {
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

func updateMessagePermissions(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		channelID, ok := parseChannelID(c)
		if !ok {
			return
		}
		var req messagePermissionsResponse
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "dados inválidos"})
			return
		}
		perm := channelpost.MessagePermissions{
			LinkPreview: req.LinkPreview, Message: req.Message, Audio: req.Audio, Video: req.Video,
			Photo: req.Photo, Document: req.Document, Sticker: req.Sticker, GIF: req.GIF, Reactions: req.Reactions,
		}
		if respondChannelError(c, d.Channels.UpdateMessagePermissions(c.Request.Context(), c.GetInt64(auth.ContextUserID), channelID, perm)) {
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
	}
}

func updateButtonPermissions(d Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		channelID, ok := parseChannelID(c)
		if !ok {
			return
		}
		var req buttonPermissionsResponse
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "dados inválidos"})
			return
		}
		perm := channelpost.ButtonPermissions{
			Message: req.Message, Audio: req.Audio, Video: req.Video, Photo: req.Photo,
			Document: req.Document, Sticker: req.Sticker, GIF: req.GIF,
		}
		if respondChannelError(c, d.Channels.UpdateButtonPermissions(c.Request.Context(), c.GetInt64(auth.ContextUserID), channelID, perm)) {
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
	case errors.Is(err, channels.ErrForbidden):
		c.JSON(http.StatusForbidden, gin.H{"error": "sem permissão para este canal"})
	case errors.Is(err, channels.ErrInvalidInput):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": "falha no canal"})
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
	if ch.MessagePermissions != nil {
		p := ch.MessagePermissions
		resp.MessagePermissions = &messagePermissionsResponse{
			LinkPreview: p.LinkPreview, Message: p.Message, Audio: p.Audio, Video: p.Video,
			Photo: p.Photo, Document: p.Document, Sticker: p.Sticker, GIF: p.GIF, Reactions: p.Reactions,
		}
	}
	if ch.ButtonPermissions != nil {
		p := ch.ButtonPermissions
		resp.ButtonPermissions = &buttonPermissionsResponse{
			Message: p.Message, Audio: p.Audio, Video: p.Video, Photo: p.Photo,
			Document: p.Document, Sticker: p.Sticker, GIF: p.GIF,
		}
	}
	return resp
}

func toButtonResponses(buttons []channelpost.Button) []channelButtonResponse {
	out := make([]channelButtonResponse, 0, len(buttons))
	for _, b := range buttons {
		out = append(out, channelButtonResponse{ID: b.ID, Label: b.Label, URL: b.URL, Row: b.Row, Col: b.Col})
	}
	return out
}
