package channelpost

import (
	"context"
	"fmt"
	"strings"
	"time"

	dbmodels "github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/metrics"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/mymmrac/telego"
)

// ProcessingContextTelego holds the entire state of a message as it moves through the pipeline using telego.
type ProcessingContextTelego struct {
	// Original Request Data
	Ctx    context.Context
	Bot    *telego.Bot
	Update telego.Update

	// Derived Data
	MessageType MessageType
	Channel     *dbmodels.Channel
	Permissions *PermissionCheckResult

	// Transformation State
	OriginalCaption    string
	FormattedText      string
	DisableLinkPreview bool
	FinalButtons       []dbmodels.Button
	FinalKeyboard      *telego.InlineKeyboardMarkup
	// TemplateReactions são as reações do template !codigo aplicado
	// ("" = usa a tira do canal). Antes eram gravadas no template e
	// nunca aplicadas.
	TemplateReactions string
	// DisableReactions veta a tira (links dinâmicos sem
	// DLBotReactions); o decorate honra, não recalcula do canal.
	DisableReactions bool

	// Media Group State (for albums)
	IsMediaGroup  bool
	MediaGroupID  string
	GroupMessages []MediaMessageTelego

	// Execution Control
	Pipeline     *PipelineTelego
	StopPipeline bool // If true, remaining stages are skipped
	Error        error

	// StageTimings é preenchido pelo ExecuteFrom com a duração de
	// cada stage executado (instrumentação; também vai para log e
	// histograma channelpost_stage_duration_seconds).
	StageTimings []StageTiming
}

// StageTiming é a medição de um stage executado.
type StageTiming struct {
	Name     string
	Duration time.Duration
}

// MediaMessageTelego é uma mensagem de álbum acumulada. As tags JSON
// são do payload da fila durável/media group no Redis (queue.go,
// media_group_telego.go) — não é contrato de API.
type MediaMessageTelego struct {
	MessageID       int                    `json:"message_id"`
	FileID          string                 `json:"file_id"`
	HasCaption      bool                   `json:"has_caption"`
	Caption         string                 `json:"caption"`
	CaptionEntities []telego.MessageEntity `json:"caption_entities,omitempty"`
}

// StageTelego defines a single step in the processing pipeline using telego.
type StageTelego func(ctx *ProcessingContextTelego) error

// NamedStage é um stage com nome estável para medição/log/métrica.
// O nome vira label de métrica: use valores fechados e minúsculos
// (preflight, transform, send...), nunca IDs.
type NamedStage struct {
	Name string
	Run  StageTelego
}

// Named nomeia um stage para instrumentação.
func Named(name string, run StageTelego) NamedStage {
	return NamedStage{Name: name, Run: run}
}

// PipelineTelego orchestrates the execution of multiple stages for telego.
type PipelineTelego struct {
	Name   string
	stages []NamedStage
}

// NewPipelineTelego initializes a pipeline with the provided stages.
// Stages sem nome são medidos como stage_<posição> (1-based); os
// pipelines de produção usam NewNamedPipelineTelego.
func NewPipelineTelego(name string, stages ...StageTelego) *PipelineTelego {
	named := make([]NamedStage, len(stages))
	for i, s := range stages {
		named[i] = NamedStage{Name: fmt.Sprintf("stage_%d", i+1), Run: s}
	}
	return &PipelineTelego{Name: name, stages: named}
}

// NewNamedPipelineTelego monta o pipeline com stages nomeados
// (medição por stage em log + histograma).
func NewNamedPipelineTelego(name string, stages ...NamedStage) *PipelineTelego {
	return &PipelineTelego{Name: name, stages: stages}
}

// Execute runs the pipeline for a given context starting from the first stage.
func (p *PipelineTelego) Execute(ctx *ProcessingContextTelego) error {
	return p.ExecuteFrom(ctx, 0)
}

// ExecuteFrom runs the pipeline starting from a specific stage index.
// O retorno é nomeado de propósito (auditoria B2): panic em stage
// preenche err no recover — antes retornava nil e o consumidor da
// fila confirmava (ack) um job que quebrou no meio, sem retry.
func (p *PipelineTelego) ExecuteFrom(ctx *ProcessingContextTelego, startIndex int) (err error) {
	start := time.Now()
	timingsStart := len(ctx.StageTimings)
	defer func() {
		if r := recover(); r != nil {
			logger.ErrorCtx(ctx.Ctx, "PIPELINE", "[%s] Recovered from panic: %v", p.Name, r)
			err = fmt.Errorf("pipeline panic: %v", r)
			ctx.Error = err
		}
		p.logSummary(ctx, start, ctx.StageTimings[timingsStart:])
	}()

	for i := startIndex; i < len(p.stages); i++ {
		if ctx.StopPipeline {
			logger.BotCtx(ctx.Ctx, "⏹️ Pipeline [%s] stopped at stage %s", p.Name, p.stages[i].Name)
			break
		}

		stage := p.stages[i]
		// Medição em defer interno: stage que panica também é medido
		// antes de o recover do ExecuteFrom transformar em erro.
		stageErr := func() error {
			stageStart := time.Now()
			defer func() {
				elapsed := time.Since(stageStart)
				ctx.StageTimings = append(ctx.StageTimings, StageTiming{Name: stage.Name, Duration: elapsed})
				metrics.Observe("channelpost_stage_duration_seconds",
					"Duracao de cada stage do pipeline channelPost.",
					elapsed.Seconds(),
					metrics.Labels{"pipeline": strings.ToLower(p.Name), "stage": stage.Name})
			}()
			return stage.Run(ctx)
		}()

		if stageErr != nil {
			ctx.Error = stageErr
			logger.ErrorCtx(ctx.Ctx, "PIPELINE", "[%s] Error at stage %s: %v", p.Name, stage.Name, stageErr)
			return stageErr
		}
	}

	return nil
}

// logSummary emite UMA linha por pipeline executado com o total e o
// tempo de cada stage — é o que permite ver onde os segundos de um
// post foram gastos sem ligar profiler. Sem IDs (correlação pelo
// update_id do contexto, como o resto do log).
func (p *PipelineTelego) logSummary(ctx *ProcessingContextTelego, start time.Time, timings []StageTiming) {
	var b strings.Builder
	fmt.Fprintf(&b, "⏱️ [%s] total=%dms", p.Name, time.Since(start).Milliseconds())
	for _, t := range timings {
		fmt.Fprintf(&b, " %s=%dms", t.Name, t.Duration.Milliseconds())
	}
	logger.InfoCtx(ctx.Ctx, "PIPELINE", "%s", b.String())
}

// NewProcessingContextTelego creates a fresh context for a telego update.
func NewProcessingContextTelego(ctx context.Context, b *telego.Bot, update telego.Update, p *PipelineTelego) *ProcessingContextTelego {
	return &ProcessingContextTelego{
		Ctx:      ctx,
		Bot:      b,
		Update:   update,
		Pipeline: p,
	}
}
