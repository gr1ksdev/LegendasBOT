package controllers

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/leirbagxis/FreddyBot/internal/api/dto"
	"github.com/leirbagxis/FreddyBot/internal/api/types"
	"github.com/leirbagxis/FreddyBot/internal/core/services"
	"github.com/leirbagxis/FreddyBot/pkg/errors"
)

type SchedulerController struct {
	container Deps
}

func NewSchedulerController(c Deps) *SchedulerController {
	return &SchedulerController{container: c}
}

func (ctrl *SchedulerController) GetMySchedules(ctx *gin.Context) {
	userID := ctx.GetInt64("userID")
	if userID == 0 {
		ctx.Error(errors.New(http.StatusUnauthorized, "Não autorizado"))
		return
	}

	schedules, err := ctrl.container.SchedulerService.GetUserSchedules(ctx, userID)
	if err != nil {
		ctx.Error(errors.Internal(err))
		return
	}

	ctx.JSON(http.StatusOK, types.NewSuccessResponse(dto.ToScheduledPostDTOs(schedules)))
}

func (ctrl *SchedulerController) GetScheduleByID(ctx *gin.Context) {
	id := ctx.Param("id")
	userID := ctx.GetInt64("userID")

	schedule, err := ctrl.container.SchedulerService.GetScheduleByID(ctx, id)
	if err != nil {
		ctx.Error(errors.New(http.StatusNotFound, "Agendamento não encontrado"))
		return
	}

	if schedule.OwnerID != userID {
		ctx.Error(errors.New(http.StatusNotFound, "Agendamento não encontrado")) // alheio = 404
		return
	}

	ctx.JSON(http.StatusOK, types.NewSuccessResponse(dto.ToScheduledPostDTO(schedule)))
}

func (ctrl *SchedulerController) UpdateStatus(ctx *gin.Context) {
	id := ctx.Param("id")
	userID := ctx.GetInt64("userID")

	var req types.UpdateScheduleStatusRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(errors.BadRequest("Dados inválidos: " + err.Error()))
		return
	}

	var err error
	switch req.Status {
	case "paused":
		err = ctrl.container.SchedulerService.PauseScheduledPost(ctx, id, userID)
	case "pending":
		err = ctrl.container.SchedulerService.ResumeScheduledPost(ctx, id, userID)
	case "cancelled":
		err = ctrl.container.SchedulerService.CancelScheduledPost(ctx, id, userID)
	default:
		// Status inválido é 400, nunca 200 no-op (a validação de
		// binding é a primeira linha; isto é a segunda).
		ctx.Error(errors.BadRequest("status inválido (use paused, pending ou cancelled)"))
		return
	}

	if err != nil {
		ctx.Error(err)
		return
	}

	ctx.JSON(http.StatusOK, types.NewSuccessResponse[any](nil, "Status atualizado"))
}

func (ctrl *SchedulerController) DeleteSchedule(ctx *gin.Context) {
	id := ctx.Param("id")
	userID := ctx.GetInt64("userID")

	err := ctrl.container.SchedulerService.DeleteScheduledPost(ctx, id, userID)
	if err != nil {
		ctx.Error(err)
		return
	}

	ctx.JSON(http.StatusOK, types.NewSuccessResponse[any](nil, "Agendamento removido"))
}

func (ctrl *SchedulerController) EditSchedule(ctx *gin.Context) {
	id := ctx.Param("id")
	userID := ctx.GetInt64("userID")
	if userID == 0 {
		ctx.Error(errors.New(http.StatusUnauthorized, "Não autorizado"))
		return
	}

	var req types.EditScheduleRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(errors.BadRequest("Dados inválidos: " + err.Error()))
		return
	}

	// Edição de tipo/data/hora (once/daily/weekly/interval): entra
	// quando vem scheduleType, scheduledAt, weekday/dias ou os
	// campos de intervalo. nextRunAt sozinho mantém o comportamento
	// histórico de só mover o próximo disparo.
	hasTiming := req.ScheduleType != "" || req.ScheduledAt != "" ||
		req.Weekday != nil || len(req.ScheduleDays) > 0 ||
		req.IntervalMin != nil || req.WindowStart != nil || req.WindowEnd != nil
	if hasTiming {
		edit := services.ScheduleTimingEdit{
			ScheduleDays: req.ScheduleDays,
			IntervalMin:  req.IntervalMin,
			WindowStart:  req.WindowStart,
			WindowEnd:    req.WindowEnd,
		}
		if req.ScheduleType != "" {
			edit.ScheduleType = &req.ScheduleType
		}
		if req.ScheduleTime != "" {
			edit.ScheduleTime = &req.ScheduleTime
		}
		if req.Weekday != nil {
			if *req.Weekday < 0 || *req.Weekday > 6 {
				ctx.Error(errors.BadRequest("Informe o dia da semana (0=domingo a 6=sábado)"))
				return
			}
			edit.ScheduleDays = []int{*req.Weekday}
		}
		scheduledAtRaw := req.ScheduledAt
		if scheduledAtRaw == "" {
			scheduledAtRaw = req.NextRunAt
		}
		if scheduledAtRaw != "" {
			t, err := time.Parse(time.RFC3339, scheduledAtRaw)
			if err != nil {
				ctx.Error(errors.BadRequest("Formato de data inválido (use ISO 8601)"))
				return
			}
			edit.ScheduledAt = &t
		}
		if err := ctrl.container.SchedulerService.UpdateScheduleTiming(ctx, id, userID, edit); err != nil {
			ctx.Error(err)
			return
		}
	} else if req.NextRunAt != "" || req.ScheduleTime != "" {
		var nextRunAt *time.Time
		if req.NextRunAt != "" {
			t, err := time.Parse(time.RFC3339, req.NextRunAt)
			if err != nil {
				ctx.Error(errors.BadRequest("Formato de data inválido (use ISO 8601)"))
				return
			}
			nextRunAt = &t
		}
		if err := ctrl.container.SchedulerService.UpdateScheduleTime(ctx, id, userID, nextRunAt, req.ScheduleTime); err != nil {
			ctx.Error(err)
			return
		}
	}

	if req.PinMessage != nil {
		if err := ctrl.container.SchedulerService.UpdateSchedulePinMessage(ctx, id, userID, *req.PinMessage); err != nil {
			ctx.Error(err)
			return
		}
	}

	if req.AutoDeleteMin != nil {
		if err := ctrl.container.SchedulerService.UpdateScheduleAutoDelete(ctx, id, userID, *req.AutoDeleteMin); err != nil {
			ctx.Error(err)
			return
		}
	}

	schedule, err := ctrl.container.SchedulerService.GetScheduleByID(ctx, id)
	if err != nil || schedule.OwnerID != userID {
		ctx.Error(errors.ErrNotFound)
		return
	}
	ctx.JSON(http.StatusOK, types.NewSuccessResponse(dto.ToScheduledPostDTO(schedule), "Agendamento atualizado"))
}

func (ctrl *SchedulerController) CreateSchedule(ctx *gin.Context) {
	userID := ctx.GetInt64("userID")
	if userID == 0 {
		ctx.Error(errors.New(http.StatusUnauthorized, "Não autorizado"))
		return
	}

	var req types.CreateScheduleRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(errors.BadRequest("Dados inválidos: " + err.Error()))
		return
	}

	session, err := ctrl.container.CacheService.GetPostBuilderState(ctx, userID)
	if err != nil || session == nil {
		ctx.Error(errors.BadRequest("Sessão do PostBuilder expirada ou inválida"))
		return
	}

	postDataBytes, _ := json.Marshal(session)
	postData := string(postDataBytes)

	opts := services.ScheduleOptions{
		ScheduleType:  req.ScheduleType,
		ScheduleTime:  req.ScheduleTime,
		ScheduleDays:  req.ScheduleDays,
		IntervalMin:   req.IntervalMin,
		WindowStart:   req.WindowStart,
		WindowEnd:     req.WindowEnd,
		QueueGroupID:  req.QueueGroupID,
		QueuePosition: req.QueuePosition,
		LoopQueue:     req.LoopQueue,
		PinMessage:    req.PinMessage,
		AutoDeleteMin: req.AutoDeleteMin,
	}

	if opts.AutoDeleteMin <= 0 && session.AutoDeleteMin > 0 {
		opts.AutoDeleteMin = session.AutoDeleteMin
	}

	if req.ScheduledAt != "" {
		t, err := time.Parse(time.RFC3339, req.ScheduledAt)
		if err != nil {
			ctx.Error(errors.BadRequest("Formato de data inválido (use ISO 8601)"))
			return
		}
		opts.ScheduledAt = &t
	}

	if req.RepeatUntil != "" {
		t, err := time.Parse(time.RFC3339, req.RepeatUntil)
		if err != nil {
			ctx.Error(errors.BadRequest("Formato de RepeatUntil inválido"))
			return
		}
		opts.RepeatUntil = &t
	}

	schedule, err := ctrl.container.SchedulerService.CreateScheduledPost(
		ctx, userID, req.ChannelID, postData, opts,
	)
	if err != nil {
		ctx.Error(err)
		return
	}

	ctx.JSON(http.StatusOK, types.NewSuccessResponse(dto.ToScheduledPostDTO(schedule), "Agendamento criado com sucesso"))
}
