package cache

import "testing"

// O pool bloqueante precisa ser maior que o total de workers presos
// em BLMove (20 channelPost + 5 broadcast), senão eles famintos o
// pool geral e o trabalho real espera o PoolTimeout.
func TestRedisPoolSizing(t *testing.T) {
	const blockingWorkers = 20 + 5
	if defaultRedisBlockingPoolSize <= blockingWorkers {
		t.Fatalf("pool bloqueante %d <= workers bloqueantes %d", defaultRedisBlockingPoolSize, blockingWorkers)
	}
	t.Setenv("REDIS_POOL_SIZE", "33")
	if got := redisPoolSizeFromEnv("REDIS_POOL_SIZE", defaultRedisPoolSize); got != 33 {
		t.Fatalf("env pool = %d, esperado 33", got)
	}
	t.Setenv("REDIS_POOL_SIZE", "abc")
	if got := redisPoolSizeFromEnv("REDIS_POOL_SIZE", defaultRedisPoolSize); got != defaultRedisPoolSize {
		t.Fatalf("env inválido = %d, esperado default %d", got, defaultRedisPoolSize)
	}
}
