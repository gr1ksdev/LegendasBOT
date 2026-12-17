package controllers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/leirbagxis/FreddyBot/internal/api/dto"
	"github.com/leirbagxis/FreddyBot/internal/api/types"
	"github.com/leirbagxis/FreddyBot/internal/botidentity"
	"github.com/leirbagxis/FreddyBot/internal/core/services"
	coretypes "github.com/leirbagxis/FreddyBot/internal/core/types"
	dbmodels "github.com/leirbagxis/FreddyBot/internal/database/models"
	channelpost "github.com/leirbagxis/FreddyBot/internal/telegram/events/channelPost"
	"github.com/leirbagxis/FreddyBot/pkg/errors"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
)

// Os outros dois destinos da janela do "+": salvar o post como
// sessão do PostBuilder (código "@bot pb <id>", determinístico por
// conteúdo) e agendar o post (snapshot dashboard_post executado
// pela mesma montagem da publicação direta). Mesmo multipart do
// publicar: payload JSON + media opcional.

// PostBuilderCodeController salva a sessão e devolve o código.
// Mesmo post sem alteração = mesmo código (sessão existente é
// renovada, sem reenviar mídia); qualquer alteração = código novo.
func (ctrl *PostController) PostBuilderCodeController(ctx *gin.Context) {
	channel, channelID, userID, ok := ctrl.authorizePublish(ctx)
	if !ok {
		return
	}
	if ctrl.container.CacheService == nil {
		ctx.Error(errors.New(http.StatusServiceUnavailable, "Cache indisponível agora"))
		return
	}
	botInfo, err := botidentity.Get(ctx.Request.Context(), ctrl.container.TelegoBot)
	botUsername := ""
	if err == nil && botInfo != nil {
		botUsername = botInfo.Username
	}
	if botUsername == "" {
		ctx.Error(errors.New(http.StatusServiceUnavailable, "Bot indisponível para gerar o código agora"))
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
	req.Schedule = nil

	normalized, err := channelpost.NormalizedRequest(req, media)
	if err != nil {
		ctx.Error(err)
		return
	}
	if err := validateComposerTextLength(channel, normalized, media != nil); err != nil {
		ctx.Error(err)
		return
	}

	mediaType := ""
	mediaKey := ""
	if media != nil {
		mediaType = media.Kind
		mediaKey, err = hashPublishMedia(media)
		if err != nil {
			ctx.Error(errors.BadRequest("Não foi possível ler a mídia enviada"))
			return
		}
	}

	sessionID := channelpost.DeterministicPostBuilderSessionID(userID, channelID, normalized, mediaType, mediaKey,
		channelpost.ChannelMaterialForPostBuilder(channel, normalized))
	code := "@" + botUsername + " pb " + sessionID

	// Sessão já existe (post sem alteração): confere se o conteúdo
	// gravado é mesmo este post antes de renovar o TTL e devolver
	// o código; divergiu (colisão/adulteração), regrava por cima.
	expected := channelpost.BuildPostBuilderState(channel, normalized, mediaType, "")
	expected.OwnerID = userID
	expected.ChannelID = channelID
	if existing, err := ctrl.container.CacheService.GetPostBuilderSession(ctx.Request.Context(), sessionID); err == nil && existing != nil &&
		channelpost.PostBuilderStateMatches(existing, expected) {
		if err := ctrl.container.CacheService.SetPostBuilderSession(ctx.Request.Context(), sessionID, *existing, 24*time.Hour); err != nil {
			ctx.Error(errors.Internal(err))
			return
		}
		ctx.JSON(http.StatusOK, types.NewSuccessResponse(
			dto.PublishPostBuilderDTO{SessionID: sessionID, Code: code},
			"Código do PostBuilder gerado",
		))
		return
	}

	mediaFileID := ""
	if media != nil {
		stageCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx.Request.Context()), 3*time.Minute)
		mediaFileID, err = channelpost.StageMediaFileID(stageCtx, ctrl.container.TelegoBot, userID, media)
		cancel()
		if err != nil {
			logger.ErrorCtx(ctx.Request.Context(), "PUBLISH", "Staging de mídia do PostBuilder falhou (usuário %d): %v", userID, err)
			ctx.Error(err)
			return
		}
	}

	state := expected
	state.MediaFileID = mediaFileID
	if err := ctrl.container.CacheService.SetPostBuilderSession(ctx.Request.Context(), sessionID, state, 24*time.Hour); err != nil {
		ctx.Error(errors.Internal(err))
		return
	}

	ctx.JSON(http.StatusOK, types.NewSuccessResponse(
		dto.PublishPostBuilderDTO{SessionID: sessionID, Code: code},
		"Código do PostBuilder gerado",
	))
}

// SchedulePostController agenda o post do compositor: snapshot
// versionado no PostData, mídia convertida em file_id na hora, e o
// executor publica pela mesma montagem resolvendo legenda/botões
// do canal no envio.
func (ctrl *PostController) SchedulePostController(ctx *gin.Context) {
	channel, channelID, userID, ok := ctrl.authorizePublish(ctx)
	if !ok {
		return
	}
	if ctrl.container.SchedulerService == nil {
		ctx.Error(errors.New(http.StatusServiceUnavailable, "Agendador indisponível agora"))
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
	if req.Schedule == nil {
		ctx.Error(errors.BadRequest("Informe o agendamento (schedule) do post"))
		return
	}
	opts, err := scheduleOptionsFromRequest(req.Schedule)
	if err != nil {
		ctx.Error(err)
		return
	}

	normalized, err := channelpost.NormalizedRequest(req, media)
	if err != nil {
		ctx.Error(err)
		return
	}
	if err := validateComposerTextLength(channel, normalized, media != nil); err != nil {
		ctx.Error(err)
		return
	}

	mediaType := ""
	mediaFileID := ""
	mediaName := ""
	if media != nil {
		mediaType = media.Kind
		mediaName = filepath.Base(strings.TrimSpace(media.Filename))
		if mediaName == "." || mediaName == "/" {
			mediaName = ""
		}
		stageCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx.Request.Context()), 3*time.Minute)
		mediaFileID, err = channelpost.StageMediaFileID(stageCtx, ctrl.container.TelegoBot, userID, media)
		cancel()
		if err != nil {
			logger.ErrorCtx(ctx.Request.Context(), "PUBLISH", "Staging de mídia do agendamento falhou (usuário %d): %v", userID, err)
			ctx.Error(err)
			return
		}
	}

	snapshot := coretypes.DashboardPostSnapshot{
		Kind:               coretypes.DashboardPostSnapshotKind,
		Version:            coretypes.DashboardPostSnapshotVersion,
		PublishPostRequest: normalized,
		MediaFileID:        mediaFileID,
		MediaType:          mediaType,
		MediaName:          mediaName,
	}
	postData, err := json.Marshal(snapshot)
	if err != nil {
		ctx.Error(errors.Internal(err))
		return
	}

	// Admin/owner agendando em canal de outro: o agendamento fica
	// no nome do dono do canal (é a lista dele que o executor e a
	// tela de agendamentos enxergam).
	ownerID := userID
	if channel.OwnerID != userID {
		ownerID = channel.OwnerID
	}
	schedule, err := ctrl.container.SchedulerService.CreateScheduledPost(
		ctx.Request.Context(), ownerID, channelID, string(postData), opts)
	if err != nil {
		ctx.Error(err)
		return
	}

	ctx.JSON(http.StatusOK, types.NewSuccessResponse(
		dto.ToScheduledPostDTO(schedule),
		"Post agendado com sucesso",
	))
}

// scheduleOptionsFromRequest traduz o bloco schedule do payload
// para as opções do SchedulerService, validando o formato. O
// horário passado do once também é recusado aqui (400) e no
// service.
func scheduleOptionsFromRequest(schedule *coretypes.PostScheduleRequest) (services.ScheduleOptions, error) {
	switch schedule.Type {
	case "once":
		if schedule.ScheduledAt == "" {
			return services.ScheduleOptions{}, errors.BadRequest("Informe a data e hora do agendamento")
		}
		scheduledAt, err := time.Parse(time.RFC3339, schedule.ScheduledAt)
		if err != nil {
			return services.ScheduleOptions{}, errors.BadRequest("Data do agendamento inválida (use RFC3339)")
		}
		if !scheduledAt.After(time.Now()) {
			return services.ScheduleOptions{}, errors.BadRequest("horário no passado: escolha uma data e hora futuras")
		}
		return services.ScheduleOptions{ScheduleType: "once", ScheduledAt: &scheduledAt}, nil
	case "daily":
		if schedule.ScheduleTime == "" {
			return services.ScheduleOptions{}, errors.BadRequest("Informe o horário do agendamento diário")
		}
		return services.ScheduleOptions{ScheduleType: "daily", ScheduleTime: schedule.ScheduleTime}, nil
	case "weekly":
		if schedule.ScheduleTime == "" {
			return services.ScheduleOptions{}, errors.BadRequest("Informe o horário do agendamento semanal")
		}
		if schedule.Weekday == nil || *schedule.Weekday < 0 || *schedule.Weekday > 6 {
			return services.ScheduleOptions{}, errors.BadRequest("Informe o dia da semana (0=domingo a 6=sábado)")
		}
		return services.ScheduleOptions{
			ScheduleType: "weekly",
			ScheduleTime: schedule.ScheduleTime,
			ScheduleDays: []int{*schedule.Weekday},
		}, nil
	default:
		return services.ScheduleOptions{}, errors.BadRequest("Tipo de agendamento inválido: use once, daily ou weekly")
	}
}

// validateComposerTextLength monta o texto como na publicação e
// confere o teto do Telegram antes de salvar/agendar.
func validateComposerTextLength(channel *dbmodels.Channel, req coretypes.PublishPostRequest, hasMedia bool) error {
	input := channelpost.PublishInputFromRequest(req, nil)
	if hasMedia {
		input.MediaKind = "photo"
		input.MediaFileID = "staging"
	}
	text, _ := channelpost.BuildPublishMessage(channel, input)
	return channelpost.ValidatePublishTextLength(text, hasMedia)
}

// hashPublishMedia calcula o sha256 do arquivo enviado sem
// consumi-lo: o multipart.File é seekável; sem seek, lê para a
// memória e troca o Reader.
func hashPublishMedia(media *channelpost.PublishMedia) (string, error) {
	hash := sha256.New()
	if seeker, ok := media.Reader.(io.Seeker); ok {
		if _, err := io.Copy(hash, media.Reader); err != nil {
			return "", err
		}
		if _, err := seeker.Seek(0, io.SeekStart); err != nil {
			return "", err
		}
		return hex.EncodeToString(hash.Sum(nil)), nil
	}
	data, err := io.ReadAll(media.Reader)
	if err != nil {
		return "", err
	}
	media.Reader = bytes.NewReader(data)
	return hex.EncodeToString(sha256Sum(data)), nil
}

func sha256Sum(data []byte) []byte {
	sum := sha256.Sum256(data)
	return sum[:]
}
