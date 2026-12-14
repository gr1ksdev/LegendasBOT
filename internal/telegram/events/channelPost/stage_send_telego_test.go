package channelpost

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mymmrac/telego/telegoapi"
)

func floodErr(retryAfter int) error {
	return &telegoapi.Error{
		ErrorCode:   429,
		Description: "Too Many Requests",
		Parameters:  &telegoapi.ResponseParameters{RetryAfter: retryAfter},
	}
}

// Sem sleep real: waitRetry é trocado por um gravador.
func stubWait(t *testing.T) *[]time.Duration {
	t.Helper()
	waits := &[]time.Duration{}
	orig := waitRetry
	waitRetry = func(_ context.Context, d time.Duration) bool {
		*waits = append(*waits, d)
		return true
	}
	t.Cleanup(func() { waitRetry = orig })
	return waits
}

func TestProcessWithRetryRespectsRetryAfter(t *testing.T) {
	waits := stubWait(t)
	calls := 0
	err := processWithRetryTelego(context.Background(), func() error {
		calls++
		if calls == 1 {
			return floodErr(9)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("esperava sucesso na retentativa, veio %v", err)
	}
	if calls != 2 {
		t.Fatalf("esperava 2 chamadas, veio %d", calls)
	}
	if len(*waits) != 1 || (*waits)[0] != 9*time.Second {
		t.Fatalf("esperava espera de 9s (retry_after), veio %v", *waits)
	}
}

func TestProcessWithRetryNonRateLimitReturnsImmediately(t *testing.T) {
	waits := stubWait(t)
	calls := 0
	want := errors.New("chat not found")
	err := processWithRetryTelego(context.Background(), func() error {
		calls++
		return want
	})
	if !errors.Is(err, want) || calls != 1 || len(*waits) != 0 {
		t.Fatalf("err=%v calls=%d waits=%v", err, calls, *waits)
	}
}

func TestProcessWithRetryExhaustsAttempts(t *testing.T) {
	waits := stubWait(t)
	calls := 0
	err := processWithRetryTelego(context.Background(), func() error {
		calls++
		return floodErr(4)
	})
	if err == nil {
		t.Fatal("esperava erro após esgotar tentativas")
	}
	// 3 tentativas, espera só entre elas (não dorme após a última).
	if calls != 3 || len(*waits) != 2 {
		t.Fatalf("calls=%d waits=%v", calls, *waits)
	}
	for _, w := range *waits {
		if w != 4*time.Second {
			t.Fatalf("espera deveria ser o retry_after de 4s, veio %v", w)
		}
	}
}

func TestProcessWithRetryContextCancelledDuringWait(t *testing.T) {
	orig := waitRetry
	waitRetry = func(context.Context, time.Duration) bool { return false }
	t.Cleanup(func() { waitRetry = orig })

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := processWithRetryTelego(ctx, func() error { return floodErr(30) })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("esperava context.Canceled, veio %v", err)
	}
}
