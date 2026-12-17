package admincontroller

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/leirbagxis/FreddyBot/internal/api/dto"
	"github.com/leirbagxis/FreddyBot/internal/api/types"
	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/container"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
	channelpost "github.com/leirbagxis/FreddyBot/internal/telegram/events/channelPost"
	"github.com/leirbagxis/FreddyBot/internal/utils"
	"github.com/leirbagxis/FreddyBot/pkg/errors"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/redis/go-redis/v9"
)

type UsersAdminController struct {
	container Deps
}

func NewUsersAdminController(app Deps) *UsersAdminController {
	return &UsersAdminController{
		container: app,
	}
}

type NoticeRequest struct {
	Message   string  `json:"message"`
	Target    string  `json:"target"`
	TargetID  int64   `json:"targetId"`
	TargetIDs []int64 `json:"targetIds"`
	ImageUrl  string  `json:"imageUrl"`
	MediaType string  `json:"mediaType"`
	// DeleteAfterMinutes: exclusão automática após o envio
	// (0 = não excluir). Acima de 2880 (48h, limite do Telegram
	// para apagar mensagem em chat privado) só com alcance
	// somente-canais.
	DeleteAfterMinutes int `json:"deleteAfterMinutes"`
	Buttons            []struct {
		Text  string `json:"text"`
		Type  string `json:"type"`
		Value string `json:"value"`
	} `json:"buttons"`
}

func (c *UsersAdminController) GetAllUsersAdminController(ctx *gin.Context) {
	users, err := c.container.UserService.GetAllUsersWithChannels(ctx)

	if err != nil {
		ctx.Error(err)
		return
	}

	ctx.JSON(http.StatusOK, types.NewSuccessResponse(dto.ToUserFullDTOs(users)))
}

// UpdateUserAdminController alterna o status de admin. Tier
// owner-only + guardas de alvo (auditoria S1).
func (c *UsersAdminController) UpdateUserAdminController(ctx *gin.Context) {
	if !requireOwner(ctx, c.container, "toggle_admin") {
		return
	}
	userID, err := strconv.ParseInt(ctx.Param("userId"), 10, 64)
	if err != nil {
		ctx.Error(errors.BadRequest("ID de usuário inválido"))
		return
	}
	if !guardToggleTarget(ctx, c.container, "toggle_admin", userID) {
		return
	}

	newValue, err := c.container.UserService.UpdateUserAdmin(ctx, userID)
	if err != nil {
		ctx.Error(err)
		return
	}

	c.audit(ctx, "toggle_admin", fmt.Sprintf("user:%d", userID), map[string]any{"is_admin": newValue})
	ctx.JSON(http.StatusOK, types.NewSuccessResponse(dto.UserAdminFlagDTO{IsAdmin: newValue}, "Status de admin atualizado"))
}

// UpdateUserBlacklistController alterna a blacklist. Tier owner-only
// + guardas de alvo (auditoria S1: admin não blacklistava mais o
// owner nem a si mesmo).
func (c *UsersAdminController) UpdateUserBlacklistController(ctx *gin.Context) {
	if !requireOwner(ctx, c.container, "toggle_blacklist") {
		return
	}
	userID, err := strconv.ParseInt(ctx.Param("userId"), 10, 64)
	if err != nil {
		ctx.Error(errors.BadRequest("ID de usuário inválido"))
		return
	}
	if !guardToggleTarget(ctx, c.container, "toggle_blacklist", userID) {
		return
	}

	newValue, err := c.container.UserService.UpdateUserBlacklist(ctx, userID)
	if err != nil {
		ctx.Error(err)
		return
	}

	c.audit(ctx, "toggle_blacklist", fmt.Sprintf("user:%d", userID), map[string]any{"is_blacklisted": newValue})
	ctx.JSON(http.StatusOK, types.NewSuccessResponse(dto.UserBlacklistFlagDTO{IsBlacklisted: newValue}, "Status de blacklist atualizado"))
}

func (c *UsersAdminController) GetAdminOverview(ctx *gin.Context) {
	users, err := c.container.UserService.GetAllUsersWithChannels(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}

	channels, err := c.container.ChannelService.GetAllChannels(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}

	ctx.JSON(http.StatusOK, types.NewSuccessResponse(dto.AdminOverviewDTO{
		Channels: dto.ToChannelFullDTOs(channels),
		Users:    dto.ToUserFullDTOs(users),
	}))
}

// Limites de validação do broadcast (auditoria B8). O teto de texto
// é o do Telegram para sendMessage; com mídia, a legenda aceita
// 1024 — o envio falharia por destinatário, então valida aqui.
const (
	maxNoticeTextLen     = 4096
	maxNoticeCaptionLen  = 1024
	maxNoticeButtons     = 10
	maxNoticeTargetIDs   = 1000
	noticeIdempotencyTTL = 24 * time.Hour
	// Teto da exclusão automática (30 dias): acima disso o
	// auto-delete vira arquivo morto no banco/fila.
	maxNoticeDeleteAfterMinutes = 43200
)

// validateNotice valida o pedido ANTES de enfileirar qualquer job
// (B8: antes respondia 200 e o inválido virava no-op silencioso).
// Retorna a mensagem de erro para o cliente (400) ou "" se válido.
func validateNotice(notice NoticeRequest) string {
	return validateNoticeWithUpload(notice, false)
}

// validateNoticeWithUpload é o validateNotice sabendo se veio
// arquivo no multipart (mídia conta p/ legenda e mensagem vazia).
func validateNoticeWithUpload(notice NoticeRequest, hasUpload bool) string {
	hasMedia := strings.TrimSpace(notice.ImageUrl) != "" || hasUpload
	if strings.TrimSpace(notice.Message) == "" && !hasMedia {
		return "Mensagem vazia"
	}
	limit := maxNoticeTextLen
	if hasMedia {
		limit = maxNoticeCaptionLen
	}
	if len([]rune(notice.Message)) > limit {
		return fmt.Sprintf("Mensagem excede o limite de %d caracteres", limit)
	}
	if len(notice.ImageUrl) > 2048 {
		return "imageUrl muito longa"
	}
	switch notice.MediaType {
	case "", "photo", "video", "animation", "document":
	default:
		return "mediaType inválido (use photo, video, animation ou document)"
	}
	if notice.DeleteAfterMinutes < 0 {
		return "deleteAfterMinutes inválido"
	}
	if notice.DeleteAfterMinutes > maxNoticeDeleteAfterMinutes {
		return fmt.Sprintf("deleteAfterMinutes acima do máximo de %d minutos (30 dias)", maxNoticeDeleteAfterMinutes)
	}
	// Telegram só apaga mensagem em chat privado até 48h depois;
	// alcance com usuários acima disso excluiria só nos canais e
	// falharia no privado — recusa antes de enfileirar.
	if notice.DeleteAfterMinutes > 2880 && notice.Target != "channels" && notice.Target != "channel_ids" {
		return "deleteAfterMinutes acima de 2880 (48h) só é permitido com alcance somente canais"
	}
	if len(notice.Buttons) > maxNoticeButtons {
		return fmt.Sprintf("Máximo de %d botões", maxNoticeButtons)
	}
	for _, btn := range notice.Buttons {
		if strings.TrimSpace(btn.Text) == "" || strings.TrimSpace(btn.Value) == "" {
			return "Botão sem texto ou valor"
		}
		if len([]rune(btn.Text)) > 64 {
			return "Texto de botão muito longo (máximo 64 caracteres)"
		}
		// Só botão URL: callback arbitrário dispararia ação no clique
		// do usuário (accept-claim:, pb-send-apply: etc.).
		if btn.Type != "url" {
			return "Botões de broadcast só podem ser do tipo url"
		}
		if !utils.IsValidButtonURL(btn.Value) {
			return "URL de botão inválida"
		}
	}
	switch notice.Target {
	case "single":
		if notice.TargetID == 0 {
			return "targetId é obrigatório para target=single"
		}
	case "user_ids", "channel_ids":
		if len(notice.TargetIDs) == 0 {
			return "targetIds é obrigatório para target=" + notice.Target
		}
		if len(notice.TargetIDs) > maxNoticeTargetIDs {
			return fmt.Sprintf("Máximo de %d destinatários por pedido", maxNoticeTargetIDs)
		}
		for _, id := range notice.TargetIDs {
			if id == 0 {
				return "targetIds contém ID inválido (0)"
			}
		}
	case "users", "channels", "all":
	default:
		return "target inválido (use single, user_ids, channel_ids, users, channels ou all)"
	}
	return ""
}

// noticeRedisClientFn permite injetar o cliente Redis em teste.
var noticeRedisClientFn = cache.GetRedisClient

// claimNoticeIdempotency reivindica a Idempotency-Key no Redis
// (SET NX, TTL 24h). Retorna (duplicate, claimed): duplicate=true se
// a chave já existia (pedido repetido — não enfileirar de novo);
// claimed=false quando não há chave ou o Redis está fora (fail-open:
// sem Redis não dá para deduplicar, o broadcast segue).
func claimNoticeIdempotency(ctx context.Context, actor int64, key string) (duplicate bool) {
	key = strings.TrimSpace(key)
	if key == "" {
		return false
	}
	if len(key) > 128 {
		key = key[:128]
	}
	client := noticeRedisClientFn()
	if client == nil {
		logger.WarnCtx(ctx, "API", "Broadcast: Redis indisponível, Idempotency-Key não deduplicada")
		return false
	}
	redisKey := fmt.Sprintf("notice:idempotency:%d:%s", actor, key)
	ok, err := client.SetNX(ctx, redisKey, "1", noticeIdempotencyTTL).Result()
	if err != nil {
		if err == redis.Nil {
			return false
		}
		logger.WarnCtx(ctx, "API", "Broadcast: erro ao reivindicar Idempotency-Key: %v", err)
		return false
	}
	return !ok
}

// SendNoticeAdminController valida, resolve os destinatários,
// enfileira na fila durável e responde quantos jobs entraram (B8).
// Aceita Idempotency-Key: repetir o POST com a mesma chave não
// duplica o broadcast.
func (c *UsersAdminController) SendNoticeAdminController(ctx *gin.Context) {
	notice, media, cleanup, err := parseNoticeRequest(ctx)
	if cleanup != nil {
		defer cleanup()
	}
	if err != nil {
		ctx.Error(err)
		return
	}
	if media != nil && strings.TrimSpace(notice.ImageUrl) != "" {
		ctx.Error(errors.BadRequest("Envie imageUrl ou arquivo de mídia, não os dois"))
		return
	}
	if media != nil {
		// O tipo real vem do arquivo, não do payload.
		notice.MediaType = media.Kind
	}
	if msg := validateNoticeWithUpload(notice, media != nil); msg != "" {
		ctx.Error(errors.BadRequest(msg))
		return
	}

	reqCtx := ctx.Request.Context()
	if claimNoticeIdempotency(reqCtx, actorID(ctx), ctx.GetHeader("Idempotency-Key")) {
		ctx.JSON(http.StatusOK, types.NewSuccessResponse(
			dto.NoticeEnqueuedDTO{Enqueued: 0, Duplicate: true},
			"Broadcast já enfileirado (Idempotency-Key repetida)"))
		return
	}

	// Upload vira file_id via staging no chat privado do admin
	// (mesmo caminho do compositor): o broadcast inteiro reusa o
	// file_id, sem re-upload por destinatário. Exige /start prévio
	// do admin no bot; pode gerar notificação passageira.
	if media != nil {
		stageCtx, cancel := context.WithTimeout(context.WithoutCancel(reqCtx), 3*time.Minute)
		fileID, serr := channelpost.StageMediaFileID(stageCtx, c.container.TelegoBot, actorID(ctx), media)
		cancel()
		if serr != nil {
			logger.ErrorCtx(reqCtx, "API", "Staging de mídia do broadcast falhou (admin %d): %v", actorID(ctx), serr)
			ctx.Error(serr)
			return
		}
		notice.ImageUrl = fileID
	}

	// Lote p/ exclusão automática: criado antes do dispatch para o
	// worker já encontrar o broadcast_batches ao fechar as exclusões.
	broadcastID := ""
	if notice.DeleteAfterMinutes > 0 {
		broadcastID = uuid.NewString()
		if c.container.AdminPanelRepo != nil {
			if err := c.container.AdminPanelRepo.CreateBroadcastBatch(reqCtx, &models.BroadcastBatch{
				ID: broadcastID, ActorID: actorID(ctx), Target: notice.Target,
				DeleteAfterMinutes: notice.DeleteAfterMinutes,
			}); err != nil {
				logger.ErrorCtx(reqCtx, "API", "Erro ao criar lote de broadcast: %v", err)
				ctx.Error(errors.Internal(err))
				return
			}
		}
	}

	enqueued, err := c.dispatchNotice(reqCtx, notice, actorID(ctx), broadcastID)
	if err != nil {
		ctx.Error(err)
		return
	}
	if broadcastID != "" && c.container.AdminPanelRepo != nil {
		_ = c.container.AdminPanelRepo.SetBroadcastBatchEnqueued(reqCtx, broadcastID, enqueued)
	}

	c.audit(ctx, "broadcast_notice", "target:"+notice.Target,
		map[string]any{"enqueued": enqueued, "delete_after_minutes": notice.DeleteAfterMinutes,
			"broadcast_id": broadcastID, "media_type": notice.MediaType})
	ctx.JSON(http.StatusOK, types.NewSuccessResponse(
		dto.NoticeEnqueuedDTO{Enqueued: enqueued},
		fmt.Sprintf("Broadcast enfileirado para %d destinatário(s)", enqueued)))
}

// enqueueBroadcast coloca o job na fila durável (Redis, com fallback
// em memória) com timeout curto pra não prender a request.
func (c *UsersAdminController) enqueueBroadcast(ctx context.Context, job container.BroadcastJob) error {
	enqueueCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := c.container.BroadcastQueue.Enqueue(enqueueCtx, job); err != nil {
		logger.ErrorCtx(ctx, "API", "Erro ao enfileirar broadcast para %d: %v", job.ChatID, err)
		return err
	}
	return nil
}

// dispatchNotice resolve os destinatários e enfileira um job por
// destinatário, devolvendo quantos entraram na fila. Erro ao buscar
// destinatários propaga (antes era engolido com cara de sucesso).
func (c *UsersAdminController) dispatchNotice(ctx context.Context, notice NoticeRequest, actor int64, broadcastID string) (int, error) {
	var buttons []container.BroadcastButton
	for _, btn := range notice.Buttons {
		buttons = append(buttons, container.BroadcastButton{
			Text:  btn.Text,
			Type:  btn.Type,
			Value: btn.Value,
		})
	}

	baseText := utils.MarkdownToTelegramHTML(notice.Message)
	supportText := "# 📨 <b>MENSAGEM DO SUPORTE</b>\n\n" + baseText

	// Blacklist fora do broadcast (usuário bloqueado e canal de dono
	// bloqueado). Falha ao carregar = aborta (fail-closed).
	blocked, err := c.blacklistedUserIDs(ctx)
	if err != nil {
		logger.ErrorCtx(ctx, "API", "Broadcast abortado: erro ao carregar blacklist: %v", err)
		return 0, err
	}
	skipped := 0
	enqueued := 0
	enqueueTargets := func(ids []int64, text string) {
		sent := make(map[int64]bool, len(ids))
		for _, id := range ids {
			if id == 0 || sent[id] {
				continue
			}
			sent[id] = true
			if blocked[id] {
				skipped++
				continue
			}
			if err := c.enqueueBroadcast(ctx, container.BroadcastJob{
				ChatID:             id,
				Text:               text,
				ImageUrl:           notice.ImageUrl,
				MediaType:          notice.MediaType,
				Buttons:            buttons,
				DeleteAfterMinutes: notice.DeleteAfterMinutes,
				BroadcastID:        broadcastID,
				ActorID:            actor,
			}); err == nil {
				enqueued++
			}
		}
	}

	switch notice.Target {
	case "single":
		enqueueTargets([]int64{notice.TargetID}, supportText)
	case "user_ids":
		enqueueTargets(notice.TargetIDs, supportText)
	case "channel_ids":
		var allowed []int64
		for _, channelID := range notice.TargetIDs {
			channel, err := c.container.ChannelService.GetChannelByID(ctx, channelID)
			if err == nil && channel != nil && blocked[channel.OwnerID] {
				skipped++
				continue
			}
			allowed = append(allowed, channelID)
		}
		enqueueTargets(allowed, baseText)
	case "users":
		users, err := c.container.UserService.GetAllUsersWithChannels(ctx)
		if err != nil {
			return 0, err
		}
		ids := make([]int64, 0, len(users))
		for _, user := range users {
			if user.IsBlacklisted {
				skipped++
				continue
			}
			ids = append(ids, user.UserId)
		}
		enqueueTargets(ids, baseText)
	case "channels":
		channels, err := c.container.ChannelService.GetAllChannels(ctx)
		if err != nil {
			return 0, err
		}
		ids := make([]int64, 0, len(channels))
		for _, channel := range channels {
			if blocked[channel.OwnerID] {
				skipped++
				continue
			}
			ids = append(ids, channel.ID)
		}
		enqueueTargets(ids, baseText)
	case "all":
		users, err := c.container.UserService.GetAllUsersWithChannels(ctx)
		if err != nil {
			return 0, err
		}
		channels, err := c.container.ChannelService.GetAllChannels(ctx)
		if err != nil {
			return 0, err
		}
		ids := make([]int64, 0, len(users)+len(channels))
		for _, user := range users {
			if user.IsBlacklisted {
				skipped++
				continue
			}
			ids = append(ids, user.UserId)
		}
		for _, channel := range channels {
			if blocked[channel.OwnerID] {
				skipped++
				continue
			}
			ids = append(ids, channel.ID)
		}
		enqueueTargets(ids, baseText)
	}
	logSkippedBlacklisted(ctx, notice.Target, skipped)
	return enqueued, nil
}
