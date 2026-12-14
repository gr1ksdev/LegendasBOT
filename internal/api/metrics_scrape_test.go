package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/leirbagxis/FreddyBot/internal/container"
	"github.com/leirbagxis/FreddyBot/internal/metrics"
	"github.com/leirbagxis/FreddyBot/pkg/config"
)

func setupMetricsEngine(t *testing.T) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	registerObservabilityRoutes(r, &container.AppContainer{
		BroadcastQueue: container.NewBroadcastQueue(),
	})
	return r
}

func getMetrics(r *gin.Engine, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestMetricsScrapeToken(t *testing.T) {
	old := config.MetricsScrapeToken
	config.MetricsScrapeToken = "token-de-scrape-de-teste-123456"
	defer func() { config.MetricsScrapeToken = old }()
	r := setupMetricsEngine(t)

	// Bearer com o token dedicado: passa sem JWT.
	w := getMetrics(r, map[string]string{"Authorization": "Bearer token-de-scrape-de-teste-123456"})
	if w.Code != http.StatusOK {
		t.Fatalf("scrape token válido: esperava 200, veio %d (%s)", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "process_goroutines") {
		t.Errorf("scrape deveria trazer métricas de processo:\n%s", w.Body.String())
	}
	// Header alternativo.
	w = getMetrics(r, map[string]string{"X-Metrics-Token": "token-de-scrape-de-teste-123456"})
	if w.Code != http.StatusOK {
		t.Fatalf("X-Metrics-Token válido: esperava 200, veio %d", w.Code)
	}
	// Token errado: 401 (não cai no JWT).
	w = getMetrics(r, map[string]string{"Authorization": "Bearer token-errado"})
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("scrape token errado: esperava 401, veio %d", w.Code)
	}
	// Sem nada: caminho JWT existente barra.
	w = getMetrics(r, nil)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("sem auth: esperava 401, veio %d", w.Code)
	}
	// Bearer com cara de JWT (pontos) continua indo pro JWT, não é
	// tratado como tentativa de scrape.
	w = getMetrics(r, map[string]string{"Authorization": "Bearer aaa.bbb.ccc"})
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("JWT inválido: esperava 401, veio %d", w.Code)
	}
}

func TestMetricsWithoutScrapeTokenRequiresJWT(t *testing.T) {
	old := config.MetricsScrapeToken
	config.MetricsScrapeToken = ""
	defer func() { config.MetricsScrapeToken = old }()
	r := setupMetricsEngine(t)

	// Sem token configurado, Bearer qualquer não abre o /metrics.
	w := getMetrics(r, map[string]string{"Authorization": "Bearer qualquer-coisa"})
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("sem scrape token configurado: esperava 401, veio %d", w.Code)
	}
}

func TestApplyQueueSnapshotErrorRemovesSeries(t *testing.T) {
	metrics.SetGauge("test_queue_depth", "Teste.", 0, metrics.Labels{"queue": "queue"})
	applyQueueSnapshot("test", "test_queue_depth", "test_queue_age",
		map[string]int64{"fallback": 3}, map[string]float64{"fallback": 12},
		errTestSnapshot)
	out := metrics.Default.Render()
	if strings.Contains(out, `test_queue_depth{queue="queue"}`) {
		t.Errorf("erro de leitura não pode deixar profundidade 0 (falso-zero):\n%s", out)
	}
	if !strings.Contains(out, `test_queue_depth{queue="fallback"} 3`) ||
		!strings.Contains(out, `queue_scrape_success{system="test"} 0`) {
		t.Errorf("fallback conhecido e scrape_success=0 esperados:\n%s", out)
	}
}

var errTestSnapshot = &snapshotError{}

type snapshotError struct{}

func (*snapshotError) Error() string { return "redis fora" }
