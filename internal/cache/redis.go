package cache

import (
	"context"
	"sync"
	"time"

	"github.com/leirbagxis/FreddyBot/pkg/config"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/redis/go-redis/v9"
)

var (
	redisClient *redis.Client
	redisMu     sync.Mutex
	// redisLastFailure é o cache negativo da conexão: com o Redis fora,
	// cada GetRedisClient tentava conectar de novo (ping de até 5s sob o
	// mutex), travando quem chama em loop (workers de fila, locks). Com
	// o cache, a tentativa se repete no máximo a cada redisRetryInterval
	// e os chamadores degradam (fallback/fail-open) sem esperar.
	redisLastFailure time.Time
)

const redisRetryInterval = 2 * time.Second

func GetRedisClient() *redis.Client {
	redisMu.Lock()
	defer redisMu.Unlock()

	if redisClient != nil {
		return redisClient
	}
	if !redisLastFailure.IsZero() && time.Since(redisLastFailure) < redisRetryInterval {
		return nil
	}

	opt, err := redis.ParseURL(config.RedisAddr)
	if err != nil {
		logger.Error("REDIS", "URL do Redis inválida (%s): %v", config.RedisAddr, err)
		redisLastFailure = time.Now()
		return nil
	}
	opt.PoolSize = 10
	opt.MinIdleConns = 5
	opt.MaxRetries = 5
	opt.DialTimeout = 5 * time.Second
	opt.ReadTimeout = 5 * time.Second
	opt.WriteTimeout = 3 * time.Second

	client := redis.NewClient(opt)
	client.AddHook(metricsHook{})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := client.Ping(ctx).Err(); err != nil {
		logger.Error("REDIS", "Falha ao conectar no Redis (%s): %v", config.RedisAddr, err)
		_ = client.Close()
		redisLastFailure = time.Now()
		return nil
	}

	redisClient = client
	redisLastFailure = time.Time{}
	logger.Bot("✅ Redis conectado com sucesso")
	return redisClient
}

// PeekRedisClient devolve o cliente já conectado, sem tentar conectar.
// Para o scrape de /metrics: observar não pode disparar dial nem
// envenenar o cache negativo de conexão.
func PeekRedisClient() *redis.Client {
	redisMu.Lock()
	defer redisMu.Unlock()
	return redisClient
}

func CloseRedis() error {
	redisMu.Lock()
	defer redisMu.Unlock()

	redisLastFailure = time.Time{}
	if redisClient != nil {
		err := redisClient.Close()
		redisClient = nil
		return err
	}
	return nil
}

func HealthCheck(ctx context.Context) error {
	client := GetRedisClient()
	if client == nil {
		return redis.Nil
	}
	return client.Ping(ctx).Err()
}
