package metrics

import (
	"strings"
	"testing"
)

func TestRenderCounterGaugeHistogram(t *testing.T) {
	r := NewRegistry()
	r.Inc("http_requests_total", "Total.", Labels{"method": "GET", "route": "/healthz", "status": "200"})
	r.Inc("http_requests_total", "Total.", Labels{"status": "200", "route": "/healthz", "method": "GET"})
	r.Inc("http_requests_total", "Total.", Labels{"method": "POST", "route": "/api/login", "status": "401"})
	r.SetGauge("broadcast_queue_depth", "Profundidade.", 7, Labels{"queue": "queue"})
	r.Observe("http_request_duration_seconds", "Duracao.", 0.03, Labels{"method": "GET", "route": "/healthz"})
	r.Observe("http_request_duration_seconds", "Duracao.", 3, Labels{"method": "GET", "route": "/healthz"})

	out := r.Render()
	for _, want := range []string{
		"# TYPE http_requests_total counter",
		`http_requests_total{method="GET",route="/healthz",status="200"} 2`,
		`http_requests_total{method="POST",route="/api/login",status="401"} 1`,
		"# TYPE broadcast_queue_depth gauge",
		`broadcast_queue_depth{queue="queue"} 7`,
		"# TYPE http_request_duration_seconds histogram",
		`http_request_duration_seconds_bucket{le="0.05",method="GET",route="/healthz"} 1`,
		`http_request_duration_seconds_bucket{le="+Inf",method="GET",route="/healthz"} 2`,
		`http_request_duration_seconds_count{method="GET",route="/healthz"} 2`,
		`http_request_duration_seconds_sum{method="GET",route="/healthz"} 3.03`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("saída sem %q\n---\n%s", want, out)
		}
	}
}

func TestRenderEscapesLabelValues(t *testing.T) {
	r := NewRegistry()
	r.Inc("x_total", "X.", Labels{"route": "/a\"b\\c\nd"})
	out := r.Render()
	if !strings.Contains(out, `x_total{route="/a\"b\\c\nd"} 1`) {
		t.Errorf("escape de label incorreto:\n%s", out)
	}
}
