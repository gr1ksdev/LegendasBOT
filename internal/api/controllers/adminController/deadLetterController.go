package admincontroller

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/leirbagxis/FreddyBot/internal/api/dto"
	"github.com/leirbagxis/FreddyBot/internal/api/types"
	channelpost "github.com/leirbagxis/FreddyBot/internal/telegram/events/channelPost"
	"github.com/leirbagxis/FreddyBot/pkg/errors"
)

// Dead-letter administrável (M3): inspecionar, replayar e limpar as
// filas mortas de broadcast e channelPost. Antes job morto era
// invisível e a lista crescia para sempre.
type DeadLetterController struct {
	container Deps
}

func NewDeadLetterController(c Deps) *DeadLetterController {
	return &DeadLetterController{container: c}
}

type deadLetterOps struct {
	list   func(ctx context.Context, limit int) ([]string, int64, error)
	replay func(ctx context.Context, limit int) (int, error)
	clear  func(ctx context.Context) (int64, error)
}

func (c *DeadLetterController) ops(queue string) (deadLetterOps, bool) {
	switch queue {
	case "", "broadcast":
		q := c.container.BroadcastQueue
		if q == nil {
			return deadLetterOps{}, false
		}
		return deadLetterOps{list: q.DeadLetters, replay: q.ReplayDead, clear: q.ClearDead}, true
	case "channelpost":
		return deadLetterOps{list: channelpost.DeadLetters, replay: channelpost.ReplayDead, clear: channelpost.ClearDead}, true
	}
	return deadLetterOps{}, false
}

func deadQueueName(queue string) string {
	if queue == "" {
		return "broadcast"
	}
	return queue
}

// GET /api/admin/dead-letters?queue=broadcast|channelpost&limit=50
func (c *DeadLetterController) List(ctx *gin.Context) {
	queue := ctx.Query("queue")
	ops, ok := c.ops(queue)
	if !ok {
		ctx.Error(errors.BadRequest("queue inválida (broadcast|channelpost)"))
		return
	}
	limit, _ := strconv.Atoi(ctx.Query("limit"))
	raws, total, err := ops.list(ctx.Request.Context(), limit)
	if err != nil {
		ctx.Error(errors.Internal(err))
		return
	}
	items := make([]json.RawMessage, 0, len(raws))
	for _, raw := range raws {
		if json.Valid([]byte(raw)) {
			items = append(items, json.RawMessage(raw))
		} else {
			quoted, _ := json.Marshal(raw)
			items = append(items, quoted)
		}
	}
	ctx.JSON(http.StatusOK, types.NewSuccessResponse(dto.DeadLetterListDTO{
		Queue: deadQueueName(queue),
		Total: total,
		Items: items,
	}))
}

type deadLetterReplayRequest struct {
	Queue string `json:"queue"`
	Limit int    `json:"limit"`
}

// POST /api/admin/dead-letters/replay {queue, limit}
func (c *DeadLetterController) Replay(ctx *gin.Context) {
	var req deadLetterReplayRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(errors.BadRequest("Dados inválidos"))
		return
	}
	ops, ok := c.ops(req.Queue)
	if !ok {
		ctx.Error(errors.BadRequest("queue inválida (broadcast|channelpost)"))
		return
	}
	replayed, err := ops.replay(ctx.Request.Context(), req.Limit)
	if err != nil {
		ctx.Error(errors.Internal(err))
		return
	}
	ctx.JSON(http.StatusOK, types.NewSuccessResponse(dto.DeadLetterReplayDTO{
		Queue:    deadQueueName(req.Queue),
		Replayed: replayed,
	}, "Dead-letter replayada"))
}

// DELETE /api/admin/dead-letters?queue=broadcast|channelpost
func (c *DeadLetterController) Clear(ctx *gin.Context) {
	queue := ctx.Query("queue")
	ops, ok := c.ops(queue)
	if !ok {
		ctx.Error(errors.BadRequest("queue inválida (broadcast|channelpost)"))
		return
	}
	cleared, err := ops.clear(ctx.Request.Context())
	if err != nil {
		ctx.Error(errors.Internal(err))
		return
	}
	ctx.JSON(http.StatusOK, types.NewSuccessResponse(dto.DeadLetterClearDTO{
		Queue:   deadQueueName(queue),
		Cleared: cleared,
	}, "Dead-letter limpa"))
}
