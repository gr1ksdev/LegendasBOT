package subscriptions

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	subscriptionsdb "github.com/leirbagxis/FreddyBot/v3/internal/domains/subscriptions/db"
)

// Repository implementa Store sobre o Postgres via sqlc.
type Repository struct {
	q *subscriptionsdb.Queries
}

// NewRepository cria o repositório.
func NewRepository(dbtx subscriptionsdb.DBTX) *Repository {
	return &Repository{q: subscriptionsdb.New(dbtx)}
}

var _ Store = (*Repository)(nil)

// GetSubscription devolve nil quando não existe.
func (r *Repository) GetSubscription(ctx context.Context, userID int64) (*Subscription, error) {
	row, err := r.q.GetSubscription(ctx, userID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	sub := subscriptionFromModel(row)
	return &sub, nil
}

// UpsertSubscription cria ou atualiza a assinatura do usuário.
func (r *Repository) UpsertSubscription(ctx context.Context, s *Subscription) (*Subscription, error) {
	id, err := uuid.Parse(s.ID)
	if err != nil {
		return nil, err
	}

	row, err := r.q.UpsertSubscription(ctx, subscriptionsdb.UpsertSubscriptionParams{
		ID:        id,
		UserID:    s.UserID,
		Plan:      s.Plan,
		Status:    s.Status,
		StartedAt: timestamptz(s.StartedAt),
		ExpiresAt: timestamptz(s.ExpiresAt),
		AutoRenew: s.AutoRenew,
	})
	if err != nil {
		return nil, err
	}
	sub := subscriptionFromModel(row)
	return &sub, nil
}

// CancelSubscription marca a assinatura ativa como cancelada.
func (r *Repository) CancelSubscription(ctx context.Context, userID int64) (bool, error) {
	n, err := r.q.CancelSubscription(ctx, userID)
	return n > 0, err
}

// ExpireSubscriptions expira as assinaturas vencidas antes de `before`.
func (r *Repository) ExpireSubscriptions(ctx context.Context, before time.Time) (int, error) {
	n, err := r.q.ExpireSubscriptions(ctx, pgtype.Timestamptz{Time: before, Valid: true})
	return int(n), err
}

// ListFeatures lista as features premium.
func (r *Repository) ListFeatures(ctx context.Context) ([]Feature, error) {
	rows, err := r.q.ListPremiumFeatures(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Feature, 0, len(rows))
	for _, row := range rows {
		out = append(out, featureFromModel(row))
	}
	return out, nil
}

// GetFeature devolve nil quando não existe.
func (r *Repository) GetFeature(ctx context.Context, key string) (*Feature, error) {
	row, err := r.q.GetPremiumFeature(ctx, key)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	f := featureFromModel(row)
	return &f, nil
}

// UpdateFeature atualiza enabled/preço de uma feature.
func (r *Repository) UpdateFeature(ctx context.Context, key string, enabled bool, price int) error {
	return r.q.UpdatePremiumFeature(ctx, subscriptionsdb.UpdatePremiumFeatureParams{
		Key:     key,
		Enabled: enabled,
		Price:   int32(price),
	})
}

// InsertPaymentIntent registra a tentativa de pagamento.
func (r *Repository) InsertPaymentIntent(ctx context.Context, p *PaymentIntent) (*PaymentIntent, error) {
	row, err := r.q.InsertPaymentIntent(ctx, subscriptionsdb.InsertPaymentIntentParams{
		UserID:     p.UserID,
		Provider:   p.Provider,
		Amount:     int32(p.Amount),
		Currency:   p.Currency,
		Status:     p.Status,
		ExternalID: nullableText(p.ExternalID),
		Payload:    []byte(`{}`),
	})
	if err != nil {
		return nil, err
	}

	intent := PaymentIntent{
		ID:         row.ID.String(),
		UserID:     row.UserID,
		Provider:   row.Provider,
		Amount:     int(row.Amount),
		Currency:   row.Currency,
		Status:     row.Status,
		ExternalID: row.ExternalID.String,
		CreatedAt:  row.CreatedAt.Time,
		PaidAt:     row.PaidAt.Time,
	}
	p.ID = intent.ID
	return &intent, nil
}

// GetPaymentIntentByExternal devolve nil quando não existe.
func (r *Repository) GetPaymentIntentByExternal(ctx context.Context, externalID string) (*PaymentIntent, error) {
	row, err := r.q.GetPaymentIntentByExternal(ctx, nullableText(externalID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}

	intent := PaymentIntent{
		ID:         row.ID.String(),
		UserID:     row.UserID,
		Provider:   row.Provider,
		Amount:     int(row.Amount),
		Currency:   row.Currency,
		Status:     row.Status,
		ExternalID: row.ExternalID.String,
		CreatedAt:  row.CreatedAt.Time,
		PaidAt:     row.PaidAt.Time,
	}
	return &intent, nil
}

// MarkPaymentIntentPaid marca como pago (idempotente).
func (r *Repository) MarkPaymentIntentPaid(ctx context.Context, externalID string, at time.Time) (bool, error) {
	n, err := r.q.MarkPaymentIntentPaid(ctx, subscriptionsdb.MarkPaymentIntentPaidParams{
		ExternalID: nullableText(externalID),
		PaidAt:     pgtype.Timestamptz{Time: at, Valid: true},
	})
	return n > 0, err
}

// InsertRefund registra um reembolso.
func (r *Repository) InsertRefund(ctx context.Context, paymentIntentID string, amount int, reason string) error {
	id, err := uuid.Parse(paymentIntentID)
	if err != nil {
		return err
	}
	return r.q.InsertRefund(ctx, subscriptionsdb.InsertRefundParams{
		PaymentIntentID: id,
		Amount:          int32(amount),
		Reason:          nullableText(reason),
	})
}

func subscriptionFromModel(row subscriptionsdb.Subscription) Subscription {
	return Subscription{
		ID:        row.ID.String(),
		UserID:    row.UserID,
		Plan:      row.Plan,
		Status:    row.Status,
		StartedAt: row.StartedAt.Time,
		ExpiresAt: row.ExpiresAt.Time,
		AutoRenew: row.AutoRenew,
		CreatedAt: row.CreatedAt.Time,
		UpdatedAt: row.UpdatedAt.Time,
	}
}

func featureFromModel(row subscriptionsdb.PremiumFeature) Feature {
	return Feature{
		Key:         row.Key,
		Name:        row.Name,
		Description: row.Description.String,
		Enabled:     row.Enabled,
		Price:       int(row.Price),
	}
}

func timestamptz(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t, Valid: !t.IsZero()}
}

func nullableText(s string) pgtype.Text {
	return pgtype.Text{String: s, Valid: s != ""}
}
