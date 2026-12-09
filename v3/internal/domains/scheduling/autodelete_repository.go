package scheduling

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	schedulingdb "github.com/leirbagxis/FreddyBot/v3/internal/domains/scheduling/db"
)

// AutoDeleteRepository implementa Repo sobre auto_delete_posts.
type AutoDeleteRepository struct {
	q *schedulingdb.Queries
}

// NewAutoDeleteRepository cria o repositório.
func NewAutoDeleteRepository(dbtx schedulingdb.DBTX) *AutoDeleteRepository {
	return &AutoDeleteRepository{q: schedulingdb.New(dbtx)}
}

var _ Repo = (*AutoDeleteRepository)(nil)

// Insert agenda a exclusão de uma mensagem.
func (r *AutoDeleteRepository) Insert(ctx context.Context, channelID int64, messageID int, at time.Time) error {
	return r.q.InsertAutoDelete(ctx, schedulingdb.InsertAutoDeleteParams{
		ChannelID:         channelID,
		TelegramMessageID: int32(messageID),
		DeleteAt:          pgtype.Timestamptz{Time: at, Valid: true},
	})
}

// Claim reivindica a exclusão pendente.
func (r *AutoDeleteRepository) Claim(ctx context.Context, id string, _ time.Time) (*Job, bool, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return nil, false, nil
	}

	row, err := r.q.ClaimAutoDelete(ctx, uid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, false, nil
		}
		return nil, false, err
	}

	job := Job{
		ID:           row.ID.String(),
		ChannelID:    row.ChannelID,
		MessageID:    int(row.TelegramMessageID),
		ScheduleType: "once",
		NextRunAt:    row.DeleteAt.Time,
	}
	return &job, true, nil
}

// MarkSent marca a exclusão como concluída.
func (r *AutoDeleteRepository) MarkSent(ctx context.Context, id string, _ time.Time) error {
	uid, err := uuid.Parse(id)
	if err != nil {
		return err
	}
	return r.q.MarkAutoDeleteDone(ctx, uid)
}

// Reschedule não se aplica a exclusões (one-shot).
func (r *AutoDeleteRepository) Reschedule(context.Context, string, time.Time) error { return nil }

// MarkFailed registra a falha.
func (r *AutoDeleteRepository) MarkFailed(ctx context.Context, id, _ string) error {
	uid, err := uuid.Parse(id)
	if err != nil {
		return err
	}
	return r.q.MarkAutoDeleteFailed(ctx, uid)
}

// RecoverStale devolve exclusões travadas (processo caiu) para pending.
func (r *AutoDeleteRepository) RecoverStale(ctx context.Context, before time.Time) (int, error) {
	n, err := r.q.RecoverStaleAutoDelete(ctx, pgtype.Timestamptz{Time: before, Valid: true})
	return int(n), err
}

// ListPending devolve as exclusões pendentes.
func (r *AutoDeleteRepository) ListPending(ctx context.Context) ([]Job, error) {
	rows, err := r.q.ListPendingAutoDelete(ctx)
	if err != nil {
		return nil, err
	}

	out := make([]Job, 0, len(rows))
	for _, row := range rows {
		out = append(out, Job{
			ID:           row.ID.String(),
			ChannelID:    row.ChannelID,
			MessageID:    int(row.TelegramMessageID),
			ScheduleType: "once",
			NextRunAt:    row.DeleteAt.Time,
		})
	}
	return out, nil
}
