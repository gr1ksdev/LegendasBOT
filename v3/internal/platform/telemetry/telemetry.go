// Package telemetry expõe métricas Prometheus e pprof numa porta interna,
// e integra o Sentry para agregação de erros.
package telemetry

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/pprof"
	"time"

	"github.com/getsentry/sentry-go"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Config configura a telemetria.
type Config struct {
	Addr      string // ex.: 127.0.0.1:9090; vazio desabilita o servidor
	AppEnv    string
	SentryDSN string // vazio desabilita o Sentry
}

// Telemetry agrega o registry de métricas, o servidor interno e o Sentry.
type Telemetry struct {
	Registry *prometheus.Registry
	Handler  http.Handler

	srv           *http.Server
	sentryEnabled bool
}

// New monta o registry (métricas de Go e de processo), o handler de
// /metrics + /debug/pprof e, se configurado, inicializa o Sentry.
func New(cfg Config) (*Telemetry, error) {
	t := &Telemetry{Registry: prometheus.NewRegistry()}
	t.Registry.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
	)

	if cfg.SentryDSN != "" {
		if err := sentry.Init(sentry.ClientOptions{
			Dsn:         cfg.SentryDSN,
			Environment: cfg.AppEnv,
		}); err != nil {
			return nil, fmt.Errorf("sentry: %w", err)
		}
		t.sentryEnabled = true
	}

	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.HandlerFor(t.Registry, promhttp.HandlerOpts{}))
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
	t.Handler = mux

	if cfg.Addr != "" {
		t.srv = &http.Server{
			Addr:              cfg.Addr,
			Handler:           mux,
			ReadHeaderTimeout: 5 * time.Second,
		}
	}
	return t, nil
}

// Start sobe o servidor interno em background e devolve um canal com erros
// fatais (fechado quando tudo termina).
func (t *Telemetry) Start() <-chan error {
	errCh := make(chan error, 1)
	if t.srv == nil {
		close(errCh)
		return errCh
	}
	go func() {
		defer close(errCh)
		if err := t.srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()
	return errCh
}

// Shutdown encerra o servidor interno e descarrega eventos pendentes do Sentry.
func (t *Telemetry) Shutdown(ctx context.Context) error {
	var err error
	if t.srv != nil {
		err = t.srv.Shutdown(ctx)
	}
	if t.sentryEnabled {
		sentry.Flush(2 * time.Second)
	}
	return err
}

// CaptureError envia um erro ao Sentry (no-op se desabilitado).
func (t *Telemetry) CaptureError(err error) {
	if t.sentryEnabled && err != nil {
		sentry.CaptureException(err)
	}
}
