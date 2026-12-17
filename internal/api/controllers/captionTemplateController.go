package controllers

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/leirbagxis/FreddyBot/internal/api/dto"
	"github.com/leirbagxis/FreddyBot/internal/api/types"
	"github.com/leirbagxis/FreddyBot/pkg/errors"
)

type CaptionTemplateController struct {
	container Deps
}

func NewCaptionTemplateController(container Deps) *CaptionTemplateController {
	return &CaptionTemplateController{
		container: container,
	}
}

func (ctrl *CaptionTemplateController) Save(ctx *gin.Context) {
	channelID, userID, err := parseChannelAndUser(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}

	var body struct {
		Name string `json:"name" binding:"required"`
	}
	if err := ctx.ShouldBindJSON(&body); err != nil {
		ctx.Error(errors.BadRequest("nome é obrigatório"))
		return
	}

	channel, err := ctrl.container.ChannelService.GetChannelByID(ctx, channelID)
	if err != nil {
		ctx.Error(err)
		return
	}

	var customCaptions []types.CustomCaptionSnapshot
	for _, cc := range channel.CustomCaptions {
		var buttons []types.CaptionButtonSnapshot
		for _, b := range cc.Buttons {
			posX, posY := b.PositionX, b.PositionY
			buttons = append(buttons, types.CaptionButtonSnapshot{
				NameButton: b.NameButton,
				ButtonURL:  b.ButtonURL,
				Style:      b.Style,
				PositionX:  &posX,
				PositionY:  &posY,
			})
		}
		customCaptions = append(customCaptions, types.CustomCaptionSnapshot{
			Code:        cc.Code,
			Caption:     cc.Caption,
			LinkPreview: cc.LinkPreview,
			Buttons:     buttons,
		})
	}

	defaultCaption := ""
	if channel.DefaultCaption != nil {
		defaultCaption = channel.DefaultCaption.Caption
	}
	templateData := types.CaptionTemplateData{
		DefaultCaption: defaultCaption,
		CustomCaptions: customCaptions,
	}

	dataJSON, err := json.Marshal(templateData)
	if err != nil {
		ctx.Error(errors.Internal(err))
		return
	}

	tpl, err := ctrl.container.PostTemplateService.SaveTemplate(ctx, userID, body.Name, string(dataJSON))
	if err != nil {
		ctx.Error(err)
		return
	}

	ctx.JSON(http.StatusCreated, types.NewSuccessResponse(dto.ToCaptionTemplateSavedDTO(tpl), "Template salvo"))
}

func (ctrl *CaptionTemplateController) List(ctx *gin.Context) {
	userID, ok := ctx.Get("userID")
	if !ok {
		ctx.Error(errors.ErrUnauthorized)
		return
	}

	templates, err := ctrl.container.PostTemplateService.ListTemplates(ctx, userID.(int64))
	if err != nil {
		ctx.Error(err)
		return
	}

	// Slice nil preservado de propósito: sem templates, data continua
	// null como antes (o dashboard já trata).
	var items []dto.CaptionTemplateListItemDTO
	for i := range templates {
		items = append(items, dto.ToCaptionTemplateListItemDTO(&templates[i]))
	}

	ctx.JSON(http.StatusOK, types.NewSuccessResponse(items, ""))
}

func (ctrl *CaptionTemplateController) Get(ctx *gin.Context) {
	userID, ok := ctx.Get("userID")
	if !ok {
		ctx.Error(errors.ErrUnauthorized)
		return
	}

	templateID := ctx.Param("templateId")

	tpl, err := ctrl.container.PostTemplateService.GetTemplateByID(ctx, templateID)
	if err != nil {
		ctx.Error(err)
		return
	}

	if tpl.OwnerID != userID.(int64) {
		ctx.Error(errors.ErrNotFound) // alheio = 404 (sem oráculo de existência)
		return
	}

	ctx.JSON(http.StatusOK, types.NewSuccessResponse(dto.ToCaptionTemplateDetailDTO(tpl), ""))
}

func (ctrl *CaptionTemplateController) Apply(ctx *gin.Context) {
	channelID, userID, err := parseChannelAndUser(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}

	templateID := ctx.Param("templateId")

	tpl, err := ctrl.container.PostTemplateService.GetTemplateByID(ctx, templateID)
	if err != nil {
		ctx.Error(err)
		return
	}

	if tpl.OwnerID != userID {
		ctx.Error(errors.ErrNotFound) // alheio = 404 (sem oráculo de existência)
		return
	}

	var data types.CaptionTemplateData
	if err := json.Unmarshal([]byte(tpl.TemplateData), &data); err != nil {
		ctx.Error(errors.BadRequest("dados do template inválidos"))
		return
	}

	_, err = ctrl.container.CaptionService.UpdateDefaultCaption(ctx, channelID, types.CaptionDefaultUpdateRequest{
		Caption: data.DefaultCaption,
	})
	if err != nil {
		ctx.Error(err)
		return
	}

	if len(data.CustomCaptions) > 0 {
		if err := ctrl.container.CustomCaptionService.ReplaceCustomCaptionsForChannel(ctx, channelID, data.CustomCaptions); err != nil {
			ctx.Error(err)
			return
		}
	}

	ctrl.container.CacheService.InvalidateChannel(ctx, channelID)
	ctx.JSON(http.StatusOK, types.NewSuccessResponse[any](nil, "Template aplicado com sucesso"))
}

func (ctrl *CaptionTemplateController) Delete(ctx *gin.Context) {
	userID, ok := ctx.Get("userID")
	if !ok {
		ctx.Error(errors.ErrUnauthorized)
		return
	}

	templateID := ctx.Param("templateId")

	if err := ctrl.container.PostTemplateService.DeleteTemplate(ctx, templateID, userID.(int64)); err != nil {
		ctx.Error(err)
		return
	}

	ctx.JSON(http.StatusOK, types.NewSuccessResponse[any](nil, "Template excluído"))
}

func parseChannelAndUser(ctx *gin.Context) (int64, int64, error) {
	channelIDStr := ctx.Param("channelId")
	channelID, err := strconv.ParseInt(channelIDStr, 10, 64)
	if err != nil {
		return 0, 0, errors.BadRequest("ID do canal inválido")
	}

	userID, ok := ctx.Get("userID")
	if !ok {
		return 0, 0, errors.ErrUnauthorized
	}

	return channelID, userID.(int64), nil
}
