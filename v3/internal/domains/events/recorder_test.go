package events

import (
	"context"
	"errors"
	"sync"
	"testing"

	"go.uber.org/zap"
)

type fakeStore struct {
	mu     sync.Mutex
	events []Event
	err    error
}

func (f *fakeStore) Record(_ context.Context, e Event) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, e)
	return f.err
}

func TestRecorderDrainsOnClose(t *testing.T) {
	store := &fakeStore{}
	r := NewRecorder(store, zap.NewNop(), 16)

	for i := 0; i < 10; i++ {
		r.Record(context.Background(), Event{ChannelID: int64(i), Type: "post_processed"})
	}
	r.Close()

	if len(store.events) != 10 {
		t.Fatalf("eventos gravados = %d, quer 10", len(store.events))
	}
}

func TestRecorderSurvivesStoreError(t *testing.T) {
	store := &fakeStore{err: errors.New("db fora")}
	r := NewRecorder(store, zap.NewNop(), 4)

	r.Record(context.Background(), Event{ChannelID: 1})
	r.Close()

	if len(store.events) != 1 {
		t.Fatalf("eventos processados = %d, quer 1", len(store.events))
	}
}
