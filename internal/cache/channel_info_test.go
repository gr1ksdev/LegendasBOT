package cache_test

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/redis/go-redis/v9"
)

func setupChatInfoTest(t *testing.T) (*miniredis.Miniredis, *cache.Service) {
	t.Helper()
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis: %v", err)
	}
	t.Cleanup(mr.Close)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	return mr, cache.NewServiceWithClient(client)
}

func TestChatInfoRoundtripWithPhoto(t *testing.T) {
	mr, svc := setupChatInfoTest(t)
	ctx := context.Background()
	const channelID = -100111222333

	want := &cache.CachedChatInfo{
		ID:               channelID,
		Title:            "Canal Teste",
		Username:         "canalteste",
		Type:             "channel",
		HasPhoto:         true,
		PhotoBigFileID:   "big-file-id",
		PhotoSmallFileID: "small-file-id",
	}
	if err := svc.SetChatInfo(ctx, want); err != nil {
		t.Fatalf("SetChatInfo: %v", err)
	}

	got, err := svc.GetChatInfo(ctx, channelID)
	if err != nil {
		t.Fatalf("GetChatInfo: %v", err)
	}
	if *got != *want {
		t.Fatalf("info divergente: got %+v want %+v", got, want)
	}

	// TTL de minutos no Redis (nem eterno, nem segundos).
	ttl := mr.TTL("channel:info:v1:-100111222333")
	if ttl <= time.Minute || ttl > 5*time.Minute {
		t.Fatalf("TTL fora do esperado (minutos): %v", ttl)
	}
}

// Cache negativo: canal sem foto fica registrado para não repetir o
// GetChat a cada abertura do dashboard.
func TestChatInfoNegativeCache(t *testing.T) {
	_, svc := setupChatInfoTest(t)
	ctx := context.Background()
	const channelID = -100444555666

	if err := svc.SetChatInfo(ctx, &cache.CachedChatInfo{ID: channelID, Title: "Sem Foto", HasPhoto: false}); err != nil {
		t.Fatalf("SetChatInfo: %v", err)
	}
	got, err := svc.GetChatInfo(ctx, channelID)
	if err != nil {
		t.Fatalf("GetChatInfo: %v", err)
	}
	if got.HasPhoto {
		t.Fatal("esperava HasPhoto=false no cache negativo")
	}
}

func TestChatInfoMissAndInvalidate(t *testing.T) {
	_, svc := setupChatInfoTest(t)
	ctx := context.Background()
	const channelID = -100777888999

	if _, err := svc.GetChatInfo(ctx, channelID); err == nil {
		t.Fatal("esperava miss para canal desconhecido")
	}
	if err := svc.SetChatInfo(ctx, &cache.CachedChatInfo{ID: channelID, HasPhoto: true, PhotoBigFileID: "x"}); err != nil {
		t.Fatalf("SetChatInfo: %v", err)
	}
	if err := svc.InvalidateChatInfo(ctx, channelID); err != nil {
		t.Fatalf("InvalidateChatInfo: %v", err)
	}
	if _, err := svc.GetChatInfo(ctx, channelID); err == nil {
		t.Fatal("esperava miss após invalidação")
	}
}

// Fail-open sem Redis: Set não quebra, Get de desconhecido é miss
// (chamador busca no Telegram), e o L1 ainda segura o que foi gravado.
func TestChatInfoFailOpenWithoutRedis(t *testing.T) {
	svc := cache.NewServiceWithClient(nil)
	ctx := context.Background()
	const channelID = -100121212121

	if _, err := svc.GetChatInfo(ctx, channelID); err == nil {
		t.Fatal("esperava miss sem Redis e sem L1")
	}
	if err := svc.SetChatInfo(ctx, &cache.CachedChatInfo{ID: channelID, Title: "L1", HasPhoto: false}); err != nil {
		t.Fatalf("SetChatInfo sem Redis não deveria falhar: %v", err)
	}
	got, err := svc.GetChatInfo(ctx, channelID)
	if err != nil || got.Title != "L1" {
		t.Fatalf("esperava hit no L1, got %+v err %v", got, err)
	}
	_ = svc.InvalidateChatInfo(ctx, channelID)
}
