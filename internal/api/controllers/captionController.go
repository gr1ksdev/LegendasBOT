package controllers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/leirbagxis/FreddyBot/internal/api/dto"
	"github.com/leirbagxis/FreddyBot/internal/api/types"
	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/pkg/errors"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/mymmrac/telego"
)

// Foto de perfil de canal não precisa de 10 MiB (M2): 2 MiB cobre a
// maior foto que o Telegram entrega e limita L1/Redis por canal.
const maxChannelPhotoBytes = 2 << 20

type CaptionController struct {
	container Deps
}

func NewCaptionController(container Deps) *CaptionController {
	return &CaptionController{
		container: container,
	}
}

func (c *CaptionController) UpdateDefaultCaptionController(ctx *gin.Context) {
	channelIdStr := ctx.Param("channelId")
	channelId, err := strconv.ParseInt(channelIdStr, 10, 64)
	if err != nil {
		ctx.Error(errors.BadRequest("ID do canal inválido"))
		return
	}

	var captionData types.CaptionDefaultUpdateRequest
	if err := ctx.ShouldBindJSON(&captionData); err != nil {
		ctx.Error(errors.BadRequest("Dados inválidos: " + err.Error()))
		return
	}

	rowsAffected, err := c.container.CaptionService.UpdateDefaultCaption(ctx, channelId, captionData)
	if err != nil {
		ctx.Error(err)
		return
	}

	// ── Baixar emojis personalizados em background ──
	userID, _ := ctx.Get("userID")
	if uid, ok := userID.(int64); ok && c.container.EmojiService.TextContainsEmoji(captionData.Caption) {
		go func(uID int64, caption string) {
			// Desacoplado da request (que ja respondeu), mas com prazo.
			bgCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := c.container.EmojiService.EnsureEmojisForText(bgCtx, uID, caption); err != nil {
				// Apenas loga, não quebra o fluxo
			}
		}(uid, captionData.Caption)
	}

	ctx.JSON(http.StatusOK, types.NewSuccessResponse(dto.RowsAffectedDTO{RowsAffected: rowsAffected}, "Legenda padrão atualizada com sucesso"))
}

func (c *CaptionController) UpdateNewPackCaptionController(ctx *gin.Context) {
	channelIdStr := ctx.Param("channelId")
	channelId, err := strconv.ParseInt(channelIdStr, 10, 64)
	if err != nil {
		ctx.Error(errors.BadRequest("ID do canal inválido"))
		return
	}

	var captionData types.NewPackCaptionUpdateRequest
	if err := ctx.ShouldBindJSON(&captionData); err != nil {
		ctx.Error(errors.BadRequest("Dados inválidos: " + err.Error()))
		return
	}

	rowsAffected, err := c.container.CaptionService.UpdateNewPackCaption(ctx, channelId, captionData)
	if err != nil {
		ctx.Error(err)
		return
	}

	// ── Baixar emojis personalizados em background ──
	captionText := captionData.Text()
	userID, _ := ctx.Get("userID")
	if uid, ok := userID.(int64); ok && c.container.EmojiService.TextContainsEmoji(captionText) {
		go func(uID int64, caption string) {
			bgCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			_ = c.container.EmojiService.EnsureEmojisForText(bgCtx, uID, caption)
		}(uid, captionText)
	}

	ctx.JSON(http.StatusOK, types.NewSuccessResponse(dto.RowsAffectedDTO{RowsAffected: rowsAffected}, "Legenda de novos packs atualizada com sucesso"))
}

func (c *CaptionController) UpdateReactionsController(ctx *gin.Context) {
	channelIdStr := ctx.Param("channelId")
	channelId, err := strconv.ParseInt(channelIdStr, 10, 64)
	if err != nil {
		ctx.Error(errors.BadRequest("ID do canal inválido"))
		return
	}

	var reactionsData types.ReactionsUpdateRequest
	if err := ctx.ShouldBindJSON(&reactionsData); err != nil {
		ctx.Error(errors.BadRequest("Dados inválidos: " + err.Error()))
		return
	}

	rowsAffected, err := c.container.CaptionService.UpdateReactions(ctx, channelId, reactionsData)
	if err != nil {
		ctx.Error(err)
		return
	}

	ctx.JSON(http.StatusOK, types.NewSuccessResponse(dto.RowsAffectedDTO{RowsAffected: rowsAffected}, "Reações atualizadas com sucesso"))
}

func (c *CaptionController) UpdateReactionPositionController(ctx *gin.Context) {
	channelIdStr := ctx.Param("channelId")
	channelId, err := strconv.ParseInt(channelIdStr, 10, 64)
	if err != nil {
		ctx.Error(errors.BadRequest("ID do canal inválido"))
		return
	}

	var posData types.ReactionPositionUpdateRequest
	if err := ctx.ShouldBindJSON(&posData); err != nil {
		ctx.Error(errors.BadRequest("Dados inválidos: " + err.Error()))
		return
	}

	rowsAffected, err := c.container.CaptionService.UpdateReactionPosition(ctx, channelId, posData)
	if err != nil {
		ctx.Error(err)
		return
	}

	ctx.JSON(http.StatusOK, types.NewSuccessResponse(dto.RowsAffectedDTO{RowsAffected: rowsAffected}, "Posição das reações atualizada com sucesso"))
}

func (c *CaptionController) UpdateNativeReactionsController(ctx *gin.Context) {
	channelIdStr := ctx.Param("channelId")
	channelId, err := strconv.ParseInt(channelIdStr, 10, 64)
	if err != nil {
		ctx.Error(errors.BadRequest("ID do canal inválido"))
		return
	}

	var req types.NativeReactionsUpdateRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(errors.BadRequest("Dados inválidos: " + err.Error()))
		return
	}

	if err := c.container.CaptionService.UpdateNativeReactions(ctx, channelId, req.NativeReactions); err != nil {
		ctx.Error(err)
		return
	}

	ctx.JSON(http.StatusOK, types.NewSuccessResponse[any](nil, "Reações nativas atualizadas"))
}

func (c *CaptionController) UpdateNativeReactionModeController(ctx *gin.Context) {
	channelIdStr := ctx.Param("channelId")
	channelId, err := strconv.ParseInt(channelIdStr, 10, 64)
	if err != nil {
		ctx.Error(errors.BadRequest("ID do canal inválido"))
		return
	}

	var req types.NativeReactionModeRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(errors.BadRequest("Dados inválidos: " + err.Error()))
		return
	}

	if err := c.container.CaptionService.UpdateNativeReactionMode(ctx, channelId, req.Mode); err != nil {
		ctx.Error(err)
		return
	}

	ctx.JSON(http.StatusOK, types.NewSuccessResponse[any](nil, "Modo de reações nativas atualizado"))
}

func (c *CaptionController) UpdateNativeReactionsEnabledController(ctx *gin.Context) {
	channelIdStr := ctx.Param("channelId")
	channelId, err := strconv.ParseInt(channelIdStr, 10, 64)
	if err != nil {
		ctx.Error(errors.BadRequest("ID do canal inválido"))
		return
	}

	var req types.NativeReactionsEnabledRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(errors.BadRequest("Dados inválidos: " + err.Error()))
		return
	}

	if err := c.container.CaptionService.UpdateNativeReactionsEnabled(ctx, channelId, req.Enabled); err != nil {
		ctx.Error(err)
		return
	}

	ctx.JSON(http.StatusOK, types.NewSuccessResponse[any](nil, "Reações nativas "+map[bool]string{true: "ativadas", false: "desativadas"}[req.Enabled]))
}

func downloadTelegramFile(ctx context.Context, client *http.Client, downloadURL string, maxBytes int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return nil, fmt.Errorf("montar download do Telegram: %s", logger.RedactErr(err))
	}
	resp, err := client.Do(req)
	if err != nil {
		// URL de download carrega o token do bot (A11).
		return nil, fmt.Errorf("download do Telegram: %s", logger.RedactErr(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("telegram returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("telegram file exceeds %d bytes", maxBytes)
	}
	return data, nil
}

// GetChannelPhotoController busca a foto do canal no servidor sem expor a URL de download do Telegram, com cache L1/L2 e suporte a ETag/304.
func (c *CaptionController) GetChannelPhotoController(ctx *gin.Context) {
	channelIdStr := ctx.Param("channelId")
	channelId, err := strconv.ParseInt(channelIdStr, 10, 64)
	if err != nil {
		ctx.Error(errors.BadRequest("ID do canal inválido"))
		return
	}

	// 1. Tenta recuperar do cache L1/L2
	if c.container.CacheService != nil {
		if cached, err := c.container.CacheService.GetChannelPhoto(ctx.Request.Context(), channelId); err == nil && cached != nil && len(cached.Data) > 0 {
			if clientETag := ctx.GetHeader("If-None-Match"); clientETag != "" && clientETag == cached.ETag {
				ctx.Header("Cache-Control", "private, max-age=86400, stale-while-revalidate=604800")
				ctx.Header("ETag", cached.ETag)
				ctx.Status(http.StatusNotModified)
				return
			}

			ctx.Header("Cache-Control", "private, max-age=86400, stale-while-revalidate=604800")
			ctx.Header("ETag", cached.ETag)
			ctx.Data(http.StatusOK, cached.ContentType, cached.Data)
			return
		}
	}

	// 2. Info do canal (GetChat) cacheada por minutos: canal sem foto
	// não bate na Bot API a cada abertura do dashboard, e com foto o
	// file_id vem do cache. Fail-open: miss/Redis fora segue o fluxo
	// direto abaixo. Erro do GetChat não é cacheado.
	var photoBigFileID string
	if c.container.CacheService != nil {
		if info, err := c.container.CacheService.GetChatInfo(ctx.Request.Context(), channelId); err == nil && info != nil {
			if !info.HasPhoto || info.PhotoBigFileID == "" {
				ctx.Error(errors.New(http.StatusNotFound, "Este canal não possui foto"))
				return
			}
			photoBigFileID = info.PhotoBigFileID
		}
	}

	// 3. Cache miss: buscar via Telegram Bot API
	bot := c.container.TelegoBot
	if bot == nil {
		ctx.Error(errors.New(http.StatusServiceUnavailable, "Serviço do bot indisponível"))
		return
	}

	tgCtx, cancel := context.WithTimeout(ctx.Request.Context(), 15*time.Second)
	defer cancel()

	if photoBigFileID == "" {
		chat, err := bot.GetChat(tgCtx, &telego.GetChatParams{
			ChatID: telego.ChatID{ID: channelId},
		})
		if err != nil || chat == nil {
			ctx.Error(errors.New(http.StatusNotFound, "Canal não encontrado ou sem foto"))
			return
		}

		info := &cache.CachedChatInfo{
			ID:       channelId,
			Title:    chat.Title,
			Username: chat.Username,
			Type:     chat.Type,
		}
		if chat.Photo != nil {
			info.HasPhoto = chat.Photo.BigFileID != ""
			info.PhotoBigFileID = chat.Photo.BigFileID
			info.PhotoSmallFileID = chat.Photo.SmallFileID
		}
		if c.container.CacheService != nil {
			_ = c.container.CacheService.SetChatInfo(ctx.Request.Context(), info)
		}

		if !info.HasPhoto {
			ctx.Error(errors.New(http.StatusNotFound, "Este canal não possui foto"))
			return
		}
		photoBigFileID = info.PhotoBigFileID
	}

	file, err := bot.GetFile(tgCtx, &telego.GetFileParams{
		FileID: photoBigFileID,
	})
	if err != nil || file == nil || file.FilePath == "" {
		ctx.Error(errors.New(http.StatusNotFound, "Não foi possível obter a foto"))
		return
	}

	data, err := downloadTelegramFile(ctx.Request.Context(), &http.Client{Timeout: 15 * time.Second}, bot.FileDownloadURL(file.FilePath), maxChannelPhotoBytes)
	if err != nil {
		ctx.Error(errors.New(http.StatusBadGateway, "Não foi possível baixar a foto"))
		return
	}

	contentType := mime.TypeByExtension(filepath.Ext(file.FilePath))
	if contentType == "" {
		contentType = "image/jpeg"
	}

	// Gerar ETag
	etag := fmt.Sprintf(`W/"photo-%d-%s"`, channelId, file.FileUniqueID)
	if file.FileUniqueID == "" {
		h := sha256.Sum256(data)
		etag = fmt.Sprintf(`W/"photo-%d-%s"`, channelId, hex.EncodeToString(h[:8]))
	}

	// Salvar em cache L1/L2 (24h)
	if c.container.CacheService != nil {
		cachedPhoto := &cache.CachedChannelPhoto{
			Data:        data,
			ContentType: contentType,
			ETag:        etag,
		}
		_ = c.container.CacheService.SetChannelPhoto(ctx.Request.Context(), channelId, cachedPhoto, 24*time.Hour)
	}

	if clientETag := ctx.GetHeader("If-None-Match"); clientETag != "" && clientETag == etag {
		ctx.Header("Cache-Control", "private, max-age=86400, stale-while-revalidate=604800")
		ctx.Header("ETag", etag)
		ctx.Status(http.StatusNotModified)
		return
	}

	ctx.Header("Cache-Control", "private, max-age=86400, stale-while-revalidate=604800")
	ctx.Header("ETag", etag)
	ctx.Data(http.StatusOK, contentType, data)
}
