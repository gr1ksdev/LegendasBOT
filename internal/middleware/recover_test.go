package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
)

// B7: panic em handler vira erro recuperado; o dispatcher segue vivo
// para o próximo update.
func TestRecoverMiddlewareTelego(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":1,"date":1,"chat":{"id":1,"type":"private"}}}`))
	}))
	defer srv.Close()

	bot, err := telego.NewBot("123456789:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		telego.WithAPIServer(srv.URL), telego.WithDiscardLogger())
	if err != nil {
		t.Fatalf("bot: %v", err)
	}

	updates := make(chan telego.Update, 4)
	bh, err := telegohandler.NewBotHandler(bot, updates)
	if err != nil {
		t.Fatalf("bot handler: %v", err)
	}
	bh.Use(RecoverMiddlewareTelego())

	handled := make(chan string, 4)
	bh.Handle(func(ctx *telegohandler.Context, update telego.Update) error {
		if strings.Contains(update.Message.Text, "boom") {
			panic("explodiu")
		}
		handled <- update.Message.Text
		return nil
	})

	go func() { _ = bh.Start() }()
	defer func() { _ = bh.Stop() }()

	msg := func(text string) telego.Update {
		return telego.Update{Message: &telego.Message{
			From: &telego.User{ID: 1},
			Chat: telego.Chat{ID: 1, Type: telego.ChatTypePrivate},
			Text: text,
		}}
	}
	updates <- msg("boom")
	updates <- msg("depois do panic")

	select {
	case got := <-handled:
		if got != "depois do panic" {
			t.Fatalf("handler recebeu %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("dispatcher não processou update após panic (recover falhou)")
	}
}
