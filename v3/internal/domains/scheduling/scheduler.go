// Package scheduling processa agendamentos de posts e deleções automáticas.
package scheduling

import (
	"context"
	"errors"
	"time"
)

// Job é um agendamento reivindicado para execução.
type Job struct {
	ID            string
	ChannelID     int64
	OwnerID       int64
	MessageID     int // usado pelo auto-delete
	Payload       []byte
	ScheduleType  string
	NextRunAt     time.Time
	RepeatUntil   time.Time
	RepeatDays    []int
	IntervalMin   int
	WindowStart   string
	WindowEnd     string
	PinMessage    bool
	AutoDeleteMin int
}

// Repo dá acesso persistente aos agendamentos, com claim atômico.
type Repo interface {
	// Claim marca o agendamento como em processamento e o retorna.
	// ok=false quando ele já não estava pendente.
	Claim(ctx context.Context, id string, now time.Time) (*Job, bool, error)
	MarkSent(ctx context.Context, id string, at time.Time) error
	Reschedule(ctx context.Context, id string, next time.Time) error
	MarkFailed(ctx context.Context, id string, reason string) error
	RecoverStale(ctx context.Context, before time.Time) (int, error)
	ListPending(ctx context.Context) ([]Job, error)
}

// Queue é a fila de prioridade (menor timestamp primeiro).
type Queue interface {
	Add(ctx context.Context, id string, at time.Time) error
	Remove(ctx context.Context, id string) error
	Due(ctx context.Context, now time.Time, limit int) ([]string, error)
	Clear(ctx context.Context) error
	Size(ctx context.Context) (int64, error)
}

// Sender entrega o post no canal.
type Sender interface {
	Send(ctx context.Context, job Job) error
}

// Service processa os agendamentos devidos.
type Service struct {
	repo     Repo
	queue    Queue
	sender   Sender
	now      func() time.Time
	wake     chan struct{}
	interval time.Duration
	onError  func(error)
}

// NewService cria o scheduler.
func NewService(repo Repo, queue Queue, sender Sender) *Service {
	return &Service{
		repo:     repo,
		queue:    queue,
		sender:   sender,
		now:      time.Now,
		wake:     make(chan struct{}, 1),
		interval: 5 * time.Second,
		onError:  func(error) {},
	}
}

// SetInterval ajusta o intervalo do loop (testes/dev).
func (s *Service) SetInterval(d time.Duration) {
	if d > 0 {
		s.interval = d
	}
}

// SetNow injeta o relógio (testes).
func (s *Service) SetNow(now func() time.Time) {
	if now != nil {
		s.now = now
	}
}

// SetErrorHandler registra o destino dos erros do loop.
func (s *Service) SetErrorHandler(fn func(error)) {
	if fn != nil {
		s.onError = fn
	}
}

// Wake pede processamento imediato.
func (s *Service) Wake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Rebuild recupera claims stale e repopula a fila a partir do banco.
func (s *Service) Rebuild(ctx context.Context) error {
	if _, err := s.repo.RecoverStale(ctx, s.now().Add(-5*time.Minute)); err != nil {
		return err
	}

	pending, err := s.repo.ListPending(ctx)
	if err != nil {
		return err
	}
	if err := s.queue.Clear(ctx); err != nil {
		return err
	}
	for _, job := range pending {
		if err := s.queue.Add(ctx, job.ID, job.NextRunAt); err != nil {
			return err
		}
	}
	return nil
}

// Run processa a fila até o contexto ser cancelado.
func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
		case <-ticker.C:
		}

		if _, err := s.ProcessDue(ctx); err != nil && !errors.Is(err, context.Canceled) {
			s.onError(err)
		}
	}
}

// ProcessDue executa os jobs vencidos e devolve quantos foram processados.
func (s *Service) ProcessDue(ctx context.Context) (int, error) {
	now := s.now()
	ids, err := s.queue.Due(ctx, now, 50)
	if err != nil {
		return 0, err
	}

	processed := 0
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return processed, err
		}

		job, ok, err := s.repo.Claim(ctx, id, now)
		if err != nil {
			return processed, err
		}
		if !ok {
			// já foi processado ou removido do banco
			_ = s.queue.Remove(ctx, id)
			continue
		}

		if err := s.sender.Send(ctx, *job); err != nil {
			_ = s.repo.MarkFailed(ctx, id, err.Error())
			_ = s.queue.Remove(ctx, id)
			s.onError(err)
			continue
		}

		_ = s.repo.MarkSent(ctx, id, now)

		if next, ok := NextRun(*job, now); ok {
			if err := s.repo.Reschedule(ctx, id, next); err != nil {
				s.onError(err)
				_ = s.queue.Remove(ctx, id)
			} else if err := s.queue.Add(ctx, id, next); err != nil {
				s.onError(err)
			}
		} else {
			_ = s.queue.Remove(ctx, id)
		}
		processed++
	}
	return processed, nil
}
