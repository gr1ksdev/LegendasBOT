package subscriptions

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeStore struct {
	subs     map[int64]*Subscription
	features map[string]*Feature
	intents  map[string]*PaymentIntent
	refunds  []string
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		subs:     map[int64]*Subscription{},
		features: map[string]*Feature{"managed_premium_account": {Key: "managed_premium_account", Name: "Conta Gerenciada", Enabled: true, Price: 80}},
		intents:  map[string]*PaymentIntent{},
	}
}

func (f *fakeStore) GetSubscription(_ context.Context, userID int64) (*Subscription, error) {
	return f.subs[userID], nil
}

func (f *fakeStore) UpsertSubscription(_ context.Context, s *Subscription) (*Subscription, error) {
	cp := *s
	if prev, ok := f.subs[s.UserID]; ok {
		cp.ID = prev.ID
	}
	f.subs[s.UserID] = &cp
	return &cp, nil
}

func (f *fakeStore) CancelSubscription(_ context.Context, userID int64) (bool, error) {
	sub, ok := f.subs[userID]
	if !ok || sub.Status != StatusActive {
		return false, nil
	}
	sub.Status = StatusCanceled
	return true, nil
}

func (f *fakeStore) ExpireSubscriptions(_ context.Context, before time.Time) (int, error) {
	n := 0
	for _, sub := range f.subs {
		if sub.Status == StatusActive && !sub.ExpiresAt.IsZero() && sub.ExpiresAt.Before(before) {
			sub.Status = StatusExpired
			n++
		}
	}
	return n, nil
}

func (f *fakeStore) ListFeatures(context.Context) ([]Feature, error) {
	var out []Feature
	for _, feature := range f.features {
		out = append(out, *feature)
	}
	return out, nil
}

func (f *fakeStore) GetFeature(_ context.Context, key string) (*Feature, error) {
	return f.features[key], nil
}

func (f *fakeStore) UpdateFeature(_ context.Context, key string, enabled bool, price int) error {
	if feature, ok := f.features[key]; ok {
		feature.Enabled = enabled
		feature.Price = price
	}
	return nil
}

func (f *fakeStore) InsertPaymentIntent(_ context.Context, p *PaymentIntent) (*PaymentIntent, error) {
	cp := *p
	cp.ID = "pi-" + p.ExternalID
	f.intents[p.ExternalID] = &cp
	return &cp, nil
}

func (f *fakeStore) GetPaymentIntentByExternal(_ context.Context, externalID string) (*PaymentIntent, error) {
	return f.intents[externalID], nil
}

func (f *fakeStore) MarkPaymentIntentPaid(_ context.Context, externalID string, at time.Time) (bool, error) {
	intent, ok := f.intents[externalID]
	if !ok || intent.Status == StatusPaid {
		return false, nil
	}
	intent.Status = StatusPaid
	intent.PaidAt = at
	return true, nil
}

func (f *fakeStore) InsertRefund(_ context.Context, paymentIntentID string, _ int, _ string) error {
	f.refunds = append(f.refunds, paymentIntentID)
	return nil
}

func TestGetStatus(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore()
	svc := NewService(store)
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	svc.SetNow(func() time.Time { return now })

	status, err := svc.GetStatus(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if status.HasSubscription || len(status.Features) != 1 {
		t.Fatalf("status = %+v", status)
	}

	store.subs[2] = &Subscription{UserID: 2, Status: StatusActive, ExpiresAt: now.Add(24 * time.Hour)}
	if s, _ := svc.GetStatus(ctx, 2); !s.HasSubscription {
		t.Error("assinatura futura deveria estar ativa")
	}

	store.subs[3] = &Subscription{UserID: 3, Status: StatusActive, ExpiresAt: now.Add(-time.Hour)}
	if s, _ := svc.GetStatus(ctx, 3); s.HasSubscription {
		t.Error("assinatura vencida não deveria estar ativa")
	}
}

func TestActivateIsIdempotent(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore()
	svc := NewService(store)
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	svc.SetNow(func() time.Time { return now })

	first, err := svc.Activate(ctx, 10, "stars", "premium_sub:10:1", "premium_base", 30*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if first == nil || first.Status != StatusActive {
		t.Fatalf("first = %+v", first)
	}
	if store.intents["premium_sub:10:1"].Status != StatusPaid {
		t.Error("intent deveria estar pago")
	}

	// mesma transação de novo: não estende nem duplica
	now = now.Add(24 * time.Hour)
	second, err := svc.Activate(ctx, 10, "stars", "premium_sub:10:1", "premium_base", 30*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if !second.ExpiresAt.Equal(first.ExpiresAt) {
		t.Errorf("expiração mudou: %v -> %v", first.ExpiresAt, second.ExpiresAt)
	}
}

func TestCancel(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore()
	svc := NewService(store)

	if err := svc.Cancel(ctx, 1); !errors.Is(err, ErrNoSub) {
		t.Fatalf("esperava ErrNoSub, obteve %v", err)
	}

	store.subs[1] = &Subscription{UserID: 1, Status: StatusActive}
	if err := svc.Cancel(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if store.subs[1].Status != StatusCanceled {
		t.Errorf("status = %s", store.subs[1].Status)
	}
}

func TestExpireDue(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore()
	svc := NewService(store)
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	svc.SetNow(func() time.Time { return now })

	store.subs[1] = &Subscription{UserID: 1, Status: StatusActive, ExpiresAt: now.Add(-time.Hour)}
	store.subs[2] = &Subscription{UserID: 2, Status: StatusActive, ExpiresAt: now.Add(time.Hour)}

	n, err := svc.ExpireDue(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("expirou %d, quer 1", n)
	}
	if store.subs[1].Status != StatusExpired || store.subs[2].Status != StatusActive {
		t.Errorf("subs = %+v", store.subs)
	}
}
