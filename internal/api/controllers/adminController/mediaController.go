package admincontroller

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/leirbagxis/FreddyBot/internal/api/dto"
	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/pkg/config"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/mymmrac/telego"
)

// Cache de mídia do admin com teto em bytes (M1): antes era sync.Map
// sem limite com itens de até 20 MiB — 100 previews = 1-2 GiB de heap.
const (
	mediaMemCacheMaxBytes   = 64 << 20
	mediaRedisCacheMaxBytes = 8 << 20
	mediaCacheTTL           = 24 * time.Hour
)

type MediaController struct {
	container Deps
	memCache  *cache.ByteLRU
}

func NewMediaController(c Deps) *MediaController {
	return &MediaController{
		container: c,
		memCache:  cache.NewByteLRU(mediaMemCacheMaxBytes, mediaCacheTTL),
	}
}

// safeMediaContentType decide o Content-Type servido: só tipos de
// mídia conhecidos passam; o resto (HTML, SVG, executável) vira
// octet-stream com download, para documento pré-visualizado não virar
// XSS same-origin. O sniff dos bytes manda: declarado imagem mas
// conteúdo HTML também é rebaixado.
func safeMediaContentType(declared string, data []byte) (contentType string, attachment bool) {
	declared = strings.ToLower(strings.TrimSpace(strings.Split(declared, ";")[0]))
	sniffed := http.DetectContentType(data)
	if strings.HasPrefix(sniffed, "text/html") || strings.HasPrefix(sniffed, "image/svg") {
		return "application/octet-stream", true
	}
	switch declared {
	case "image/jpeg", "image/png", "image/gif", "image/webp",
		"video/mp4", "video/webm", "video/quicktime",
		"audio/mpeg", "audio/ogg", "audio/mp4", "audio/wav",
		"application/pdf":
		return declared, false
	}
	// Sem tipo declarado confiável: usa o sniff se for mídia segura.
	sniffed = strings.Split(sniffed, ";")[0]
	switch sniffed {
	case "image/jpeg", "image/png", "image/gif", "image/webp", "application/pdf":
		return sniffed, false
	}
	return "application/octet-stream", true
}

func serveMedia(ctx *gin.Context, declaredType string, data []byte) {
	contentType, attachment := safeMediaContentType(declaredType, data)
	ctx.Header("X-Content-Type-Options", "nosniff")
	ctx.Header("Content-Security-Policy", "default-src 'none'; sandbox")
	if attachment {
		ctx.Header("Content-Disposition", "attachment")
	}
	ctx.Data(http.StatusOK, contentType, data)
}

func (c *MediaController) GetMediaPreview(ctx *gin.Context) {
	fileID := ctx.Param("fileId")
	if fileID == "" {
		ctx.JSON(http.StatusBadRequest, dto.MediaErrorDTO{Error: "fileId is required"})
		return
	}

	etag := fmt.Sprintf("\"%s\"", fileID)
	// Rota admin autenticada: cache privado, nunca público/imutável.
	ctx.Header("Cache-Control", "private, max-age=86400")
	ctx.Header("ETag", etag)

	if match := ctx.GetHeader("If-None-Match"); match == etag {
		ctx.Status(http.StatusNotModified)
		return
	}

	// 1. MemCache check (LRU com teto em bytes + TTL)
	if cached, ok := c.memCache.Get(fileID); ok {
		serveMedia(ctx, cached.ContentType, cached.Data)
		return
	}

	// 2. Redis check
	redisClient := cache.GetRedisClient()
	redisKey := "media_preview:" + fileID
	if redisClient != nil {
		if raw, err := redisClient.Get(ctx.Request.Context(), redisKey).Bytes(); err == nil && len(raw) > 0 {
			if splitIdx := bytes.IndexByte(raw, '\n'); splitIdx > 0 {
				ct := string(raw[:splitIdx])
				d := raw[splitIdx+1:]
				c.memCache.Put(fileID, ct, "", d)
				serveMedia(ctx, ct, d)
				return
			}
		}
	}

	bot := c.container.TelegoBot
	tgCtx, cancel := context.WithTimeout(ctx.Request.Context(), 15*time.Second)
	defer cancel()
	file, err := bot.GetFile(tgCtx, &telego.GetFileParams{FileID: fileID})
	if err != nil {
		logger.ErrorCtx(ctx.Request.Context(), "API", "Erro ao obter file do Telegram: %s", logger.RedactErr(err))
		ctx.JSON(http.StatusInternalServerError, dto.MediaErrorDTO{Error: "Failed to get file info from Telegram"})
		return
	}

	telegramURL := fmt.Sprintf("https://api.telegram.org/file/bot%s/%s", config.TelegramBotToken, file.FilePath)

	// Fazer o download da imagem do Telegram e servir os bytes
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Get(telegramURL)
	if err != nil {
		logger.ErrorCtx(ctx.Request.Context(), "API", "Erro ao baixar arquivo do Telegram: %s", logger.RedactErr(err))
		ctx.JSON(http.StatusInternalServerError, dto.MediaErrorDTO{Error: "Failed to download file from Telegram"})
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		ctx.JSON(http.StatusBadGateway, dto.MediaErrorDTO{Error: "Telegram returned non-200 status"})
		return
	}

	const maxMediaPreviewBytes int64 = 20 << 20
	if resp.ContentLength > maxMediaPreviewBytes {
		ctx.JSON(http.StatusRequestEntityTooLarge, dto.MediaErrorDTO{Error: "Media preview is too large"})
		return
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxMediaPreviewBytes+1))
	if err != nil {
		logger.ErrorCtx(ctx.Request.Context(), "API", "Erro ao ler arquivo do Telegram: %s", logger.RedactErr(err))
		ctx.JSON(http.StatusBadGateway, dto.MediaErrorDTO{Error: "Failed to read media from Telegram"})
		return
	}
	if int64(len(data)) > maxMediaPreviewBytes {
		ctx.JSON(http.StatusRequestEntityTooLarge, dto.MediaErrorDTO{Error: "Media preview is too large"})
		return
	}

	// Copiar headers relevantes (especialmente Content-Type)
	contentType := resp.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	// Guardar em memória (LRU limitado) e Redis (só itens menores,
	// TTL de 24h em vez de 7 dias sem teto de chaves).
	c.memCache.Put(fileID, contentType, "", data)
	if redisClient != nil && int64(len(data)) <= mediaRedisCacheMaxBytes {
		payload := append([]byte(contentType+"\n"), data...)
		_ = redisClient.Set(ctx.Request.Context(), redisKey, payload, mediaCacheTTL).Err()
	}

	serveMedia(ctx, contentType, data)
}
