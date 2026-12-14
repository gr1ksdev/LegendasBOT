package channelpost

import (
	"context"
	"strings"
	"testing"
	"time"

	dbmodels "github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/metrics"
	"github.com/mymmrac/telego"
)

// Stages nomeados aparecem na medição (StageTimings) e no histograma
// channelpost_stage_duration_seconds com labels pipeline+stage.
func TestPipelineNamedStagesAreMeasured(t *testing.T) {
	p := NewNamedPipelineTelego("Execution",
		Named("transform", func(ctx *ProcessingContextTelego) error { return nil }),
		Named("send", func(ctx *ProcessingContextTelego) error {
			time.Sleep(5 * time.Millisecond)
			return nil
		}),
	)
	ctx := NewProcessingContextTelego(context.Background(), nil, testJob(-1002, 2).Update, p)
	if err := p.Execute(ctx); err != nil {
		t.Fatalf("Execute: %v", err)
	}

	if len(ctx.StageTimings) != 2 {
		t.Fatalf("StageTimings = %v, esperado 2 medições", ctx.StageTimings)
	}
	if ctx.StageTimings[0].Name != "transform" || ctx.StageTimings[1].Name != "send" {
		t.Fatalf("nomes medidos = %q, %q", ctx.StageTimings[0].Name, ctx.StageTimings[1].Name)
	}
	if ctx.StageTimings[1].Duration < 5*time.Millisecond {
		t.Fatalf("duração do send = %v, esperado >= 5ms", ctx.StageTimings[1].Duration)
	}

	out := metrics.Default.Render()
	for _, want := range []string{
		`channelpost_stage_duration_seconds_count{pipeline="execution",stage="transform"}`,
		`channelpost_stage_duration_seconds_count{pipeline="execution",stage="send"}`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("histograma sem %q", want)
		}
	}
}

// Pipeline antigo (stages sem nome) continua funcionando e mede como
// stage_<posição>.
func TestPipelineUnnamedStagesFallbackName(t *testing.T) {
	p := NewPipelineTelego("Discovery",
		func(ctx *ProcessingContextTelego) error { return nil },
	)
	ctx := NewProcessingContextTelego(context.Background(), nil, testJob(-1003, 3).Update, p)
	if err := p.Execute(ctx); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if len(ctx.StageTimings) != 1 || ctx.StageTimings[0].Name != "stage_1" {
		t.Fatalf("StageTimings = %v", ctx.StageTimings)
	}
}

// O delay natural da reação (500ms-2s) roda fora do job: o stage
// retorna na hora e libera o lock do canal. Bot nil de propósito — a
// goroutine recupera o panic e o stage nem percebe.
func TestNativeReactionsStageDoesNotBlockJob(t *testing.T) {
	stage := StageNativeReactionsTelego(Deps{})
	pCtx := &ProcessingContextTelego{
		Ctx: context.Background(),
		Update: telego.Update{ChannelPost: &telego.Message{
			MessageID: 10,
			Chat:      telego.Chat{ID: -1004},
		}},
		Channel: &dbmodels.Channel{
			NativeReactionsEnabled: true,
			NativeReactionMode:     "random",
		},
	}

	start := time.Now()
	if err := stage(pCtx); err != nil {
		t.Fatalf("stage: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 400*time.Millisecond {
		t.Fatalf("stage demorou %v; delay da reação deveria estar fora do job", elapsed)
	}
}
