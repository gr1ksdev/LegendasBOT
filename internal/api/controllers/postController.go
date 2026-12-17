package controllers

import (
	"context"
	"encoding/json"
	"fmt"
	"mime"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/leirbagxis/FreddyBot/internal/api/auth"
	"github.com/leirbagxis/FreddyBot/internal/api/dto"
	"github.com/leirbagxis/FreddyBot/internal/api/types"
	dbmodels "github.com/leirbagxis/FreddyBot/internal/database/models"
	channelpost "github.com/leirbagxis/FreddyBot/internal/telegram/events/channelPost"
	"github.com/leirbagxis/FreddyBot/pkg/errors"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
)

// Publicação direta no canal pela janela do "+" da dashboard:
// POST /api/channel/:channelId/post (multipart: campo "payload" com
// o JSON das escolhas + campo "media" opcional com um arquivo;
// JSON puro também é aceito para post só de texto).
// O escopo de canal já passou pelo AuthorizeChannel; aqui a posse é
// conferida de novo (defesa em profundidade) antes de enviar.

const (
	// Tetos de upload do Bot API: foto 10 MB, demais 50 MB.
	maxPublishPhotoBytes = 10 << 20
	maxPublishMediaBytes = 50 << 20
	// Memória do parse multipart; o resto vai para arquivo temporário.
	publishMultipartMemory = 8 << 20
)

type PostController struct {
	container Deps
}

func NewPostController(c Deps) *PostController {
	return &PostController{container: c}
}

// authorizePublish resolve canal + posse para os três destinos do
// compositor (publicar, código PostBuilder, agendar). Em erro já
// escreve no contexto e devolve ok=false.
func (ctrl *PostController) authorizePublish(ctx *gin.Context) (channel *dbmodels.Channel, channelID, userID int64, ok bool) {
	channelID, err := strconv.ParseInt(ctx.Param("channelId"), 10, 64)
	if err != nil {
		ctx.Error(errors.BadRequest("ID do canal inválido"))
		return nil, 0, 0, false
	}
	userID = ctx.GetInt64("userID")
	if userID == 0 {
		ctx.Error(errors.New(http.StatusUnauthorized, "Não autorizado"))
		return nil, 0, 0, false
	}
	roleValue, _ := ctx.Get("role")
	role, _ := roleValue.(auth.Role)
	privileged := role == auth.RoleAdmin || role == auth.RoleOwner

	channel, err = ctrl.container.ChannelService.GetChannelWithRelations(ctx.Request.Context(), channelID)
	if err != nil {
		ctx.Error(errors.ErrNotFound)
		return nil, 0, 0, false
	}
	if err := channelpost.EnsureCanPublish(channel, userID, privileged); err != nil {
		ctx.Error(err)
		return nil, 0, 0, false
	}
	if ctrl.container.TelegoBot == nil {
		ctx.Error(errors.New(http.StatusServiceUnavailable, "Bot indisponível para publicar agora"))
		return nil, 0, 0, false
	}
	return channel, channelID, userID, true
}

func (ctrl *PostController) PublishPostController(ctx *gin.Context) {
	channel, channelID, _, ok := ctrl.authorizePublish(ctx)
	if !ok {
		return
	}

	req, media, cleanup, err := parsePublishRequest(ctx)
	if cleanup != nil {
		defer cleanup()
	}
	if err != nil {
		ctx.Error(err)
		return
	}
	// Valida o payload (incl. row negativo dos extras) antes de enviar.
	if _, err := channelpost.NormalizedRequest(req, media); err != nil {
		ctx.Error(err)
		return
	}

	// Upload + envio podem demorar em vídeo grande: teto próprio,
	// sem herdar um cancelamento curto do request.
	publishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx.Request.Context()), 3*time.Minute)
	defer cancel()

	messageID, err := channelpost.Publish(publishCtx, ctrl.container.TelegoBot, channel,
		channelpost.PublishInputFromRequest(req, media))
	if err != nil {
		if appErr, ok := err.(*errors.AppError); ok {
			ctx.Error(appErr)
			return
		}
		// Erro do Telegram (bot sem permissão de postar, arquivo
		// recusado...): mensagem legível, sem vazar detalhe interno.
		logger.ErrorCtx(ctx.Request.Context(), "PUBLISH", "Falha ao publicar no canal %d: %v", channelID, err)
		ctx.Error(errors.New(http.StatusBadGateway, publishTelegramErrorMessage(err)))
		return
	}

	ctx.JSON(http.StatusOK, types.NewSuccessResponse(
		dto.PublishPostDTO{ChannelID: channelID, MessageID: messageID},
		"Post publicado no canal",
	))
}

// parsePublishRequest lê o payload JSON e a mídia opcional do
// multipart (ou o JSON puro). O cleanup fecha o arquivo enviado.
func parsePublishRequest(ctx *gin.Context) (types.PublishPostRequest, *channelpost.PublishMedia, func(), error) {
	var req types.PublishPostRequest

	contentType := ctx.ContentType()
	if contentType == "application/json" {
		if err := ctx.ShouldBindJSON(&req); err != nil {
			return req, nil, nil, errors.BadRequest("Dados inválidos: " + err.Error())
		}
		return req, nil, nil, nil
	}
	if !strings.HasPrefix(contentType, "multipart/form-data") {
		return req, nil, nil, errors.BadRequest("Envie multipart/form-data (payload + media) ou JSON")
	}

	if err := ctx.Request.ParseMultipartForm(publishMultipartMemory); err != nil {
		return req, nil, nil, errors.BadRequest("Não foi possível ler o envio: " + err.Error())
	}
	cleanup := func() {
		if ctx.Request.MultipartForm != nil {
			_ = ctx.Request.MultipartForm.RemoveAll()
		}
	}

	payload := ctx.PostForm("payload")
	if strings.TrimSpace(payload) == "" {
		return req, nil, cleanup, errors.BadRequest("Campo payload é obrigatório")
	}
	if err := json.Unmarshal([]byte(payload), &req); err != nil {
		return req, nil, cleanup, errors.BadRequest("Payload inválido: " + err.Error())
	}

	file, header, err := ctx.Request.FormFile("media")
	if err != nil {
		// Sem mídia é post de texto; outro erro de leitura é falha.
		if err == http.ErrMissingFile {
			return req, nil, cleanup, nil
		}
		return req, nil, cleanup, errors.BadRequest("Não foi possível ler a mídia enviada")
	}

	kind := publishMediaKind(header.Filename, header.Header.Get("Content-Type"))
	limit := int64(maxPublishMediaBytes)
	if kind == "photo" {
		limit = maxPublishPhotoBytes
	}
	if header.Size > limit {
		_ = file.Close()
		return req, nil, cleanup, errors.New(http.StatusRequestEntityTooLarge,
			fmt.Sprintf("Arquivo muito grande: máximo de %d MB para %s", limit>>20, publishKindLabel(kind)))
	}

	fullCleanup := func() {
		_ = file.Close()
		cleanup()
	}
	return req, &channelpost.PublishMedia{
		Kind:     kind,
		Filename: filepath.Base(header.Filename),
		Reader:   file,
	}, fullCleanup, nil
}

// PublishMediaKind expõe publishMediaKind para o upload do
// broadcast admin (mesmas regras de foto/vídeo/arquivo).
func PublishMediaKind(filename, contentType string) string {
	return publishMediaKind(filename, contentType)
}

// publishMediaKind decide como o arquivo entra no Telegram: imagem
// vira foto, vídeo vira vídeo, o resto vai como arquivo. GIF vai
// como arquivo para não perder a animação no sendPhoto.
func publishMediaKind(filename, contentType string) string {
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err == nil {
		switch {
		case mediaType == "image/gif":
			return "document"
		case strings.HasPrefix(mediaType, "image/"):
			return "photo"
		case strings.HasPrefix(mediaType, "video/"):
			return "video"
		}
	}
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".jpg", ".jpeg", ".png", ".webp":
		return "photo"
	case ".mp4", ".mov", ".mkv", ".webm", ".avi":
		return "video"
	default:
		return "document"
	}
}

func publishKindLabel(kind string) string {
	switch kind {
	case "photo":
		return "foto"
	case "video":
		return "vídeo"
	default:
		return "arquivo"
	}
}

// publishTelegramErrorMessage traduz os erros mais comuns do Bot
// API para algo que o dono do canal entende e consegue resolver.
func publishTelegramErrorMessage(err error) string {
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "not enough rights"), strings.Contains(msg, "chat_admin_required"),
		strings.Contains(msg, "need administrator"), strings.Contains(msg, "forbidden"):
		return "O bot não tem permissão para postar neste canal. Confira se ele é administrador com permissão de publicar mensagens."
	case strings.Contains(msg, "chat not found"):
		return "Canal não encontrado pelo Telegram. Confira se o bot ainda está no canal."
	case strings.Contains(msg, "file is too big"), strings.Contains(msg, "request entity too large"):
		return "O Telegram recusou o arquivo pelo tamanho. Tente um arquivo menor."
	case strings.Contains(msg, "wrong file identifier"), strings.Contains(msg, "failed to get http url content"),
		strings.Contains(msg, "wrong type of the web page content"):
		return "O Telegram não aceitou esse arquivo. Tente outro formato."
	case strings.Contains(msg, "caption is too long"), strings.Contains(msg, "message is too long"):
		return "Texto + legenda ficaram longos demais para o Telegram."
	case strings.Contains(msg, "can't parse entities"), strings.Contains(msg, "parse entities"):
		return "A formatação do texto ou da legenda foi recusada pelo Telegram."
	default:
		return "O Telegram recusou a publicação. Tente de novo em instantes."
	}
}
