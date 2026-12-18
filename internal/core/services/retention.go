package services

import (
	"context"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
)

// Retenção de tabelas de histórico (auditoria Pacote 2): auto_delete e
// scheduled finalizados, votes antigos e eviction LRU do cache de
// emojis. Roda de hora em hora com claim distribuído (só uma
// instância limpa por janela; Redis fora = fail-open, é idempotente).
const (
	retentionFinishedDays = 90
	retentionVotesDays    = 180
	maxCachedCustomEmojis = 2000
)

type RetentionService struct {
	repo *repositories.RetentionRepository
}

func NewRetentionService(repo *repositories.RetentionRepository) *RetentionService {
	return &RetentionService{repo: repo}
}

// CleanupOnce executa uma passada de retenção e devolve o total
// apagado por tabela (para log/teste).
func (s *RetentionService) CleanupOnce(ctx context.Context, now time.Time) map[string]int64 {
	result := map[string]int64{}
	if s == nil || s.repo == nil {
		return result
	}
	finishedCutoff := now.AddDate(0, 0, -retentionFinishedDays)
	votesCutoff := now.AddDate(0, 0, -retentionVotesDays)

	steps := []struct {
		name string
		fn   func() (int64, error)
	}{
		{"auto_delete_posts", func() (int64, error) { return s.repo.DeleteFinishedAutoDelete(ctx, finishedCutoff) }},
		{"scheduled_posts", func() (int64, error) { return s.repo.DeleteFinishedScheduled(ctx, finishedCutoff) }},
		{"votes", func() (int64, error) { return s.repo.DeleteOldVotes(ctx, votesCutoff) }},
		{"broadcast_batches", func() (int64, error) { return s.repo.DeleteOldBroadcastBatches(ctx, finishedCutoff) }},
		{"broadcast_job_outcomes", func() (int64, error) { return s.repo.DeleteOldBroadcastJobOutcomes(ctx, finishedCutoff) }},
		{"admin_alert_states", func() (int64, error) {
			return s.repo.DeleteOldAlertStates(ctx, now.AddDate(0, 0, -30))
		}},
		{"custom_emojis", func() (int64, error) { return s.repo.EvictCustomEmojis(ctx, maxCachedCustomEmojis) }},
	}
	for _, step := range steps {
		deleted, err := step.fn()
		if err != nil {
			logger.WarnCtx(ctx, "RETENTION", "Falha na retenção de %s: %v", step.name, err)
			continue
		}
		result[step.name] = deleted
		if deleted > 0 {
			logger.InfoCtx(ctx, "RETENTION", "%s: %d registro(s) removidos pela retenção", step.name, deleted)
		}
	}
	return result
}

// StartCleanupScheduler roda a retenção no startup e de hora em hora.
func (s *RetentionService) StartCleanupScheduler(ctx context.Context) {
	if s == nil || s.repo == nil {
		return
	}
	cleanup := func() {
		claimed, err := claimRetentionCleanup(ctx)
		if err != nil {
			logger.WarnCtx(ctx, "RETENTION", "Claim de retenção indisponível (%v), limpando sem coordenação (fail-open)", err)
		} else if !claimed {
			return
		}
		s.CleanupOnce(ctx, time.Now().UTC())
	}
	cleanup()
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cleanup()
		}
	}
}
