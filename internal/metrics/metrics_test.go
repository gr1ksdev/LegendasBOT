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

func TestObserveJobBucketsCoverMinutes(t *testing.T) {
	r := NewRegistry()
	r.ObserveJob("job_duration_seconds", "Job.", 90, Labels{"result": "ok"})
	r.ObserveJob("job_duration_seconds", "Job.", 1500, Labels{"result": "ok"})
	out := r.Render()
	for _, want := range []string{
		`job_duration_seconds_bucket{le="60",result="ok"} 0`,
		`job_duration_seconds_bucket{le="120",result="ok"} 1`,
		`job_duration_seconds_bucket{le="1800",result="ok"} 2`,
		`job_duration_seconds_count{result="ok"} 2`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("saída sem %q\n---\n%s", want, out)
		}
	}
}

func TestDeleteGaugeRemovesSeries(t *testing.T) {
	r := NewRegistry()
	r.SetGauge("broadcast_queue_depth", "Profundidade.", 0, Labels{"queue": "queue"})
	r.DeleteGauge("broadcast_queue_depth", Labels{"queue": "queue"})
	if out := r.Render(); strings.Contains(out, `broadcast_queue_depth{queue="queue"}`) {
		t.Errorf("série removida não deveria renderizar (falso-zero):\n%s", out)
	}
}

func TestRecordHelpersAndProcessCollector(t *testing.T) {
	RecordTelegramError("test", nil) // nil não conta nem panica
	RecordAuthFailure("test_flow", "test_reason")
	RecordPost("test_source", "ok")
	RecordCache("test_cache", "l1", "hit")
	Heartbeat("test_loop")
	CollectProcess()
	out := Default.Render()
	for _, want := range []string{
		`auth_failures_total{flow="test_flow",reason="test_reason"}`,
		`posts_total{result="ok",source="test_source"}`,
		`cache_requests_total{cache="test_cache",layer="l1",result="hit"}`,
		`background_loop_last_iteration_timestamp_seconds{loop="test_loop"}`,
		"process_goroutines ",
		"go_heap_alloc_bytes ",
		"go_gc_cycles_total ",
		"process_uptime_seconds ",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("saída sem %q", want)
		}
	}
}
