package broadcast

import (
	"context"
	"strings"
	"time"
)

// Run processa jobs vencidos até o contexto ser cancelado.
func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

		// Recupera entregas presas em 'processing' (processo caiu no meio).
		_, _ = s.store.RecoverStale(ctx, s.now().Add(-5*time.Minute))

		jobs, err := s.store.ListDueJobs(ctx, s.now(), 5)
		if err != nil {
			continue
		}
		for _, job := range jobs {
			if ctx.Err() != nil {
				return
			}
			s.processJob(ctx, job)
		}
	}
}

func (s *Service) processJob(ctx context.Context, job Job) {
	if current, err := s.store.GetJob(ctx, job.ID); err == nil && current != nil {
		if current.Status == StatusCanceled {
			_ = s.store.MarkPendingSkipped(ctx, job.ID, "broadcast cancelado")
			return
		}
		job = *current
	}

	if job.Status == StatusQueued {
		claimed, err := s.store.MarkSending(ctx, job.ID)
		if err != nil || !claimed {
			return
		}
	}

	for {
		if ctx.Err() != nil {
			return
		}

		current, err := s.store.GetJob(ctx, job.ID)
		if err != nil || current == nil {
			return
		}
		if current.Status == StatusCanceled {
			_ = s.store.MarkPendingSkipped(ctx, job.ID, "broadcast cancelado")
			return
		}

		pending, err := s.store.ListPendingDeliveries(ctx, job.ID, 100)
		if err != nil || len(pending) == 0 {
			s.notifyDone(ctx, job.ID)
			return
		}

		for _, delivery := range pending {
			if ctx.Err() != nil {
				return
			}
			s.processDelivery(ctx, *current, delivery)
		}
	}
}

func (s *Service) processDelivery(ctx context.Context, job Job, delivery Delivery) {
	claimed, ok, err := s.store.ClaimDelivery(ctx, delivery.ID)
	if err != nil || !ok || claimed == nil {
		return
	}

	if err := s.limiter.Wait(ctx); err != nil {
		return
	}

	err = s.sender.Send(ctx, claimed.TargetType, claimed.TargetID, job.Message)
	if err == nil {
		_ = s.store.MarkDeliverySent(ctx, job.ID, claimed.ID)
		return
	}

	reason := err.Error()
	if isNonRetryable(err) || claimed.Attempts >= s.maxAttempts {
		_ = s.store.MarkDeliveryFailed(ctx, job.ID, claimed.ID, reason)
		return
	}
	_ = s.store.MarkDeliveryRetry(ctx, job.ID, claimed.ID, reason)
}

// notifyDone avisa o callback quando o job termina (done).
func (s *Service) notifyDone(ctx context.Context, jobID string) {
	if s.onDone == nil {
		return
	}
	job, err := s.store.GetJob(ctx, jobID)
	if err == nil && job != nil && job.Status == StatusDone {
		s.onDone(*job)
	}
}

// isNonRetryable indica falhas permanentes (bot bloqueado, chat inexistente...).
func isNonRetryable(err error) bool {
	msg := strings.ToLower(err.Error())
	for _, needle := range []string{
		"bot was blocked",
		"bot is blocked",
		"blocked by the user",
		"user is deactivated",
		"chat not found",
		"bot was kicked",
		"bot was removed",
		"forbidden: bot was",
	} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}
