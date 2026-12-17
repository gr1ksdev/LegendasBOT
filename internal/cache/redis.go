package cache

import (
	"context"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/leirbagxis/FreddyBot/pkg/config"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/redis/go-redis/v9"
)

var (
	redisClient         *redis.Client
	redisBlockingClient *redis.Client
	redisMu             sync.Mutex
	// redisLastFailure é o cache negativo da conexão: com o Redis fora,
	// cada GetRedisClient tentava conectar de novo (ping de até 5s sob o
	// mutex), travando quem chama em loop (workers de fila, locks). Com
	// o cache, a tentativa se repete no máximo a cada redisRetryInterval
	// e os chamadores degradam (fallback/fail-open) sem esperar.
	redisLastFailure time.Time
)

const redisRetryInterval = 2 * time.Second

// Dimensionamento dos pools: 25 workers bloqueantes no total
// (20 channelPost + 5 broadcast) presos em BLMove de 1s. Com um pool
// único de 10, eles consumiam todas as conexões e o trabalho real
// (enqueue, lock, ack, cache) esperava o PoolTimeout — sintomas
// medidos: stage queue=2012ms cravado e cadência de 5s entre jobs.
// Por isso dois clientes: geral para comandos rápidos e dedicado
// (maior que os workers) só para comandos bloqueantes.
const (
	defaultRedisPoolSize         = 20
	defaultRedisBlockingPoolSize = 40
)

func redisPoolSizeFromEnv(name string, def int) int {
	if v := os.Getenv(name); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
		logger.Warn("REDIS", "%s inválido (%q), usando default %d", name, v, def)
	}
	return def
}

func newRedisClient(poolSize int, poolTimeout time.Duration) *redis.Client {
	opt, err := redis.ParseURL(config.RedisAddr)
	if err != nil {
		logger.Error("REDIS", "URL do Redis inválida (%s): %v", config.RedisAddr, err)
		return nil
	}
	opt.PoolSize = poolSize
	opt.MinIdleConns = 5
	opt.MaxRetries = 5
	opt.DialTimeout = 5 * time.Second
	opt.ReadTimeout = 5 * time.Second
	opt.WriteTimeout = 3 * time.Second
	opt.PoolTimeout = poolTimeout
	client := redis.NewClient(opt)
	client.AddHook(metricsHook{})
	return client
}

func GetRedisClient() *redis.Client {
	redisMu.Lock()
	defer redisMu.Unlock()

	if redisClient != nil {
		return redisClient
	}
	if !redisLastFailure.IsZero() && time.Since(redisLastFailure) < redisRetryInterval {
		return nil
	}

	client := newRedisClient(redisPoolSizeFromEnv("REDIS_POOL_SIZE", defaultRedisPoolSize), 2*time.Second)
	if client == nil {
		redisLastFailure = time.Now()
		return nil
	}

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

// GetRedisBlockingClient devolve o cliente dedicado a comandos
// bloqueantes (BLMove das filas), com pool próprio maior que o total
// de workers bloqueantes. Nunca use para comandos rápidos: é ele que
// isola a espera dos workers do pool geral.
func GetRedisBlockingClient() *redis.Client {
	redisMu.Lock()
	defer redisMu.Unlock()
	if redisBlockingClient != nil {
		return redisBlockingClient
	}
	// Garante que o Redis está de pé (e popula o cache negativo) sem
	// duplicar a lógica de conexão: se o geral não conecta, o
	// bloqueante também não vai.
	redisMu.Unlock()
	general := GetRedisClient()
	redisMu.Lock()
	if general == nil {
		return nil
	}
	if redisBlockingClient != nil {
		return redisBlockingClient
	}
	client := newRedisClient(redisPoolSizeFromEnv("REDIS_BLOCKING_POOL_SIZE", defaultRedisBlockingPoolSize), 5*time.Second)
	if client == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		logger.Error("REDIS", "Falha ao conectar cliente bloqueante (%s): %v", config.RedisAddr, err)
		_ = client.Close()
		return nil
	}
	redisBlockingClient = client
	return redisBlockingClient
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
	var err error
	if redisBlockingClient != nil {
		err = redisBlockingClient.Close()
		redisBlockingClient = nil
	}
	if redisClient != nil {
		if cerr := redisClient.Close(); err == nil {
			err = cerr
		}
		redisClient = nil
	}
	return err
}

// HealthCheck é o ping do /readyz: usa PeekRedisClient (não disca
// nem segura o mutex de conexão por até 5s — readyz pendurado em
// lock era o achado) e cacheia o resultado por 2s para rajada de
// probes não virar rajada de ping.
var (
	healthMu      sync.Mutex
	healthLastAt  time.Time
	healthLastErr error
)

func HealthCheck(ctx context.Context) error {
	healthMu.Lock()
	if time.Since(healthLastAt) < 2*time.Second && !healthLastAt.IsZero() {
		err := healthLastErr
		healthMu.Unlock()
		return err
	}
	healthMu.Unlock()

	client := PeekRedisClient()
	var err error
	if client == nil {
		err = redis.Nil
	} else {
		err = client.Ping(ctx).Err()
	}
	healthMu.Lock()
	healthLastAt = time.Now()
	healthLastErr = err
	healthMu.Unlock()
	return err
}
