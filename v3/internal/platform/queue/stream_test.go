package queue

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

// testClient usa um Redis real. Sem REDIS_TEST_URL o teste é pulado (CI
// hermético); com ele, roda contra um container.
func testClient(t *testing.T) *redis.Client {
	t.Helper()
	url := os.Getenv("REDIS_TEST_URL")
	if url == "" {
		t.Skip("REDIS_TEST_URL não definido")
	}
	opts, err := redis.ParseURL(url)
	if err != nil {
		t.Fatal(err)
	}
	client := redis.NewClient(opts)
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func TestStreamPublishConsume(t *testing.T) {
	client := testClient(t)
	ctx := context.Background()
	key := "test:stream:" + time.Now().Format("150405.000000")

	s := NewStream(client, key, "workers", "w1", 0)
	t.Cleanup(func() { client.Del(context.Background(), key) })

	if err := s.EnsureGroup(ctx); err != nil {
		t.Fatal(err)
	}
	// idempotente
	if err := s.EnsureGroup(ctx); err != nil {
		t.Fatal(err)
	}

	for _, payload := range []string{"a", "b", "c"} {
		if _, err := s.Publish(ctx, []byte(payload)); err != nil {
			t.Fatal(err)
		}
	}

	var got []string
	n, err := s.Consume(ctx, 10, time.Second, func(_ string, payload []byte) error {
		got = append(got, string(payload))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n != 3 || len(got) != 3 || got[0] != "a" || got[2] != "c" {
		t.Fatalf("n=%d got=%v", n, got)
	}

	pending, err := s.Pending(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if pending != 0 {
		t.Fatalf("pending = %d, quer 0 após ack", pending)
	}
}

func TestStreamFailureKeepsPendingAndClaim(t *testing.T) {
	client := testClient(t)
	ctx := context.Background()
	key := "test:pending:" + time.Now().Format("150405.000000")

	s := NewStream(client, key, "workers", "w1", 0)
	t.Cleanup(func() { client.Del(context.Background(), key) })
	if err := s.EnsureGroup(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Publish(ctx, []byte("job")); err != nil {
		t.Fatal(err)
	}

	failErr := errors.New("falhou")
	if _, err := s.Consume(ctx, 1, time.Second, func(string, []byte) error { return failErr }); !errors.Is(err, failErr) {
		t.Fatalf("esperava erro do handler, obteve %v", err)
	}

	pending, err := s.Pending(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if pending != 1 {
		t.Fatalf("pending = %d, quer 1", pending)
	}

	var claimed string
	n, err := s.ClaimPending(ctx, 0, 10, func(_ string, payload []byte) error {
		claimed = string(payload)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 || claimed != "job" {
		t.Fatalf("n=%d claimed=%q", n, claimed)
	}
}

func TestIdempotency(t *testing.T) {
	client := testClient(t)
	ctx := context.Background()
	idem := NewIdempotency(client, "test:idem:", time.Minute)
	t.Cleanup(func() { client.Del(context.Background(), "test:idem:upd:1") })

	first, err := idem.Acquire(ctx, "upd:1")
	if err != nil || !first {
		t.Fatalf("primeira vez: %v %v", first, err)
	}
	again, err := idem.Acquire(ctx, "upd:1")
	if err != nil || again {
		t.Fatalf("segunda vez deveria ser false: %v %v", again, err)
	}

	if err := idem.Release(ctx, "upd:1"); err != nil {
		t.Fatal(err)
	}
	afterRelease, err := idem.Acquire(ctx, "upd:1")
	if err != nil || !afterRelease {
		t.Fatalf("após release deveria permitir: %v %v", afterRelease, err)
	}
}
