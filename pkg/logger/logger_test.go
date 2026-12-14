package logger

import (
	"context"
	"testing"
)

func TestCorrelationPrefix(t *testing.T) {
	ctx := WithUpdateID(WithRequestID(context.Background(), "req-1"), 42)
	if got := correlationPrefix(ctx); got != "[req=req-1] [upd=42] " {
		t.Errorf("prefixo inesperado: %q", got)
	}
	if got := correlationPrefix(context.Background()); got != "" {
		t.Errorf("sem IDs o prefixo deve ser vazio, veio %q", got)
	}
	if got := correlationPrefix(nil); got != "" {
		t.Errorf("ctx nil deve dar prefixo vazio, veio %q", got)
	}
	if RequestIDFromContext(ctx) != "req-1" || UpdateIDFromContext(ctx) != 42 {
		t.Error("extração de IDs falhou")
	}
}
