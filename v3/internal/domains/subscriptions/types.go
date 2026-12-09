// Package subscriptions gerencia assinaturas premium, features e pagamentos.
package subscriptions

import "time"

// Status possíveis de uma assinatura.
const (
	StatusActive   = "active"
	StatusCanceled = "canceled"
	StatusExpired  = "expired"
	StatusPending  = "pending"
	StatusPaid     = "paid"
)

// Subscription é a assinatura premium de um usuário.
type Subscription struct {
	ID        string
	UserID    int64
	Plan      string
	Status    string
	StartedAt time.Time
	ExpiresAt time.Time
	AutoRenew bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// IsActive indica assinatura válida em `now` (nil-safe).
func (s *Subscription) IsActive(now time.Time) bool {
	return s != nil && s.Status == StatusActive && (s.ExpiresAt.IsZero() || s.ExpiresAt.After(now))
}

// Feature é um recurso premium configurável.
type Feature struct {
	Key         string
	Name        string
	Description string
	Enabled     bool
	Price       int
}

// PaymentIntent registra uma tentativa de pagamento.
type PaymentIntent struct {
	ID         string
	UserID     int64
	Provider   string // stars | livepix
	Amount     int
	Currency   string
	Status     string
	ExternalID string
	CreatedAt  time.Time
	PaidAt     time.Time
}

// Status é a visão da assinatura para o frontend.
type Status struct {
	HasSubscription bool
	Subscription    *Subscription
	Features        []Feature
}
