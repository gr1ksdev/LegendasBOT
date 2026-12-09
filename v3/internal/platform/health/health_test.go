package health

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type fakePinger struct{ err error }

func (f fakePinger) Ping(context.Context) error { return f.err }

func TestReadyAllOK(t *testing.T) {
	h := Ready(Check{Name: "db", Pinger: fakePinger{}}, Check{Name: "redis", Pinger: fakePinger{}})
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, quer 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "ready") {
		t.Errorf("body = %q, quer ready", rec.Body.String())
	}
}

func TestReadyReportsFailures(t *testing.T) {
	h := Ready(
		Check{Name: "db", Pinger: fakePinger{}},
		Check{Name: "redis", Pinger: fakePinger{err: errors.New("down")}},
	)
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, quer 503", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "redis") {
		t.Errorf("body = %q, deveria citar redis", rec.Body.String())
	}
}

func TestLive(t *testing.T) {
	rec := httptest.NewRecorder()
	Live(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, quer 200", rec.Code)
	}
}
