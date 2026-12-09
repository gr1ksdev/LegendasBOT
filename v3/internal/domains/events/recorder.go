package events

import (
	"context"
	"sync"
	"time"

	"go.uber.org/zap"
)

// Recorder grava eventos de forma assíncrona, sem bloquear o pipeline.
type Recorder struct {
	store Store
	log   *zap.Logger
	ch    chan Event
	wg    sync.WaitGroup
}

// NewRecorder inicia o worker de gravação. buffer <= 0 usa 1024.
func NewRecorder(store Store, log *zap.Logger, buffer int) *Recorder {
	if buffer <= 0 {
		buffer = 1024
	}
	r := &Recorder{store: store, log: log, ch: make(chan Event, buffer)}

	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		for e := range r.ch {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			if err := r.store.Record(ctx, e); err != nil {
				r.log.Warn("registrar evento de canal", zap.Error(err))
			}
			cancel()
		}
	}()
	return r
}

// Record enfileira o evento. Com o buffer cheio o evento é descartado: logs
// nunca podem derrubar o pipeline.
func (r *Recorder) Record(_ context.Context, e Event) {
	select {
	case r.ch <- e:
	default:
	}
}

// Close espera o buffer ser gravado.
func (r *Recorder) Close() {
	close(r.ch)
	r.wg.Wait()
}
