package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/leirbagxis/FreddyBot/internal/metrics"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
)

func setupObservabilityRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RequestID())
	r.Use(Metrics())
	r.GET("/ping/:id", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"requestID": c.GetString("requestID"),
			"ctxID":     logger.RequestIDFromContext(c.Request.Context()),
		})
	})
	return r
}

func TestRequestIDGenerated(t *testing.T) {
	r := setupObservabilityRouter()
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ping/1", nil))

	id := w.Header().Get(RequestIDHeader)
	if id == "" {
		t.Fatal("X-Request-ID não devolvido no header")
	}
	if !strings.Contains(w.Body.String(), id) {
		t.Errorf("ID do header %q não é o mesmo do contexto: %s", id, w.Body.String())
	}
}

func TestRequestIDPropagatedFromClient(t *testing.T) {
	r := setupObservabilityRouter()
	req := httptest.NewRequest(http.MethodGet, "/ping/2", nil)
	req.Header.Set(RequestIDHeader, "abc-123_test.1")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if got := w.Header().Get(RequestIDHeader); got != "abc-123_test.1" {
		t.Errorf("esperava propagar abc-123_test.1, veio %q", got)
	}
}

func TestRequestIDInvalidReplaced(t *testing.T) {
	r := setupObservabilityRouter()
	req := httptest.NewRequest(http.MethodGet, "/ping/3", nil)
	req.Header.Set(RequestIDHeader, "id com espacos\ne quebra")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if got := w.Header().Get(RequestIDHeader); got == "" || strings.Contains(got, " ") {
		t.Errorf("ID inválido deveria ser substituído, veio %q", got)
	}
}

func TestMetricsMiddlewareRecords(t *testing.T) {
	r := setupObservabilityRouter()
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ping/4", nil))

	out := metrics.Default.Render()
	if !strings.Contains(out, `http_requests_total{method="GET",route="/ping/:id",status="200"}`) {
		t.Errorf("contador HTTP não registrado:\n%s", out)
	}
	if !strings.Contains(out, `http_request_duration_seconds_count{method="GET",route="/ping/:id"}`) {
		t.Errorf("histograma HTTP não registrado:\n%s", out)
	}
}

func TestNormalizeMethodClosedList(t *testing.T) {
	for _, m := range []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"} {
		if got := NormalizeMethod(m); got != m {
			t.Errorf("NormalizeMethod(%q) = %q", m, got)
		}
	}
	for _, m := range []string{"BREW", "get", "", "X-CUSTOM-METHOD-123"} {
		if got := NormalizeMethod(m); got != "OTHER" {
			t.Errorf("NormalizeMethod(%q) = %q, esperava OTHER", m, got)
		}
	}
}

func TestMetricsMiddlewareNormalizesArbitraryMethod(t *testing.T) {
	r := setupObservabilityRouter()
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("BREW", "/ping/9", nil))
	out := metrics.Default.Render()
	if strings.Contains(out, `method="BREW"`) {
		t.Errorf("método arbitrário não pode virar label:\n%s", out)
	}
	if !strings.Contains(out, `http_requests_total{method="OTHER",route="unmatched",status="404"}`) {
		t.Errorf("esperava série method=OTHER:\n%s", out)
	}
}
