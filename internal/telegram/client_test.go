package telegram

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/leirbagxis/FreddyBot/internal/metrics"
	"github.com/mymmrac/telego"
	"github.com/redis/go-redis/v9"
)

func webhookRequest(body []byte, secret string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewReader(body))
	if secret != "" {
		req.Header.Set(telego.WebhookSecretTokenHeader, secret)
	}
	return req
}

func TestWebhookHandlerRequiresSecretAndBoundsBody(t *testing.T) {
	updates := make(chan telego.Update, 1)
	handler := newWebhookHandler("expected-secret", updates, nil, 777)

	unauthorized := httptest.NewRecorder()
	handler.ServeHTTP(unauthorized, webhookRequest([]byte(`{"update_id":1}`), "wrong-secret"))
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized status = %d, want %d", unauthorized.Code, http.StatusUnauthorized)
	}

	ok := httptest.NewRecorder()
	handler.ServeHTTP(ok, webhookRequest([]byte(`{"update_id":2}`), "expected-secret"))
	if ok.Code != http.StatusOK {
		t.Fatalf("valid webhook status = %d, want %d", ok.Code, http.StatusOK)
	}
	if update := <-updates; update.UpdateID != 2 {
		t.Fatalf("queued update ID = %d, want 2", update.UpdateID)
	}

	tooLarge := httptest.NewRecorder()
	largeBody := append([]byte(`{"data":"`), bytes.Repeat([]byte("a"), int(maxWebhookBodyBytes+1))...)
	largeBody = append(largeBody, []byte(`"}`)...)
	handler.ServeHTTP(tooLarge, webhookRequest(largeBody, "expected-secret"))
	if tooLarge.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("large webhook status = %d, want %d", tooLarge.Code, http.StatusRequestEntityTooLarge)
	}
}

func TestWebhookHandlerRejectsWhenQueueIsFull(t *testing.T) {
	updates := make(chan telego.Update, 1)
	updates <- telego.Update{UpdateID: 1}
	handler := newWebhookHandler("expected-secret", updates, nil, 777)

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, webhookRequest([]byte(`{"update_id":2}`), "expected-secret"))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("queue full status = %d, want %d", response.Code, http.StatusServiceUnavailable)
	}
}

func TestWebhookDedupBlocksSecondSameUpdate(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis: %v", err)
	}
	defer mr.Close()
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer client.Close()

	updates := make(chan telego.Update, 4)
	handler := newWebhookHandler("expected-secret", updates, func() *redis.Client { return client }, 777)

	for i := 0; i < 2; i++ {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, webhookRequest([]byte(`{"update_id":55}`), "expected-secret"))
		if rec.Code != http.StatusOK {
			t.Fatalf("request %d status = %d, want 200", i, rec.Code)
		}
	}
	if len(updates) != 1 {
		t.Fatalf("updates enfileirados = %d, want 1 (segundo é retry duplicado)", len(updates))
	}
	if out := metrics.Default.Render(); !strings.Contains(out, `webhook_updates_total{result="duplicate"}`) {
		t.Errorf("métrica de duplicado não registrada:\n%s", out)
	}

	// Update diferente passa normalmente.
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, webhookRequest([]byte(`{"update_id":56}`), "expected-secret"))
	if rec.Code != http.StatusOK || len(updates) != 2 {
		t.Fatalf("update novo: status=%d fila=%d, want 200/2", rec.Code, len(updates))
	}
}

func TestWebhookDedupFailOpenWithoutRedis(t *testing.T) {
	updates := make(chan telego.Update, 4)
	// redisFn nil e redisFn retornando nil: processa normalmente (fail-open).
	for _, redisFn := range []func() *redis.Client{nil, func() *redis.Client { return nil }} {
		handler := newWebhookHandler("expected-secret", updates, redisFn, 777)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, webhookRequest([]byte(`{"update_id":77}`), "expected-secret"))
		if rec.Code != http.StatusOK {
			t.Fatalf("fail-open status = %d, want 200", rec.Code)
		}
	}
	if len(updates) != 2 {
		t.Fatalf("updates = %d, want 2 (sem dedup, os dois processam)", len(updates))
	}
}

// Chave escopada por bot: mesmo update_id de outro bot não é
// duplicado; release libera para a reentrega (polling/fila cheia).
func TestClaimUpdateEscopoBotERelease(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer mr.Close()
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer client.Close()
	fn := func() *redis.Client { return client }
	ctx := t.Context()

	dup, release := claimUpdate(ctx, fn, 111, 55)
	if dup {
		t.Fatal("primeiro claim marcado duplicado")
	}
	if dup, _ := claimUpdate(ctx, fn, 111, 55); !dup {
		t.Fatal("segundo claim do mesmo bot deveria ser duplicado")
	}
	if dup, _ := claimUpdate(ctx, fn, 222, 55); dup {
		t.Fatal("mesmo update_id de outro bot não é duplicado")
	}
	release()
	if dup, _ := claimUpdate(ctx, fn, 111, 55); dup {
		t.Fatal("release deveria liberar a reentrega")
	}
}
