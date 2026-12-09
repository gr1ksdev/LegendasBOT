package telegram

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

// TestSessions roda contra um Redis real (REDIS_TEST_URL).
func TestSessions(t *testing.T) {
	url := os.Getenv("REDIS_TEST_URL")
	if url == "" {
		t.Skip("REDIS_TEST_URL não definido")
	}
	opts, err := redis.ParseURL(url)
	if err != nil {
		t.Fatal(err)
	}
	client := redis.NewClient(opts)
	defer client.Close()

	ctx := context.Background()
	s := NewSessions(client, time.Minute)
	const userID = int64(9876543210)
	const channelID = int64(-100777)
	defer client.Del(ctx, addKey(channelID), selectedKey(userID), transferKey(userID))

	// pending add: uso único
	if err := s.SetPendingAdd(ctx, channelID, PendingAdd{ChannelID: channelID, OwnerID: userID, Title: "Teste"}); err != nil {
		t.Fatal(err)
	}
	if p, ok := s.TakePendingAdd(ctx, channelID); !ok || p.OwnerID != userID {
		t.Fatalf("pending = %+v, %v", p, ok)
	}
	if _, ok := s.TakePendingAdd(ctx, channelID); ok {
		t.Error("pending deveria ser de uso único")
	}

	// canal selecionado: persiste
	if err := s.SetSelectedChannel(ctx, userID, channelID); err != nil {
		t.Fatal(err)
	}
	if id, ok := s.GetSelectedChannel(ctx, userID); !ok || id != channelID {
		t.Fatalf("selected = %d, %v", id, ok)
	}

	// espera de transferência: uso único
	if err := s.SetAwaitingTransfer(ctx, userID, channelID); err != nil {
		t.Fatal(err)
	}
	if id, ok := s.TakeAwaitingTransfer(ctx, userID); !ok || id != channelID {
		t.Fatalf("transfer = %d, %v", id, ok)
	}
	if _, ok := s.TakeAwaitingTransfer(ctx, userID); ok {
		t.Error("transfer deveria ser de uso único")
	}
}
