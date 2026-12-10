package broadcast

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Sender entrega uma mensagem a um destinatário.
type Sender interface {
	Send(ctx context.Context, targetType string, targetID int64, msg Message) error
}

// Store persiste jobs e entregas.
type Store interface {
	CreateJob(ctx context.Context, job *Job, recipients []Recipient) error
	GetJob(ctx context.Context, id string) (*Job, error)
	ListJobs(ctx context.Context, limit, offset int) ([]Job, error)
	CountJobs(ctx context.Context) (int64, error)
	CancelJob(ctx context.Context, id string) (bool, error)
	RetryFailed(ctx context.Context, id string) (bool, error)

	ListDueJobs(ctx context.Context, now time.Time, limit int) ([]Job, error)
	MarkSending(ctx context.Context, id string) (bool, error)
	ListPendingDeliveries(ctx context.Context, jobID string, limit int) ([]Delivery, error)
	ClaimDelivery(ctx context.Context, deliveryID string) (*Delivery, bool, error)
	MarkDeliverySent(ctx context.Context, jobID, deliveryID string) error
	MarkDeliveryRetry(ctx context.Context, jobID, deliveryID, reason string) error
	MarkDeliveryFailed(ctx context.Context, jobID, deliveryID, reason string) error
	MarkPendingSkipped(ctx context.Context, jobID, reason string) error
	RecoverStale(ctx context.Context, before time.Time) (int, error)

	CountRecipients(ctx context.Context, audience string, targetID int64) (int, error)
	ListRecipients(ctx context.Context, audience string, targetID int64) ([]Recipient, error)
}

// Service orquestra broadcasts: preview, enfileiramento, cancelamento e retry.
type Service struct {
	store       Store
	sender      Sender
	limiter     *RateLimiter
	now         func() time.Time
	interval    time.Duration
	maxAttempts int
	onDone      func(Job)
}

// NewService cria o serviço.
func NewService(store Store, sender Sender) *Service {
	return &Service{
		store:       store,
		sender:      sender,
		limiter:     NewRateLimiter(25, 25),
		now:         time.Now,
		interval:    time.Second,
		maxAttempts: 3,
	}
}

// SetRateLimit ajusta o limitador (testes/admin).
func (s *Service) SetRateLimit(ratePerSecond, burst float64) {
	s.limiter = NewRateLimiter(ratePerSecond, burst)
}

// SetNow injeta o relógio (testes).
func (s *Service) SetNow(now func() time.Time) {
	if now != nil {
		s.now = now
	}
}

// SetInterval ajusta o intervalo do worker.
func (s *Service) SetInterval(d time.Duration) {
	if d > 0 {
		s.interval = d
	}
}

// SetMaxAttempts ajusta tentativas por entrega.
func (s *Service) SetMaxAttempts(n int) {
	if n > 0 {
		s.maxAttempts = n
	}
}

// SetOnDone registra o callback de conclusão (ex.: avisar o admin).
func (s *Service) SetOnDone(fn func(Job)) {
	s.onDone = fn
}

// PreviewCount conta destinatários sem enviar nada.
func (s *Service) PreviewCount(ctx context.Context, audience string, targetID int64) (int, error) {
	if err := validateAudience(audience, targetID); err != nil {
		return 0, err
	}
	return s.store.CountRecipients(ctx, audience, targetID)
}

// Enqueue valida, resolve a audiência e persiste job + entregas.
func (s *Service) Enqueue(ctx context.Context, actorID int64, in JobInput) (*Job, error) {
	if err := validateAudience(in.Audience, in.TargetID); err != nil {
		return nil, err
	}
	if in.Message.Empty() {
		return nil, ErrEmptyMessage
	}

	recipients, err := s.store.ListRecipients(ctx, in.Audience, in.TargetID)
	if err != nil {
		return nil, err
	}
	if len(recipients) == 0 {
		return nil, ErrNoRecipients
	}

	sendAt := in.SendAt
	if sendAt.IsZero() {
		sendAt = s.now()
	}

	job := &Job{
		ID:       uuid.NewString(),
		ActorID:  actorID,
		Audience: in.Audience,
		TargetID: in.TargetID,
		Message:  in.Message,
		SendAt:   sendAt,
		Status:   StatusQueued,
		Total:    len(recipients),
	}
	if err := s.store.CreateJob(ctx, job, recipients); err != nil {
		return nil, err
	}
	return job, nil
}

// Get devolve um job por ID.
func (s *Service) Get(ctx context.Context, id string) (*Job, error) {
	job, err := s.store.GetJob(ctx, id)
	if err != nil {
		return nil, err
	}
	if job == nil {
		return nil, ErrNotFound
	}
	return job, nil
}

// List devolve jobs paginados e o total.
func (s *Service) List(ctx context.Context, limit, offset int) ([]Job, int64, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	list, err := s.store.ListJobs(ctx, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	total, err := s.store.CountJobs(ctx)
	return list, total, err
}

// Cancel marca o job como cancelado (as pendentes viram skipped no worker).
func (s *Service) Cancel(ctx context.Context, id string) error {
	job, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if job.Status == StatusDone || job.Status == StatusCanceled {
		return ErrInvalidState
	}
	ok, err := s.store.CancelJob(ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		return ErrInvalidState
	}
	return nil
}

// RetryFailed devolve as entregas falhas para a fila.
func (s *Service) RetryFailed(ctx context.Context, id string) error {
	job, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if job.Status == StatusQueued || job.Status == StatusSending || job.Status == StatusCanceled {
		return ErrInvalidState
	}
	ok, err := s.store.RetryFailed(ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	return nil
}

func validateAudience(audience string, targetID int64) error {
	switch audience {
	case AudienceUsers, AudienceChannels:
		return nil
	case AudienceSingle:
		if targetID == 0 {
			return ErrInvalidAudience
		}
		return nil
	default:
		return ErrInvalidAudience
	}
}
