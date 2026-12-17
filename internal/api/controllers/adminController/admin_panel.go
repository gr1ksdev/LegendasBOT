package admincontroller

import (
	stderrors "errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/leirbagxis/FreddyBot/internal/api/dto"
	"github.com/leirbagxis/FreddyBot/internal/api/types"
	"github.com/leirbagxis/FreddyBot/internal/core/services"
	"github.com/leirbagxis/FreddyBot/pkg/errors"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
)

// AdminPanelController serve Monitoramento, Alertas e Backup do
// Painel Admin. Leitura é admin/owner (escopo da rota); PUT de
// alertas e backup são tier owner-only (guard no handler, S1).
type AdminPanelController struct {
	container Deps
}

func NewAdminPanelController(app Deps) *AdminPanelController {
	return &AdminPanelController{container: app}
}

func (c *AdminPanelController) panelUnavailable(ctx *gin.Context) bool {
	if c.container.AdminPanelService == nil {
		ctx.Error(errors.New(http.StatusServiceUnavailable, "Painel admin indisponível agora"))
		return true
	}
	return false
}

// GET /api/admin/monitoring/summary
func (c *AdminPanelController) MonitoringSummary(ctx *gin.Context) {
	if c.panelUnavailable(ctx) {
		return
	}
	summary, err := c.container.AdminPanelService.MonitoringSummary(ctx.Request.Context())
	if err != nil {
		ctx.Error(errors.Internal(err))
		return
	}
	ctx.JSON(http.StatusOK, types.NewSuccessResponse(dto.MonitoringSummaryDTO{
		PostsToday:             summary.PostsToday,
		ErrorsToday:            summary.ErrorsToday,
		ActiveChannelsToday:    summary.ActiveChannelsToday,
		QueuePending:           summary.QueuePending,
		DeadLettersBroadcast:   summary.DeadLettersBroadcast,
		DeadLettersChannelPost: summary.DeadLettersChannelPost,
	}))
}

func alertConfigDTO(cfg services.AlertConfig) dto.AlertConfigDTO {
	return dto.AlertConfigDTO{
		EnabledErrosSeguidos:   cfg.EnabledErrosSeguidos,
		EnabledBotRemovido:     cfg.EnabledBotRemovido,
		EnabledDeadLetter:      cfg.EnabledDeadLetter,
		EnabledCanalParado:     cfg.EnabledCanalParado,
		EnabledBroadcastFalhas: cfg.EnabledBroadcastFalhas,
		LimiarErros:            cfg.LimiarErros,
		LimiarMinutos:          cfg.LimiarMinutos,
		SilencioMinutos:        cfg.SilencioMinutos,
		ResumoDiario:           cfg.ResumoDiario,
		ResumoHorario:          cfg.ResumoHorario,
	}
}

// GET /api/admin/alerts (admin/owner lê; só owner altera)
func (c *AdminPanelController) GetAlerts(ctx *gin.Context) {
	if c.panelUnavailable(ctx) {
		return
	}
	cfg, err := c.container.AdminPanelService.GetAlertConfig(ctx.Request.Context())
	if err != nil {
		ctx.Error(errors.Internal(err))
		return
	}
	ctx.JSON(http.StatusOK, types.NewSuccessResponse(alertConfigDTO(cfg)))
}

// PUT /api/admin/alerts (owner-only)
func (c *AdminPanelController) UpdateAlerts(ctx *gin.Context) {
	if !requireOwner(ctx, c.container, "update_alerts") {
		return
	}
	if c.panelUnavailable(ctx) {
		return
	}
	var body dto.AlertConfigDTO
	if err := ctx.ShouldBindJSON(&body); err != nil {
		ctx.Error(errors.BadRequest("Dados inválidos"))
		return
	}
	saved, err := c.container.AdminPanelService.SaveAlertConfig(ctx.Request.Context(), services.AlertConfig{
		EnabledErrosSeguidos:   body.EnabledErrosSeguidos,
		EnabledBotRemovido:     body.EnabledBotRemovido,
		EnabledDeadLetter:      body.EnabledDeadLetter,
		EnabledCanalParado:     body.EnabledCanalParado,
		EnabledBroadcastFalhas: body.EnabledBroadcastFalhas,
		LimiarErros:            body.LimiarErros,
		LimiarMinutos:          body.LimiarMinutos,
		SilencioMinutos:        body.SilencioMinutos,
		ResumoDiario:           body.ResumoDiario,
		ResumoHorario:          body.ResumoHorario,
	})
	if err != nil {
		ctx.Error(err)
		return
	}
	c.container.ChannelEventService.RecordAdminAudit(ctx.Request.Context(), actorID(ctx),
		"update_alerts", "alerts", map[string]any{
			"limiar_erros": saved.LimiarErros, "limiar_minutos": saved.LimiarMinutos,
			"silencio_minutos": saved.SilencioMinutos, "resumo_diario": saved.ResumoDiario,
			"resumo_horario": saved.ResumoHorario,
		})
	ctx.JSON(http.StatusOK, types.NewSuccessResponse(alertConfigDTO(saved), "Alertas atualizados"))
}

// GET /api/admin/backup/status (owner-only)
func (c *AdminPanelController) BackupStatus(ctx *gin.Context) {
	if !requireOwner(ctx, c.container, "backup_status") {
		return
	}
	if c.panelUnavailable(ctx) {
		return
	}
	status, err := c.container.AdminPanelService.BackupStatus(ctx.Request.Context())
	if err != nil {
		ctx.Error(errors.Internal(err))
		return
	}
	ctx.JSON(http.StatusOK, types.NewSuccessResponse(dto.BackupStatusDTO{
		LastBackupAt: status.LastBackupAt, LastSizeBytes: status.LastSizeBytes,
	}))
}

// POST /api/admin/backup (owner-only): gera o pacote essencial.
// Com R2 configurado, sobe e responde JSON com URL assinada (mesmo
// storage do /backup). Sem R2, devolve o arquivo como download na
// própria resposta (headers X-Backup-* com nome/tamanho).
func (c *AdminPanelController) CreateBackup(ctx *gin.Context) {
	if !requireOwner(ctx, c.container, "backup_essencial") {
		return
	}
	if c.panelUnavailable(ctx) {
		return
	}
	reqCtx := ctx.Request.Context()
	filename, content, releaseBackup, err := c.container.AdminPanelService.BuildEssentialBackup(reqCtx)
	if err != nil {
		if stderrors.Is(err, services.ErrBackupInProgress) {
			ctx.Error(errors.New(http.StatusConflict, "Já existe um backup em andamento"))
			return
		}
		logger.ErrorCtx(reqCtx, "BACKUP", "Falha ao gerar backup essencial: %v", err)
		ctx.Error(errors.Internal(err))
		return
	}
	defer releaseBackup()
	// Pacote com dados de todos os usuários: nunca em cache.
	ctx.Header("Cache-Control", "no-store")
	createdAt := time.Now().UTC()

	if c.container.BackupService.EssentialConfigured() {
		url, uerr := c.container.BackupService.UploadEssential(reqCtx, filename, content)
		if uerr != nil {
			logger.ErrorCtx(reqCtx, "BACKUP", "Falha no upload do backup essencial: %v", uerr)
			ctx.Error(errors.Internal(uerr))
			return
		}
		if err := c.container.AdminPanelService.RecordBackup(reqCtx, filename, int64(len(content))); err != nil {
			logger.WarnCtx(reqCtx, "BACKUP", "Backup essencial gerado mas registro falhou: %v", err)
		}
		c.container.ChannelEventService.RecordAdminAudit(reqCtx, actorID(ctx),
			"backup_essencial", "backup", map[string]any{"filename": filename, "size_bytes": len(content), "destino": "r2"})
		ctx.JSON(http.StatusOK, types.NewSuccessResponse(dto.BackupCreatedDTO{
			SizeBytes: int64(len(content)), URL: url, Filename: filename, CreatedAt: createdAt,
		}, "Backup essencial gerado"))
		return
	}

	if err := c.container.AdminPanelService.RecordBackup(reqCtx, filename, int64(len(content))); err != nil {
		logger.WarnCtx(reqCtx, "BACKUP", "Backup essencial gerado mas registro falhou: %v", err)
	}
	c.container.ChannelEventService.RecordAdminAudit(reqCtx, actorID(ctx),
		"backup_essencial", "backup", map[string]any{"filename": filename, "size_bytes": len(content), "destino": "download"})
	ctx.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	ctx.Header("X-Backup-Filename", filename)
	ctx.Header("X-Backup-Size-Bytes", strconv.Itoa(len(content)))
	ctx.Header("X-Backup-Created-At", createdAt.Format(time.RFC3339))
	ctx.Data(http.StatusOK, "application/json", content)
}
