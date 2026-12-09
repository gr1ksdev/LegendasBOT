package scheduling

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

// TestRedisQueue roda contra um Redis real (REDIS_TEST_URL).
func TestRedisQueue(t *testing.T) {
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
	queue := NewRedisQueue(client, "test:sched:"+time.Now().Format("150405.000000"))
	defer queue.Clear(ctx)

	now := time.Now()
	if err := queue.Add(ctx, "a", now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	_ = queue.Add(ctx, "b", now.Add(time.Hour))

	due, err := queue.Due(ctx, now, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(due) != 1 || due[0] != "a" {
		t.Fatalf("due = %v, quer [a]", due)
	}

	if err := queue.Remove(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	if size, _ := queue.Size(ctx); size != 1 {
		t.Errorf("size = %d, quer 1", size)
	}
}
