package telegram

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
	"github.com/redis/go-redis/v9"
)

func waitCalls(t *testing.T, calls *int, want int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if *calls >= want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("calls = %d, quer >= %d", *calls, want)
}

// Polling: claim só depois do handler sem erro; falha/panic não
// queima o update e duplicado já processado é pulado.
func TestPollingDedupClaimAfterHandler(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer mr.Close()
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	fn := func() *redis.Client { return client }

	calls := 0
	fail := true
	run := func() (chan telego.Update, *telegohandler.BotHandler) {
		updates := make(chan telego.Update, 10)
		bh, err := telegohandler.NewBotHandler(&telego.Bot{}, updates, telegohandler.WithErrorHandler(func(ctx *telegohandler.Context, update telego.Update, err error) {}))
		if err != nil {
			t.Fatal(err)
		}
		bh.Use(pollingDedupMiddleware(fn, 111))
		bh.Handle(func(ctx *telegohandler.Context, update telego.Update) error {
			calls++
			if fail {
				return errors.New("handler falhou")
			}
			return nil
		})
		go func() { _ = bh.Start() }()
		return updates, bh
	}

	// Falha: sem claim, reentrega processa de novo.
	updates, bh := run()
	updates <- telego.Update{UpdateID: 5}
	waitCalls(t, &calls, 1)
	time.Sleep(50 * time.Millisecond)
	bh.Stop()
	if exists, _ := client.Exists(context.Background(), "update:seen:111:5").Result(); exists != 0 {
		t.Fatal("claim gravado apesar da falha do handler")
	}

	// Sucesso grava o claim; duplicado é pulado.
	fail = false
	updates, bh = run()
	updates <- telego.Update{UpdateID: 5}
	waitCalls(t, &calls, 2)
	updates <- telego.Update{UpdateID: 5}
	time.Sleep(150 * time.Millisecond)
	bh.Stop()
	if calls != 2 {
		t.Fatalf("calls = %d, quer 2 (duplicado pulado)", calls)
	}
	if exists, _ := client.Exists(context.Background(), "update:seen:111:5").Result(); exists != 1 {
		t.Fatal("claim não gravado após sucesso")
	}
}
