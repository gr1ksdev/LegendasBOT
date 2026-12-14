package logger

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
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

func TestLevelFilterAndJSONAndNoANSI(t *testing.T) {
	var buf bytes.Buffer
	defer ConfigureFromEnv()

	Configure(LevelWarn, false, false, &buf, &buf)
	Info("APP", "nao aparece")
	Warn("APP", "aparece %d", 1)
	out := buf.String()
	if strings.Contains(out, "nao aparece") || !strings.Contains(out, "[WARN] [APP] aparece 1") {
		t.Errorf("filtro de nível/formato texto inesperado: %q", out)
	}
	if strings.Contains(out, "\033[") {
		t.Errorf("texto sem cor não pode ter ANSI: %q", out)
	}

	buf.Reset()
	Configure(LevelDebug, true, true, &buf, &buf)
	ctx := WithUpdateID(WithRequestID(context.Background(), "req-9"), 7)
	ErrorCtx(ctx, "BOT", "falhou")
	var entry map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(buf.Bytes()), &entry); err != nil {
		t.Fatalf("JSON inválido %q: %v", buf.String(), err)
	}
	if entry["level"] != "error" || entry["module"] != "BOT" || entry["msg"] != "falhou" ||
		entry["req"] != "req-9" || entry["upd"] != float64(7) {
		t.Errorf("campos JSON inesperados: %v", entry)
	}
	if strings.Contains(buf.String(), "\033[") {
		t.Errorf("JSON não pode ter ANSI: %q", buf.String())
	}
}
