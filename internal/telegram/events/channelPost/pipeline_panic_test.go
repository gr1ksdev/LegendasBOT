package channelpost

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// B2: panic em stage vira erro retornado (antes retornava nil e o
// job era confirmado como sucesso, sem retry/dead-letter).
func TestPipelinePanicBecomesError(t *testing.T) {
	p := NewPipelineTelego("test",
		func(ctx *ProcessingContextTelego) error { return nil },
		func(ctx *ProcessingContextTelego) error { panic("stage quebrou") },
		func(ctx *ProcessingContextTelego) error {
			t.Error("stage após o panic não deveria rodar")
			return nil
		},
	)
	ctx := NewProcessingContextTelego(context.Background(), nil, testJob(-1001, 1).Update, p)
	err := p.Execute(ctx)
	if err == nil {
		t.Fatal("Execute retornou nil após panic em stage")
	}
	if !strings.Contains(err.Error(), "stage quebrou") {
		t.Fatalf("erro = %v", err)
	}
	if ctx.Error == nil {
		t.Fatal("ctx.Error deveria estar preenchido")
	}
}

func TestPipelineStageErrorPropagates(t *testing.T) {
	want := errors.New("falha de stage")
	p := NewPipelineTelego("test", func(ctx *ProcessingContextTelego) error { return want })
	ctx := NewProcessingContextTelego(context.Background(), nil, testJob(-1001, 1).Update, p)
	if err := p.Execute(ctx); !errors.Is(err, want) {
		t.Fatalf("err = %v, esperado %v", err, want)
	}
}
