package telegram

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/metrics"
	"github.com/mymmrac/telego/telegoapi"
)

// metricsCaller envolve o Caller HTTP padrão do telego (net/http):
// TODA chamada à Bot API passa aqui, então
// classificação de erro (429/403/bloqueio/400) e latência são medidas
// num ponto só, sem instrumentar cada handler. O método vem do último
// segmento da URL (nome do método da Bot API, conjunto fechado).
// net/http em vez do FastHTTP padrão: em 2026-12-15 as conexões
// fasthttp para api.telegram.org passaram a ser resetadas
// (connection reset by peer) e os bots com telego ficaram offline.
type metricsCaller struct {
	next telegoapi.Caller
}

func newMetricsCaller() metricsCaller {
	return metricsCaller{next: telegoapi.DefaultHTTPCaller}
}

var apiMethodPattern = regexp.MustCompile(`^[a-zA-Z]+$`)

func apiMethodFromURL(url string) string {
	method := url
	if i := strings.LastIndex(url, "/"); i >= 0 {
		method = url[i+1:]
	}
	if !apiMethodPattern.MatchString(method) {
		return "other"
	}
	return method
}

func (c metricsCaller) Call(ctx context.Context, url string, data *telegoapi.RequestData) (*telegoapi.Response, error) {
	method := apiMethodFromURL(url)
	start := time.Now()
	resp, err := c.next.Call(ctx, url, data)
	metrics.Observe("telegram_api_request_duration_seconds",
		"Duracao das chamadas a Bot API por metodo.",
		time.Since(start).Seconds(), metrics.Labels{"method": method})

	var apiErr error
	switch {
	case err != nil:
		apiErr = err
	case resp != nil && resp.Error != nil && resp.ErrorCode != 0:
		apiErr = resp.Error
	}
	result := "ok"
	if apiErr != nil {
		result = "error"
		metrics.RecordTelegramError("api_caller", apiErr)
	}
	metrics.Inc("telegram_api_requests_total", "Chamadas a Bot API por metodo e resultado.",
		metrics.Labels{"method": method, "result": result})
	return resp, err
}
