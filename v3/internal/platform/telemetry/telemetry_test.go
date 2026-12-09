package telemetry

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMetricsHandler(t *testing.T) {
	tel, err := New(Config{Addr: ""})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	rec := httptest.NewRecorder()
	tel.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, quer 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "go_goroutines") {
		t.Error("esperava métricas padrão do Go no /metrics")
	}
}

func TestPprofIndex(t *testing.T) {
	tel, err := New(Config{Addr: ""})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	rec := httptest.NewRecorder()
	tel.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/debug/pprof/", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, quer 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "goroutine") {
		t.Error("esperava o índice do pprof")
	}
}

func TestInvalidSentryDSN(t *testing.T) {
	if _, err := New(Config{Addr: "", SentryDSN: "dsn-inválida"}); err == nil {
		t.Fatal("esperava erro para DSN inválida")
	}
}
