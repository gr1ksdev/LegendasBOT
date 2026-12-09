package scheduling

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	schedulingdb "github.com/leirbagxis/FreddyBot/v3/internal/domains/scheduling/db"
)

// ScheduledRepository implementa Repo sobre scheduled_posts.
type ScheduledRepository struct {
	q *schedulingdb.Queries
}

// NewScheduledRepository cria o repositório.
func NewScheduledRepository(dbtx schedulingdb.DBTX) *ScheduledRepository {
	return &ScheduledRepository{q: schedulingdb.New(dbtx)}
}

var _ Repo = (*ScheduledRepository)(nil)

// NewPost são os dados para agendar um post.
type NewPost struct {
	ChannelID     int64
	OwnerID       int64
	Payload       []byte
	At            time.Time
	Pin           bool
	AutoDeleteMin int
}

// Insert agenda um post para execução única e devolve o ID.
func (r *ScheduledRepository) Insert(ctx context.Context, p NewPost) (string, error) {
	id, err := r.q.InsertScheduledPost(ctx, schedulingdb.InsertScheduledPostParams{
		ChannelID:     p.ChannelID,
		OwnerID:       p.OwnerID,
		Payload:       p.Payload,
		At:            pgtype.Timestamptz{Time: p.At, Valid: true},
		PinMessage:    p.Pin,
		AutoDeleteMin: int32(p.AutoDeleteMin),
	})
	if err != nil {
		return "", err
	}
	return id.String(), nil
}

// Claim reivindica o agendamento pendente.
func (r *ScheduledRepository) Claim(ctx context.Context, id string, _ time.Time) (*Job, bool, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return nil, false, nil
	}

	row, err := r.q.ClaimScheduledPost(ctx, uid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, false, nil
		}
		return nil, false, err
	}

	job := newScheduledJob(row.ID, row.ChannelID, row.OwnerID, row.Payload, row.ScheduleType,
		row.NextRunAt, row.RepeatUntil, row.RepeatDays, row.IntervalMin,
		row.WindowStart, row.WindowEnd, row.PinMessage, row.AutoDeleteMin)
	return &job, true, nil
}

// MarkSent marca o agendamento como enviado.
func (r *ScheduledRepository) MarkSent(ctx context.Context, id string, _ time.Time) error {
	uid, err := uuid.Parse(id)
	if err != nil {
		return err
	}
	return r.q.MarkScheduledPostSent(ctx, uid)
}

// Reschedule devolve o agendamento à fila com a próxima execução.
func (r *ScheduledRepository) Reschedule(ctx context.Context, id string, next time.Time) error {
	uid, err := uuid.Parse(id)
	if err != nil {
		return err
	}
	return r.q.RescheduleScheduledPost(ctx, schedulingdb.RescheduleScheduledPostParams{
		ID:        uid,
		NextRunAt: pgtype.Timestamptz{Time: next, Valid: true},
	})
}

// MarkFailed registra a falha.
func (r *ScheduledRepository) MarkFailed(ctx context.Context, id, reason string) error {
	uid, err := uuid.Parse(id)
	if err != nil {
		return err
	}
	return r.q.MarkScheduledPostFailed(ctx, schedulingdb.MarkScheduledPostFailedParams{
		ID:        uid,
		LastError: pgtype.Text{String: reason, Valid: reason != ""},
	})
}

// RecoverStale devolve claims antigos para pending.
func (r *ScheduledRepository) RecoverStale(ctx context.Context, before time.Time) (int, error) {
	n, err := r.q.RecoverStaleScheduledPosts(ctx, pgtype.Timestamptz{Time: before, Valid: true})
	return int(n), err
}

// ListPending devolve os agendamentos pendentes com próxima execução.
func (r *ScheduledRepository) ListPending(ctx context.Context) ([]Job, error) {
	rows, err := r.q.ListPendingScheduledPosts(ctx)
	if err != nil {
		return nil, err
	}

	out := make([]Job, 0, len(rows))
	for _, row := range rows {
		out = append(out, newScheduledJob(row.ID, row.ChannelID, row.OwnerID, row.Payload, row.ScheduleType,
			row.NextRunAt, row.RepeatUntil, row.RepeatDays, row.IntervalMin,
			row.WindowStart, row.WindowEnd, row.PinMessage, row.AutoDeleteMin))
	}
	return out, nil
}

func newScheduledJob(
	id uuid.UUID, channelID, ownerID int64, payload []byte, scheduleType string,
	nextRunAt, repeatUntil pgtype.Timestamptz, repeatDays []byte, intervalMin pgtype.Int4,
	windowStart, windowEnd pgtype.Text, pin bool, autoDeleteMin int32,
) Job {
	return Job{
		ID:            id.String(),
		ChannelID:     channelID,
		OwnerID:       ownerID,
		Payload:       payload,
		ScheduleType:  scheduleType,
		NextRunAt:     nextRunAt.Time,
		RepeatUntil:   repeatUntil.Time,
		RepeatDays:    parseRepeatDays(repeatDays),
		IntervalMin:   int(intervalMin.Int32),
		WindowStart:   windowStart.String,
		WindowEnd:     windowEnd.String,
		PinMessage:    pin,
		AutoDeleteMin: int(autoDeleteMin),
	}
}

func parseRepeatDays(raw []byte) []int {
	if len(raw) == 0 {
		return nil
	}
	var days []int
	if err := json.Unmarshal(raw, &days); err != nil {
		return nil
	}
	return days
}
