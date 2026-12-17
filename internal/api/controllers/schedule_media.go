package controllers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/pkg/errors"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/mymmrac/telego"
)

// Mídia do agendamento para a dashboard: o snapshot guarda só o
// file_id, então o preview/card resolvem o arquivo aqui — posse
// validada, getFile na Bot API e proxy/stream dos bytes. A URL com
// token nunca sai do servidor.

type scheduleMediaRef struct {
	FileID string
	Type   string
	Name   string
}

// parseScheduleMediaRef extrai file_id/tipo/nome do PostData
// (snapshot dashboard_post ou PostBuilder antigo).
func parseScheduleMediaRef(postData string) (scheduleMediaRef, bool) {
	var raw struct {
		MediaFileID  string `json:"mediaFileId"`
		LegacyFileID string `json:"media_file_id"`
		MediaType    string `json:"mediaType"`
		LegacyType   string `json:"media_type"`
		MediaName    string `json:"mediaName"`
		LegacyName   string `json:"media_name"`
	}
	if err := json.Unmarshal([]byte(postData), &raw); err != nil {
		return scheduleMediaRef{}, false
	}
	ref := scheduleMediaRef{
		FileID: strings.TrimSpace(raw.MediaFileID),
		Type:   strings.TrimSpace(raw.MediaType),
		Name:   strings.TrimSpace(raw.MediaName),
	}
	if ref.FileID == "" {
		ref.FileID = strings.TrimSpace(raw.LegacyFileID)
	}
	if ref.Type == "" {
		ref.Type = strings.TrimSpace(raw.LegacyType)
	}
	if ref.Name == "" {
		ref.Name = strings.TrimSpace(raw.LegacyName)
	}
	return ref, ref.FileID != ""
}

// authorizeScheduleMedia valida posse e devolve a referência da
// mídia; alheio e inexistente são o mesmo 404 (sem oráculo).
func authorizeScheduleMedia(schedule *models.ScheduledPost, userID int64) (scheduleMediaRef, int, error) {
	if schedule == nil {
		return scheduleMediaRef{}, http.StatusNotFound, fmt.Errorf("agendamento não encontrado")
	}
	if userID == 0 || schedule.OwnerID != userID {
		return scheduleMediaRef{}, http.StatusNotFound, fmt.Errorf("agendamento não encontrado")
	}
	ref, ok := parseScheduleMediaRef(schedule.PostData)
	if !ok {
		return scheduleMediaRef{}, http.StatusNotFound, fmt.Errorf("agendamento sem mídia")
	}
	return ref, 0, nil
}

// scheduleMediaContentType decide o tipo servido por allowlist: o
// Content-Type do upstream/extensão do nome (controlados pelo
// usuário) NÃO são repassados inline — HTML/SVG same-origin viraria
// XSS no preview. Fora da allowlist vira octet-stream + download.
func scheduleMediaContentType(ref scheduleMediaRef, filePath, upstream string) string {
	ext := strings.ToLower(filepath.Ext(filePath))
	if ext == "" {
		ext = strings.ToLower(filepath.Ext(ref.Name))
	}
	switch ext {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".mp4", ".m4v":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".mov":
		return "video/quicktime"
	case ".mp3":
		return "audio/mpeg"
	case ".ogg", ".oga", ".opus":
		return "audio/ogg"
	case ".pdf":
		return "application/pdf"
	}
	switch ref.Type {
	case "photo":
		return "image/jpeg"
	case "video", "animation", "gif":
		return "video/mp4"
	case "audio", "voice":
		return "audio/mpeg"
	case "sticker":
		return "image/webp"
	default:
		return "application/octet-stream"
	}
}

// proxyScheduleMedia faz stream do arquivo do Telegram para a
// resposta, repassando Range (player de vídeo) e cache privado.
func proxyScheduleMedia(ctx *gin.Context, client *http.Client, downloadURL string, ref scheduleMediaRef, filePath, etag string) error {
	if etag != "" {
		ctx.Header("ETag", etag)
		ctx.Header("Cache-Control", "private, max-age=86400")
		if match := ctx.GetHeader("If-None-Match"); match != "" && match == etag {
			ctx.AbortWithStatus(http.StatusNotModified)
			return nil
		}
	}

	reqCtx, cancel := context.WithTimeout(ctx.Request.Context(), 60*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return err
	}
	if rangeHeader := ctx.GetHeader("Range"); rangeHeader != "" {
		req.Header.Set("Range", rangeHeader)
	}

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("download de mídia do Telegram: %s", logger.RedactErr(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return fmt.Errorf("telegram file download: status %d", resp.StatusCode)
	}

	contentType := scheduleMediaContentType(ref, filePath, resp.Header.Get("Content-Type"))
	ctx.Header("Content-Type", contentType)
	ctx.Header("X-Content-Type-Options", "nosniff")
	ctx.Header("Content-Security-Policy", "default-src 'none'; sandbox")
	ctx.Header("Cache-Control", "private, max-age=86400")
	ctx.Header("Accept-Ranges", "bytes")
	if contentRange := resp.Header.Get("Content-Range"); contentRange != "" {
		ctx.Header("Content-Range", contentRange)
	}
	if resp.ContentLength >= 0 {
		ctx.Header("Content-Length", strconv.FormatInt(resp.ContentLength, 10))
	}
	disposition := "inline"
	if contentType == "application/octet-stream" {
		disposition = "attachment"
	}
	if name := filepath.Base(ref.Name); name != "" && name != "." && name != "/" {
		ctx.Header("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": name}))
	} else if disposition == "attachment" {
		ctx.Header("Content-Disposition", "attachment")
	}
	ctx.Status(resp.StatusCode)
	_, err = io.Copy(ctx.Writer, resp.Body)
	return err
}

// GetScheduleMedia serve a mídia de um agendamento do dono
// (GET /api/schedule/:id/media) para o preview e a miniatura.
func (ctrl *SchedulerController) GetScheduleMedia(ctx *gin.Context) {
	userID := ctx.GetInt64("userID")
	schedule, err := ctrl.container.SchedulerService.GetScheduleByID(ctx, ctx.Param("id"))
	if err != nil {
		ctx.Error(errors.New(http.StatusNotFound, "Agendamento não encontrado"))
		return
	}
	ref, status, err := authorizeScheduleMedia(schedule, userID)
	if err != nil {
		ctx.Error(errors.New(status, err.Error()))
		return
	}

	bot := ctrl.container.TelegoBot
	if bot == nil {
		ctx.Error(errors.New(http.StatusServiceUnavailable, "Serviço do bot indisponível"))
		return
	}
	tgCtx, cancel := context.WithTimeout(ctx.Request.Context(), 15*time.Second)
	defer cancel()
	file, err := bot.GetFile(tgCtx, &telego.GetFileParams{FileID: ref.FileID})
	if err != nil || file == nil || file.FilePath == "" {
		ctx.Error(errors.New(http.StatusNotFound, "Mídia do agendamento não encontrada"))
		return
	}

	etag := ""
	if file.FileUniqueID != "" {
		etag = fmt.Sprintf(`W/"schedule-media-%s"`, file.FileUniqueID)
	}
	client := &http.Client{Timeout: 60 * time.Second}
	if err := proxyScheduleMedia(ctx, client, bot.FileDownloadURL(file.FilePath), ref, file.FilePath, etag); err != nil {
		if !ctx.Writer.Written() {
			ctx.Error(errors.New(http.StatusBadGateway, "Não foi possível baixar a mídia"))
		}
	}
}
