package broadcast

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	broadcastdb "github.com/leirbagxis/FreddyBot/v3/internal/domains/broadcast/db"
)

// Pool agrega o que o repositório precisa do banco.
type Pool interface {
	broadcastdb.DBTX
	Begin(ctx context.Context) (pgx.Tx, error)
}

// Repository persiste jobs e entregas no Postgres.
type Repository struct {
	pool Pool
	q    *broadcastdb.Queries
}

// NewRepository cria o repositório.
func NewRepository(pool Pool) *Repository {
	return &Repository{pool: pool, q: broadcastdb.New(pool)}
}

var _ Store = (*Repository)(nil)

// CreateJob grava o job e suas entregas em transação.
func (r *Repository) CreateJob(ctx context.Context, job *Job, recipients []Recipient) error {
	payload, err := json.Marshal(job.Message)
	if err != nil {
		return err
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	q := broadcastdb.New(tx)
	jobID, err := uuid.Parse(job.ID)
	if err != nil {
		return err
	}

	if err := q.InsertBroadcast(ctx, broadcastdb.InsertBroadcastParams{
		ID:       jobID,
		ActorID:  job.ActorID,
		Audience: job.Audience,
		TargetID: pgtype.Int8{Int64: job.TargetID, Valid: job.TargetID != 0},
		Payload:  payload,
		SendAt:   pgtype.Timestamptz{Time: job.SendAt, Valid: true},
		Total:    int32(len(recipients)),
	}); err != nil {
		return err
	}

	for _, rec := range recipients {
		if err := q.InsertBroadcastDelivery(ctx, broadcastdb.InsertBroadcastDeliveryParams{
			BroadcastID: jobID,
			TargetType:  rec.Type,
			TargetID:    rec.ID,
		}); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (r *Repository) GetJob(ctx context.Context, id string) (*Job, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return nil, nil
	}
	row, err := r.q.GetBroadcast(ctx, uid)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	job := jobFromRow(row)
	return &job, nil
}

func (r *Repository) ListJobs(ctx context.Context, limit, offset int) ([]Job, error) {
	rows, err := r.q.ListBroadcasts(ctx, broadcastdb.ListBroadcastsParams{Limit: int32(limit), Offset: int32(offset)})
	if err != nil {
		return nil, err
	}
	out := make([]Job, 0, len(rows))
	for _, row := range rows {
		out = append(out, jobFromRow(row))
	}
	return out, nil
}

func (r *Repository) CountJobs(ctx context.Context) (int64, error) {
	return r.q.CountBroadcasts(ctx)
}

func (r *Repository) CancelJob(ctx context.Context, id string) (bool, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return false, nil
	}
	n, err := r.q.CancelBroadcast(ctx, uid)
	return n > 0, err
}

func (r *Repository) RetryFailed(ctx context.Context, id string) (bool, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return false, nil
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	q := broadcastdb.New(tx)
	reset, err := q.ResetFailedDeliveries(ctx, uid)
	if err != nil {
		return false, err
	}
	if reset > 0 {
		if err := q.DecrementBroadcastFailed(ctx, broadcastdb.DecrementBroadcastFailedParams{ID: uid, Failed: int32(reset)}); err != nil {
			return false, err
		}
	}
	if err := q.RetryFailedBroadcast(ctx, uid); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

func (r *Repository) ListDueJobs(ctx context.Context, now time.Time, limit int) ([]Job, error) {
	rows, err := r.q.ListDueBroadcasts(ctx, broadcastdb.ListDueBroadcastsParams{
		SendAt: pgtype.Timestamptz{Time: now, Valid: true},
		Limit:  int32(limit),
	})
	if err != nil {
		return nil, err
	}
	out := make([]Job, 0, len(rows))
	for _, row := range rows {
		out = append(out, jobFromRow(row))
	}
	return out, nil
}

func (r *Repository) MarkSending(ctx context.Context, id string) (bool, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return false, nil
	}
	n, err := r.q.MarkBroadcastSending(ctx, uid)
	return n > 0, err
}

func (r *Repository) ListPendingDeliveries(ctx context.Context, jobID string, limit int) ([]Delivery, error) {
	uid, err := uuid.Parse(jobID)
	if err != nil {
		return nil, nil
	}
	rows, err := r.q.ListPendingDeliveries(ctx, broadcastdb.ListPendingDeliveriesParams{BroadcastID: uid, Limit: int32(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]Delivery, 0, len(rows))
	for _, row := range rows {
		out = append(out, deliveryFromRow(row))
	}
	return out, nil
}

func (r *Repository) ClaimDelivery(ctx context.Context, deliveryID string) (*Delivery, bool, error) {
	uid, err := uuid.Parse(deliveryID)
	if err != nil {
		return nil, false, nil
	}
	row, err := r.q.ClaimDelivery(ctx, uid)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, nil
		}
		return nil, false, err
	}
	d := deliveryFromRow(row)
	return &d, true, nil
}

func (r *Repository) MarkDeliverySent(ctx context.Context, jobID, deliveryID string) error {
	return r.finishDelivery(ctx, jobID, deliveryID, true, "")
}

func (r *Repository) MarkDeliveryFailed(ctx context.Context, jobID, deliveryID, reason string) error {
	return r.finishDelivery(ctx, jobID, deliveryID, false, reason)
}

func (r *Repository) finishDelivery(ctx context.Context, jobID, deliveryID string, sent bool, reason string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	q := broadcastdb.New(tx)
	jobUID, err := uuid.Parse(jobID)
	if err != nil {
		return err
	}
	delUID, err := uuid.Parse(deliveryID)
	if err != nil {
		return err
	}

	if sent {
		n, err := q.MarkDeliverySent(ctx, delUID)
		if err != nil {
			return err
		}
		if n == 0 {
			return tx.Commit(ctx)
		}
		if err := q.IncrementBroadcastSent(ctx, jobUID); err != nil {
			return err
		}
	} else {
		n, err := q.MarkDeliveryFailed(ctx, broadcastdb.MarkDeliveryFailedParams{ID: delUID, Error: nullText(reason)})
		if err != nil {
			return err
		}
		if n == 0 {
			return tx.Commit(ctx)
		}
		if err := q.IncrementBroadcastFailed(ctx, broadcastdb.IncrementBroadcastFailedParams{ID: jobUID, LastError: nullText(reason)}); err != nil {
			return err
		}
	}

	if _, err := q.CompleteBroadcastIfDone(ctx, jobUID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *Repository) MarkDeliveryRetry(ctx context.Context, _, deliveryID, reason string) error {
	uid, err := uuid.Parse(deliveryID)
	if err != nil {
		return err
	}
	return r.q.MarkDeliveryPending(ctx, broadcastdb.MarkDeliveryPendingParams{ID: uid, Error: nullText(reason)})
}

func (r *Repository) MarkPendingSkipped(ctx context.Context, jobID, reason string) error {
	uid, err := uuid.Parse(jobID)
	if err != nil {
		return err
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	q := broadcastdb.New(tx)
	n, err := q.MarkPendingDeliveriesSkipped(ctx, broadcastdb.MarkPendingDeliveriesSkippedParams{BroadcastID: uid, Error: nullText(reason)})
	if err != nil {
		return err
	}
	if n > 0 {
		if err := q.IncrementBroadcastSkipped(ctx, broadcastdb.IncrementBroadcastSkippedParams{ID: uid, Skipped: int32(n)}); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (r *Repository) RecoverStale(ctx context.Context, before time.Time) (int, error) {
	n, err := r.q.RecoverStaleDeliveries(ctx, pgtype.Timestamptz{Time: before, Valid: true})
	return int(n), err
}

func (r *Repository) CountRecipients(ctx context.Context, audience string, targetID int64) (int, error) {
	switch audience {
	case AudienceUsers:
		n, err := r.q.CountRecipientUsers(ctx)
		return int(n), err
	case AudienceChannels:
		n, err := r.q.CountRecipientChannels(ctx)
		return int(n), err
	case AudienceSingle:
		if targetID == 0 {
			return 0, nil
		}
		return 1, nil
	default:
		return 0, ErrInvalidAudience
	}
}

func (r *Repository) ListRecipients(ctx context.Context, audience string, targetID int64) ([]Recipient, error) {
	switch audience {
	case AudienceUsers:
		rows, err := r.q.ListRecipientUsers(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]Recipient, 0, len(rows))
		for _, row := range rows {
			out = append(out, Recipient{Type: "user", ID: row.UserID})
		}
		return out, nil
	case AudienceChannels:
		rows, err := r.q.ListRecipientChannels(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]Recipient, 0, len(rows))
		for _, row := range rows {
			out = append(out, Recipient{Type: "channel", ID: row.TargetID})
		}
		return out, nil
	case AudienceSingle:
		if targetID == 0 {
			return nil, ErrNoRecipients
		}
		typ := "user"
		if targetID < 0 {
			typ = "channel"
		}
		return []Recipient{{Type: typ, ID: targetID}}, nil
	default:
		return nil, ErrInvalidAudience
	}
}

func jobFromRow(row broadcastdb.Broadcast) Job {
	job := Job{
		ID:         row.ID.String(),
		ActorID:    row.ActorID,
		Audience:   row.Audience,
		TargetID:   row.TargetID.Int64,
		SendAt:     row.SendAt.Time,
		Status:     row.Status,
		Total:      int(row.Total),
		Sent:       int(row.Sent),
		Failed:     int(row.Failed),
		Skipped:    int(row.Skipped),
		LastError:  row.LastError.String,
		CreatedAt:  row.CreatedAt.Time,
		StartedAt:  row.StartedAt.Time,
		FinishedAt: row.FinishedAt.Time,
		UpdatedAt:  row.UpdatedAt.Time,
	}
	_ = json.Unmarshal(row.Payload, &job.Message)
	return job
}

func deliveryFromRow(row broadcastdb.BroadcastDelivery) Delivery {
	return Delivery{
		ID:          row.ID.String(),
		BroadcastID: row.BroadcastID.String(),
		TargetType:  row.TargetType,
		TargetID:    row.TargetID,
		Status:      row.Status,
		Attempts:    int(row.Attempts),
		Error:       row.Error.String,
		CreatedAt:   row.CreatedAt.Time,
		UpdatedAt:   row.UpdatedAt.Time,
	}
}

func nullText(s string) pgtype.Text {
	return pgtype.Text{String: s, Valid: s != ""}
}
