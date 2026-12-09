package events

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	eventsdb "github.com/leirbagxis/FreddyBot/v3/internal/domains/events/db"
)

// Repository implementa Store sobre as queries sqlc.
type Repository struct {
	q *eventsdb.Queries
}

// New cria o repositório.
func New(dbtx eventsdb.DBTX) *Repository {
	return &Repository{q: eventsdb.New(dbtx)}
}

var _ Store = (*Repository)(nil)

// Record grava um evento no histórico do canal.
func (r *Repository) Record(ctx context.Context, e Event) error {
	meta := "{}"
	if len(e.Metadata) > 0 {
		raw, err := json.Marshal(e.Metadata)
		if err != nil {
			return err
		}
		meta = string(raw)
	}

	return r.q.InsertChannelEvent(ctx, eventsdb.InsertChannelEventParams{
		ChannelID:         e.ChannelID,
		ChannelTitle:      pgtype.Text{String: e.ChannelTitle, Valid: e.ChannelTitle != ""},
		OwnerID:           pgtype.Int8{Int64: e.OwnerID, Valid: e.OwnerID != 0},
		ActorID:           pgtype.Int8{Int64: e.ActorID, Valid: e.ActorID != 0},
		Source:            e.Source,
		EventType:         e.Type,
		Status:            e.Status,
		MessageType:       pgtype.Text{String: e.MessageType, Valid: e.MessageType != ""},
		TelegramMessageID: pgtype.Int4{Int32: int32(e.TelegramMessageID), Valid: e.TelegramMessageID != 0},
		ErrorMessage:      pgtype.Text{String: e.Error, Valid: e.Error != ""},
		Metadata:          []byte(meta),
	})
}

// PurgeOlderThan apaga eventos anteriores ao corte (retenção).
func (r *Repository) PurgeOlderThan(ctx context.Context, cutoff time.Time) error {
	return r.q.DeleteChannelEventsOlderThan(ctx, pgtype.Timestamptz{Time: cutoff, Valid: true})
}
