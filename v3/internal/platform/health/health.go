// Package health fornece os handlers de liveness e readiness.
package health

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Pinger é qualquer dependência que saiba se declarar viva (pgxpool.Pool,
// cache.Client, etc.).
type Pinger interface {
	Ping(ctx context.Context) error
}

// Check associa um nome legível a uma dependência.
type Check struct {
	Name   string
	Pinger Pinger
}

// Live responde 200 se o processo está de pé (não checa dependências).
func Live(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

// Ready responde 200 apenas se todas as dependências responderem ao ping
// dentro do timeout.
func Ready(checks ...Check) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		var failed []string
		for _, check := range checks {
			if err := check.Pinger.Ping(ctx); err != nil {
				failed = append(failed, check.Name)
			}
		}

		if len(failed) > 0 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = fmt.Fprintf(w, "unavailable: %s", strings.Join(failed, ", "))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ready"))
	}
}
