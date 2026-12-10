package mtproto

import (
	"context"
	"testing"

	"go.uber.org/zap"

	"github.com/leirbagxis/FreddyBot/v3/internal/domains/accounts"
)

type memoryStateStore struct {
	data map[int64]*AuthState
}

func newMemoryStateStore() *memoryStateStore {
	return &memoryStateStore{data: map[int64]*AuthState{}}
}

func (m *memoryStateStore) Save(_ context.Context, state *AuthState) error {
	m.data[state.UserID] = state
	return nil
}

func (m *memoryStateStore) Load(_ context.Context, userID int64) (*AuthState, error) {
	state, ok := m.data[userID]
	if !ok {
		return nil, ErrStateNotFound
	}
	return state, nil
}

func (m *memoryStateStore) Delete(_ context.Context, userID int64) error {
	delete(m.data, userID)
	return nil
}

type fakeSaver struct{ saved []byte }

func (f *fakeSaver) SaveSession(_ context.Context, acc accounts.ConnectedAccount, session []byte) (*accounts.ConnectedAccount, error) {
	f.saved = session
	return &acc, nil
}

func newTestService(store StateStore) *Service {
	return NewService(store, 123, "hash", &fakeSaver{}, zap.NewNop())
}

func TestGetStatus(t *testing.T) {
	ctx := context.Background()
	store := newMemoryStateStore()
	svc := newTestService(store)

	if st, _ := svc.GetStatus(ctx, 1); st.Step != StepPhone {
		t.Errorf("sem estado: step = %s, quer phone", st.Step)
	}

	_ = store.Save(ctx, &AuthState{UserID: 1})
	if st, _ := svc.GetStatus(ctx, 1); st.Step != StepCode {
		t.Errorf("com estado: step = %s, quer code", st.Step)
	}

	_ = store.Save(ctx, &AuthState{UserID: 1, HasPassword: true})
	if st, _ := svc.GetStatus(ctx, 1); st.Step != StepPassword || !st.HasPassword {
		t.Errorf("2FA: step = %s hasPassword = %v", st.Step, st.HasPassword)
	}
}

func TestNotConfigured(t *testing.T) {
	svc := NewService(newMemoryStateStore(), 0, "", &fakeSaver{}, zap.NewNop())
	if svc.Configured() {
		t.Fatal("não deveria estar configurado")
	}

	st, err := svc.SendCode(context.Background(), 1, "+5511999999999")
	if err != nil || st.Step != StepError {
		t.Fatalf("status = %+v, err = %v", st, err)
	}
}

func TestSendCodeInvalidPhone(t *testing.T) {
	svc := newTestService(newMemoryStateStore())
	st, err := svc.SendCode(context.Background(), 1, "123")
	if err != nil || st.Step != StepError {
		t.Fatalf("status = %+v, err = %v", st, err)
	}
}

func TestVerifyWithoutState(t *testing.T) {
	ctx := context.Background()
	svc := newTestService(newMemoryStateStore())

	if st, _ := svc.VerifyCode(ctx, 1, "12345"); st.Step != StepError {
		t.Errorf("VerifyCode sem estado: %+v", st)
	}
	if st, _ := svc.VerifyPassword(ctx, 1, "senha"); st.Step != StepError {
		t.Errorf("VerifyPassword sem estado: %+v", st)
	}
}

func TestNormalizePhone(t *testing.T) {
	cases := map[string]string{
		"+55 (11) 99999-9999": "+5511999999999",
		"5511999999999":       "5511999999999",
		"abc":                 "",
	}
	for in, want := range cases {
		if got := normalizePhone(in); got != want {
			t.Errorf("normalizePhone(%q) = %q, quer %q", in, got, want)
		}
	}
}
