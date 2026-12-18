package admincontroller

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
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
	// (0 = não excluir). Com usuários no alcance, teto de 2820
	// (47h): o Telegram só apaga no privado até 48h, e a margem de
	// 1h cobre atraso de fila/worker/retry (auditoria A6). Acima
	// disso só alcance somente-canais validados.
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
	// Margem das 48h do Telegram para apagar no privado: com
	// usuários no alcance, deleteAfter até 2820 (47h).
	maxNoticeDeleteAfterWithUsers = 2820
)

// noticeSupportPrefix é o cabeçalho dos alvos privados
// (single/user_ids); entra na conta do teto e no texto do job.
const noticeSupportPrefix = "# 📨 <b>MENSAGEM DO SUPORTE</b>\n\n"

// noticeFinalText monta o texto como ele sai no job mais longo
// para o alvo pedido: parser aplicado (com escape de HTML) e,
// nos alvos privados, o prefixo de suporte.
func noticeFinalText(notice NoticeRequest) string {
	baseText := utils.MarkdownToTelegramHTML(notice.Message)
	if notice.Target == "single" || notice.Target == "user_ids" {
		return noticeSupportPrefix + baseText
	}
	return baseText
}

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
	// Conta o texto FINAL montado (A10): prefixo de suporte nos
	// alvos privados + expansão/escape do parser, em caracteres
	// visíveis. Contar a mensagem crua deixava passar broadcast
	// que o Telegram recusava por destinatário até dead-letter.
	if utils.VisibleRunes(noticeFinalText(notice)) > limit {
		return fmt.Sprintf("Mensagem excede o limite de %d caracteres (contando o prefixo de suporte e a formatação)", limit)
	}
	if len(notice.ImageUrl) > 2048 {
		return "imageUrl muito longa"
	}
	if msg := validateNoticeImageRef(notice.ImageUrl); msg != "" {
		return msg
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
	// exatamente 2880 + atraso do worker = recusa. Com usuários no
	// alcance o teto é 2820 (47h, margem de 1h); acima disso só
	// canais (channel_ids ainda é validado contra o cadastro).
	if notice.DeleteAfterMinutes > maxNoticeDeleteAfterWithUsers && notice.Target != "channels" && notice.Target != "channel_ids" {
		return "deleteAfterMinutes acima de 2820 (47h, margem das 48h do Telegram no privado) só é permitido com alcance somente canais"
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
// (SET NX, TTL 24h). duplicate=true se a chave já existia (pedido
// repetido — não enfileirar de novo). Sem chave ou sem Redis é
// fail-open (o broadcast segue sem dedup). O release devolvido
// libera a chave (só se o token ainda for o nosso): falha ANTES de
// enfileirar qualquer job não queima a chave — o retry com a mesma
// Idempotency-Key tenta de novo em vez de responder "duplicado"
// sem ter enviado nada.
func claimNoticeIdempotency(ctx context.Context, actor int64, key string) (duplicate bool, release func()) {
	release = func() {}
	key = strings.TrimSpace(key)
	if key == "" {
		return false, release
	}
	// Hash da chave inteira: truncar em 128 colidia chaves com o
	// mesmo prefixo e sufixo diferente (segundo broadcast virava
	// "duplicado" sem enviar).
	client := noticeRedisClientFn()
	if client == nil {
		logger.WarnCtx(ctx, "API", "Broadcast: Redis indisponível, Idempotency-Key não deduplicada")
		return false, release
	}
	redisKey := "notice:idempotency:" + noticeIdempotencyDigest(actor, key)
	token := uuid.NewString()
	ok, err := client.SetNX(ctx, redisKey, token, noticeIdempotencyTTL).Result()
	if err != nil {
		if err == redis.Nil {
			return false, release
		}
		logger.WarnCtx(ctx, "API", "Broadcast: erro ao reivindicar Idempotency-Key: %v", err)
		return false, release
	}
	if !ok {
		return true, release
	}
	release = func() {
		// Compare-and-delete: nunca apaga claim de outro pedido.
		script := redis.NewScript(`if redis.call("GET", KEYS[1]) == ARGV[1] then return redis.call("DEL", KEYS[1]) else return 0 end`)
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = script.Run(rctx, client, []string{redisKey}, token).Err()
	}
	return false, release
}

// noticeIdempotencyDigest é o identificador estável do pedido
// (ator + chave inteira, via hash): chave do dedup, ID do lote e
// ID de cada job derivam dele, então retentativa com a mesma
// Idempotency-Key reenfileira só quem faltou (seen dedupa quem já
// entrou) e o lote de auto-delete é o mesmo.
func noticeIdempotencyDigest(actor int64, key string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d:%s", actor, key)))
	return hex.EncodeToString(sum[:16])
}

// noticeJobID é o ID estável do job de um destinatário neste
// pedido (vazio sem Idempotency-Key: a fila gera um aleatório).
func noticeJobID(actor int64, key string, chatID int64) string {
	if strings.TrimSpace(key) == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("job:%d:%s:%d", actor, key, chatID)))
	return "notice:" + hex.EncodeToString(sum[:16])
}

// noticeBroadcastID é o ID do lote: determinístico com
// Idempotency-Key (retentativa reusa o lote), aleatório sem.
func noticeBroadcastID(actor int64, key string) string {
	if strings.TrimSpace(key) == "" {
		return uuid.NewString()
	}
	return "notice-" + noticeIdempotencyDigest(actor, key)
}

// noticeDispatchFingerprint é o hash canônico do payload do
// pedido (antes do staging: file_id muda a cada upload, o conteúdo
// não). Retry com a mesma Idempotency-Key e fingerprint divergente
// é recusado (409): completar o lote com outra mensagem/mídia/
// alvo misturaria dois broadcasts numa conta só. Mídia de upload
// entra pelo hash do conteúdo quando o leitor é seekable.
func noticeDispatchFingerprint(notice NoticeRequest, media *channelpost.PublishMedia) string {
	canonical := struct {
		Message            string
		Target             string
		TargetID           int64
		TargetIDs          []int64
		ImageUrl           string
		MediaType          string
		DeleteAfterMinutes int
		Buttons            [][3]string
		MediaKind          string
		MediaHash          string
	}{
		Message: notice.Message, Target: notice.Target, TargetID: notice.TargetID,
		TargetIDs: notice.TargetIDs, ImageUrl: notice.ImageUrl, MediaType: notice.MediaType,
		DeleteAfterMinutes: notice.DeleteAfterMinutes,
	}
	for _, b := range notice.Buttons {
		canonical.Buttons = append(canonical.Buttons, [3]string{b.Text, b.Type, b.Value})
	}
	if media != nil {
		canonical.MediaKind = media.Kind
		canonical.MediaHash = media.Filename
		if seeker, ok := media.Reader.(io.ReadSeeker); ok {
			if pos, err := seeker.Seek(0, io.SeekCurrent); err == nil {
				h := sha256.New()
				if _, err := io.Copy(h, seeker); err == nil {
					canonical.MediaHash = hex.EncodeToString(h.Sum(nil))
				}
				_, _ = seeker.Seek(pos, io.SeekStart)
			}
		}
	}
	raw, _ := json.Marshal(canonical)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// setBroadcastBatchDispatch grava o resultado final do dispatch
// (total/enqueued/descartados) com retentativas: erro ignorado
// deixava o lote em dispatching para sempre e nenhum fechamento
// (lote/auto-delete) acontecia. Persistindo o erro, ele sobe para
// o cliente retentar com a mesma chave.
func (c *UsersAdminController) setBroadcastBatchDispatch(ctx context.Context, broadcastID string, total, enqueued, dispatchDiscarded int) error {
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt) * 200 * time.Millisecond):
			}
		}
		if err = c.container.AdminPanelRepo.SetBroadcastBatchDispatch(ctx, broadcastID, total, enqueued, dispatchDiscarded); err == nil {
			return nil
		}
		logger.WarnCtx(ctx, "API", "Erro ao gravar enqueued do lote %s (tentativa %d): %v", broadcastID, attempt+1, err)
	}
	return err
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
	// channel_ids acima da margem de 47h: cada ID tem que ser canal
	// registrado (negativo e no cadastro). Antes qualquer ID era
	// aceito — inclusive chat privado — e canal inexistente era
	// fail-open, furando o limite de 48h (auditoria A6).
	if notice.DeleteAfterMinutes > maxNoticeDeleteAfterWithUsers && notice.Target == "channel_ids" {
		for _, channelID := range notice.TargetIDs {
			if channelID >= 0 {
				ctx.Error(errors.BadRequest(fmt.Sprintf("deleteAfterMinutes acima de %d só aceita canais; ID %d não é canal", maxNoticeDeleteAfterWithUsers, channelID)))
				return
			}
			channel, err := c.container.ChannelService.GetChannelByID(reqCtx, channelID)
			if err != nil || channel == nil {
				ctx.Error(errors.BadRequest(fmt.Sprintf("deleteAfterMinutes acima de %d só aceita canais registrados; canal %d não encontrado", maxNoticeDeleteAfterWithUsers, channelID)))
				return
			}
		}
	}
	idempotencyKey := ctx.GetHeader("Idempotency-Key")
	fingerprint := ""
	if strings.TrimSpace(idempotencyKey) != "" {
		fingerprint = noticeDispatchFingerprint(notice, media)
	}
	broadcastID := noticeBroadcastID(actorID(ctx), idempotencyKey)
	duplicate, releaseIdempotency := claimNoticeIdempotency(reqCtx, actorID(ctx), idempotencyKey)
	if duplicate {
		// broadcastId só quando o lote existe de verdade; payload
		// divergente na mesma chave é recusado mesmo no duplicado.
		existingID := ""
		if c.container.AdminPanelRepo != nil {
			if batch, berr := c.container.AdminPanelRepo.GetBroadcastBatch(reqCtx, broadcastID); berr == nil && batch != nil {
				if batch.DispatchFingerprint != "" && fingerprint != "" &&
					batch.DispatchFingerprint != fingerprint {
					ctx.Error(errors.New(http.StatusConflict,
						"Idempotency-Key já usada com outro payload de broadcast"))
					return
				}
				existingID = batch.ID
			}
		}
		ctx.JSON(http.StatusOK, types.NewSuccessResponse(
			dto.NoticeEnqueuedDTO{Enqueued: 0, BroadcastID: existingID, Duplicate: true},
			"Broadcast já enfileirado (Idempotency-Key repetida)"))
		return
	}

	// Lote SEMPRE criado (com ou sem exclusão automática), antes
	// do staging/dispatch para o worker já encontrar o
	// broadcast_batches ao contar os desfechos e para o
	// fingerprint travar payload divergente no retry. Sem
	// repo/serviço do lote não há como fechar a conta:
	// fail-closed antes de enfileirar, não broadcast órfão.
	if c.container.AdminPanelRepo == nil || c.container.AdminPanelService == nil ||
		(notice.DeleteAfterMinutes > 0 && c.container.AutoDeleteService == nil) {
		releaseIdempotency()
		ctx.Error(errors.Internal(fmt.Errorf("broadcast indisponível: lote/auto-delete não configurado")))
		return
	}
	if err := c.container.AdminPanelRepo.CreateBroadcastBatch(reqCtx, &models.BroadcastBatch{
		ID: broadcastID, ActorID: actorID(ctx), Target: notice.Target,
		DeleteAfterMinutes:  notice.DeleteAfterMinutes,
		DispatchFingerprint: fingerprint,
		// -1 = dispatch em andamento: o lote só fecha com o
		// enqueued final (desfechos == enqueued).
		Enqueued: -1,
		Status:   "dispatching",
	}); err != nil {
		logger.ErrorCtx(reqCtx, "API", "Erro ao criar lote de broadcast: %v", err)
		releaseIdempotency()
		ctx.Error(errors.Internal(err))
		return
	}
	if fingerprint != "" {
		// Retry após falha parcial: o lote já existia — payload
		// divergente não completa o lote de outro pedido.
		batch, berr := c.container.AdminPanelRepo.GetBroadcastBatch(reqCtx, broadcastID)
		if berr != nil {
			releaseIdempotency()
			ctx.Error(errors.Internal(berr))
			return
		}
		if batch != nil && batch.DispatchFingerprint != "" &&
			batch.DispatchFingerprint != fingerprint {
			releaseIdempotency()
			ctx.Error(errors.New(http.StatusConflict,
				"Idempotency-Key já usada com outro payload de broadcast"))
			return
		}
		if batch != nil && batch.Status == "finished" {
			// Dispatch anterior completou e o lote já fechou, mas a
			// resposta se perdeu: duplicado honesto, sem reenviar.
			ctx.JSON(http.StatusOK, types.NewSuccessResponse(
				dto.NoticeEnqueuedDTO{Enqueued: 0, BroadcastID: batch.ID, Duplicate: true},
				"Broadcast já enfileirado (Idempotency-Key repetida)"))
			return
		}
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
			releaseIdempotency()
			ctx.Error(serr)
			return
		}
		notice.ImageUrl = fileID
	}

	result, err := c.dispatchNotice(reqCtx, notice, actorID(ctx), broadcastID, idempotencyKey)
	enqueued := result.enqueued
	if err != nil {
		// Dispatch parcial/erro NÃO grava conta final nem fecha
		// lote/auto-delete: o lote fica dispatching (enqueued=-1)
		// e o retry com a mesma chave+payload completa quem
		// faltou (IDs estáveis dedupam quem já entrou, desfechos
		// já contados têm claim por job). Fechar com a conta
		// parcial quebrava o retry e o evento de exclusão.
		logger.ErrorCtx(reqCtx, "API", "Dispatch do broadcast %s incompleto (%d enfileirados): %v", broadcastID, enqueued, err)
		releaseIdempotency()
		ctx.Error(err)
		return
	}
	if serr := c.setBroadcastBatchDispatch(reqCtx, broadcastID, result.total(), result.enqueued, result.discarded); serr != nil {
		logger.ErrorCtx(reqCtx, "API", "Erro ao gravar dispatch do lote %s: %v", broadcastID, serr)
		releaseIdempotency()
		ctx.Error(errors.Internal(serr))
		return
	}
	// Jobs podem já ter terminado durante o dispatch (ou nada foi
	// enfileirado): fecha o lote/evento agora se for o caso.
	c.container.AdminPanelService.FinishBroadcastBatchIfDone(reqCtx, broadcastID, actorID(ctx))
	if c.container.AutoDeleteService != nil {
		c.container.AutoDeleteService.MaybeRecordBroadcastAutoDelete(reqCtx, broadcastID, actorID(ctx))
	}

	// Log do enqueue intitulado "enfileirado" (não "enviado"): o
	// desfecho final vem depois, no evento broadcast_finished.
	c.audit(ctx, "broadcast_notice", "target:"+notice.Target,
		map[string]any{"title": "Broadcast enfileirado", "status": "enqueued",
			"enqueued": enqueued, "total": result.total(), "discarded": result.discarded,
			"delete_after_minutes": notice.DeleteAfterMinutes,
			"broadcast_id":         broadcastID, "media_type": notice.MediaType})
	ctx.JSON(http.StatusOK, types.NewSuccessResponse(
		dto.NoticeEnqueuedDTO{Enqueued: enqueued, BroadcastID: broadcastID},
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

// noticeDispatchResult é a conta do dispatch: enfileirados e
// descartados antes da fila (blacklist/inalcançável/desconhecido).
// total = enqueued + discarded.
type noticeDispatchResult struct {
	enqueued  int
	discarded int
}

func (r noticeDispatchResult) total() int { return r.enqueued + r.discarded }

// dispatchNotice resolve os destinatários e enfileira um job por
// destinatário, devolvendo a conta do dispatch. Erro ao buscar
// destinatários propaga (antes era engolido com cara de sucesso).
func (c *UsersAdminController) dispatchNotice(ctx context.Context, notice NoticeRequest, actor int64, broadcastID, idempotencyKey string) (noticeDispatchResult, error) {
	var buttons []container.BroadcastButton
	for _, btn := range notice.Buttons {
		buttons = append(buttons, container.BroadcastButton{
			Text:  btn.Text,
			Type:  btn.Type,
			Value: btn.Value,
		})
	}

	baseText := utils.MarkdownToTelegramHTML(notice.Message)
	supportText := noticeSupportPrefix + baseText

	// Blacklist fora do broadcast (usuário bloqueado e canal de dono
	// bloqueado). Falha ao carregar = aborta (fail-closed).
	blocked, knownUsers, unreachable, err := c.blacklistedUserIDs(ctx)
	if err != nil {
		logger.ErrorCtx(ctx, "API", "Broadcast abortado: erro ao carregar blacklist: %v", err)
		return noticeDispatchResult{}, err
	}
	// Canal inalcançável (erro permanente anterior) sai da massa
	// igual ao usuário; leitura fresca do banco (cache de canal
	// pode estar sem a marca). Erro = fail-closed nos alvos com
	// canal.
	unreachableChannels := map[int64]bool{}
	if notice.Target == "channels" || notice.Target == "channel_ids" || notice.Target == "all" {
		channels, cerr := c.container.ChannelService.GetAllChannels(ctx)
		if cerr != nil {
			logger.ErrorCtx(ctx, "API", "Broadcast abortado: erro ao carregar canais: %v", cerr)
			return noticeDispatchResult{}, cerr
		}
		for _, channel := range channels {
			if channel.BroadcastUnreachableAt != nil {
				unreachableChannels[channel.ID] = true
			}
		}
	}
	skipped := 0
	enqueued := 0
	var enqueueErr error
	// Inalcançável (bloqueou/desativou) sai dos broadcasts em
	// massa; target=single explícito ainda tenta (suporte pode
	// ser o caminho de volta — entrega limpa a marca).
	enqueueTargets := func(ids []int64, text string, excludeUnreachable bool) {
		sent := make(map[int64]bool, len(ids))
		for _, id := range ids {
			if id == 0 || sent[id] {
				// Duplicado/zero conta como descartado: total =
				// enqueued + discarded fecha com o submetido.
				skipped++
				continue
			}
			sent[id] = true
			if blocked[id] || (excludeUnreachable && (unreachable[id] || unreachableChannels[id])) {
				skipped++
				continue
			}
			if err := c.enqueueBroadcast(ctx, container.BroadcastJob{
				ID:                 noticeJobID(actor, idempotencyKey, id),
				ChatID:             id,
				Text:               text,
				ImageUrl:           notice.ImageUrl,
				MediaType:          notice.MediaType,
				Buttons:            buttons,
				DeleteAfterMinutes: notice.DeleteAfterMinutes,
				BroadcastID:        broadcastID,
				ActorID:            actor,
				// single é envio direto: entrega limpa a marca de
				// inalcançável; massa não reativa.
				Direct: notice.Target == "single",
			}); err == nil {
				enqueued++
			} else if enqueueErr == nil {
				// Falha individual não some: o pedido responde
				// erro e o retry com a mesma chave completa quem
				// faltou (IDs estáveis dedupam quem já entrou).
				enqueueErr = err
			}
		}
	}

	// single/user_ids: só usuário registrado (ID arbitrário não
	// recebe mensagem do bot via broadcast).
	knownOnly := func(ids []int64) []int64 {
		out := make([]int64, 0, len(ids))
		for _, id := range ids {
			if !knownUsers[id] {
				skipped++
				continue
			}
			out = append(out, id)
		}
		return out
	}
	switch notice.Target {
	case "single":
		enqueueTargets(knownOnly([]int64{notice.TargetID}), supportText, false)
	case "user_ids":
		enqueueTargets(knownOnly(append([]int64(nil), notice.TargetIDs...)), supportText, true)
	case "channel_ids":
		var allowed []int64
		for _, channelID := range notice.TargetIDs {
			channel, err := c.container.ChannelService.GetChannelByID(ctx, channelID)
			if err != nil || channel == nil {
				// Canal não registrado: fail-closed. Antes entrava
				// na fila ignorando blacklist e o teto de 48h.
				skipped++
				continue
			}
			if blocked[channel.OwnerID] {
				skipped++
				continue
			}
			allowed = append(allowed, channelID)
		}
		enqueueTargets(allowed, baseText, true)
	case "users":
		users, err := c.container.UserService.GetAllUsersWithChannels(ctx)
		if err != nil {
			return noticeDispatchResult{}, err
		}
		ids := make([]int64, 0, len(users))
		for _, user := range users {
			if user.IsBlacklisted {
				skipped++
				continue
			}
			ids = append(ids, user.UserId)
		}
		enqueueTargets(ids, baseText, true)
	case "channels":
		channels, err := c.container.ChannelService.GetAllChannels(ctx)
		if err != nil {
			return noticeDispatchResult{}, err
		}
		ids := make([]int64, 0, len(channels))
		for _, channel := range channels {
			if blocked[channel.OwnerID] {
				skipped++
				continue
			}
			ids = append(ids, channel.ID)
		}
		enqueueTargets(ids, baseText, true)
	case "all":
		users, err := c.container.UserService.GetAllUsersWithChannels(ctx)
		if err != nil {
			return noticeDispatchResult{}, err
		}
		channels, err := c.container.ChannelService.GetAllChannels(ctx)
		if err != nil {
			return noticeDispatchResult{}, err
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
		enqueueTargets(ids, baseText, true)
	}
	logSkippedBlacklisted(ctx, notice.Target, skipped)
	return noticeDispatchResult{enqueued: enqueued, discarded: skipped}, enqueueErr
}
