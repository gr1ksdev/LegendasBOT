package subscriptions

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

// Erros de negócio.
var (
	ErrExternalID = errors.New("identificador externo do pagamento é obrigatório")
	ErrNoSub      = errors.New("assinatura não encontrada")
)

// Store persiste assinaturas, features e pagamentos.
type Store interface {
	GetSubscription(ctx context.Context, userID int64) (*Subscription, error)
	UpsertSubscription(ctx context.Context, s *Subscription) (*Subscription, error)
	CancelSubscription(ctx context.Context, userID int64) (bool, error)
	ExpireSubscriptions(ctx context.Context, before time.Time) (int, error)

	ListFeatures(ctx context.Context) ([]Feature, error)
	GetFeature(ctx context.Context, key string) (*Feature, error)
	UpdateFeature(ctx context.Context, key string, enabled bool, price int) error

	InsertPaymentIntent(ctx context.Context, p *PaymentIntent) (*PaymentIntent, error)
	GetPaymentIntentByExternal(ctx context.Context, externalID string) (*PaymentIntent, error)
	MarkPaymentIntentPaid(ctx context.Context, externalID string, at time.Time) (bool, error)
	InsertRefund(ctx context.Context, paymentIntentID string, amount int, reason string) error
}

// Service aplica as regras de assinatura.
type Service struct {
	store Store
	now   func() time.Time
}

// NewService cria o serviço.
func NewService(store Store) *Service {
	return &Service{store: store, now: time.Now}
}

// SetNow injeta o relógio (testes).
func (s *Service) SetNow(now func() time.Time) {
	if now != nil {
		s.now = now
	}
}

// GetStatus devolve a assinatura (se ativa) e as features configuradas.
func (s *Service) GetStatus(ctx context.Context, userID int64) (*Status, error) {
	sub, err := s.store.GetSubscription(ctx, userID)
	if err != nil {
		return nil, err
	}
	features, err := s.store.ListFeatures(ctx)
	if err != nil {
		return nil, err
	}

	status := &Status{Features: features}
	if sub.IsActive(s.now()) {
		status.HasSubscription = true
		status.Subscription = sub
	}
	return status, nil
}

// Activate registra o pagamento (idempotente por externalID) e ativa ou
// renova a assinatura.
func (s *Service) Activate(ctx context.Context, userID int64, provider, externalID, plan string, period time.Duration) (*Subscription, error) {
	if externalID == "" {
		return nil, ErrExternalID
	}
	if period <= 0 {
		period = 30 * 24 * time.Hour
	}

	intent, err := s.store.GetPaymentIntentByExternal(ctx, externalID)
	if err != nil {
		return nil, err
	}
	if intent != nil && intent.Status == StatusPaid {
		// já processado: não reativa nem duplica
		return s.store.GetSubscription(ctx, userID)
	}

	if intent == nil {
		if _, err := s.store.InsertPaymentIntent(ctx, &PaymentIntent{
			UserID:     userID,
			Provider:   provider,
			Currency:   "XTR",
			Status:     StatusPending,
			ExternalID: externalID,
		}); err != nil {
			return nil, err
		}
	}

	if _, err := s.store.MarkPaymentIntentPaid(ctx, externalID, s.now()); err != nil {
		return nil, err
	}

	now := s.now()
	return s.store.UpsertSubscription(ctx, &Subscription{
		ID:        uuid.NewString(),
		UserID:    userID,
		Plan:      plan,
		Status:    StatusActive,
		StartedAt: now,
		ExpiresAt: now.Add(period),
		AutoRenew: true,
	})
}

// Cancel desativa a renovação da assinatura ativa.
func (s *Service) Cancel(ctx context.Context, userID int64) error {
	ok, err := s.store.CancelSubscription(ctx, userID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNoSub
	}
	return nil
}

// ExpireDue expira assinaturas vencidas e devolve quantas mudaram.
func (s *Service) ExpireDue(ctx context.Context) (int, error) {
	return s.store.ExpireSubscriptions(ctx, s.now())
}

// SetFeature atualiza enabled/preço de uma feature (admin).
func (s *Service) SetFeature(ctx context.Context, key string, enabled bool, price int) error {
	return s.store.UpdateFeature(ctx, key, enabled, price)
}
