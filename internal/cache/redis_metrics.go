package cache

import (
	"context"
	"errors"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/metrics"
	"github.com/redis/go-redis/v9"
)

// metricsHook mede latência/erros de todo comando Redis por nome do
// comando (conjunto fechado do protocolo — nunca a chave, que carrega
// IDs). redis.Nil é miss legítimo, não erro.
type metricsHook struct{}

func (metricsHook) DialHook(next redis.DialHook) redis.DialHook { return next }

func recordRedis(command string, start time.Time, err error) {
	result := "ok"
	if err != nil {
		if errors.Is(err, redis.Nil) {
			result = "nil"
		} else {
			result = "error"
		}
	}
	metrics.Inc("redis_commands_total", "Comandos Redis por comando e resultado (ok/nil/error).",
		metrics.Labels{"command": command, "result": result})
	metrics.Observe("redis_command_duration_seconds", "Duracao dos comandos Redis por comando.",
		time.Since(start).Seconds(), metrics.Labels{"command": command})
}

func (metricsHook) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		start := time.Now()
		err := next(ctx, cmd)
		recordRedis(cmd.Name(), start, err)
		return err
	}
}

func (metricsHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return func(ctx context.Context, cmds []redis.Cmder) error {
		start := time.Now()
		err := next(ctx, cmds)
		for _, cmd := range cmds {
			recordRedis(cmd.Name(), start, cmd.Err())
		}
		return err
	}
}

var _ redis.Hook = metricsHook{}
