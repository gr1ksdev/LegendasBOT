package cache

import (
	"context"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/leirbagxis/FreddyBot/internal/metrics"
	"github.com/redis/go-redis/v9"
)

func TestRedisHookRecordsCommandAndNil(t *testing.T) {
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer mr.Close()
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer client.Close()
	client.AddHook(metricsHook{})
	ctx := context.Background()
	if err := client.Set(ctx, "k", "v", 0).Err(); err != nil {
		t.Fatal(err)
	}
	if err := client.Get(ctx, "absent").Err(); err != redis.Nil {
		t.Fatalf("esperava redis.Nil, veio %v", err)
	}
	out := metrics.Default.Render()
	for _, want := range []string{
		`redis_commands_total{command="set",result="ok"}`,
		`redis_commands_total{command="get",result="nil"}`,
		`redis_command_duration_seconds_count{command="set"}`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("saída sem %q", want)
		}
	}
	if strings.Contains(out, `command="k"`) {
		t.Error("chave Redis não pode virar label")
	}
}
