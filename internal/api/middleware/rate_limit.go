package middleware

import (
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/leirbagxis/FreddyBot/internal/api/types"
	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/redis/go-redis/v9"
)

type memoryLimiterEntry struct {
	count   int
	resetAt time.Time
}

type memoryRateLimiter struct {
	mu          sync.Mutex
	store       map[string]*memoryLimiterEntry
	lastCleanup time.Time
}

var (
	globalMemoryLimiter = &memoryRateLimiter{
		store: make(map[string]*memoryLimiterEntry),
	}
)

func (m *memoryRateLimiter) Allow(key string, limit int, window time.Duration) bool {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := time.Now()

	// Limpeza oportunística a cada 1 minuto para evitar acúmulo de chaves na memória
	if now.Sub(m.lastCleanup) > time.Minute {
		for k, v := range m.store {
			if now.After(v.resetAt) {
				delete(m.store, k)
			}
		}
		m.lastCleanup = now
	}

	entry, ok := m.store[key]
	if !ok || now.After(entry.resetAt) {
		m.store[key] = &memoryLimiterEntry{
			count:   1,
			resetAt: now.Add(window),
		}
		return true
	}

	entry.count++
	return entry.count <= limit
}

func checkMemoryRateLimit(key string, limit int, window time.Duration) bool {
	return globalMemoryLimiter.Allow(key, limit, window)
}

// rateLimitExceeded responde 429 no formato padrão da API.
func rateLimitExceeded(c *gin.Context) {
	c.AbortWithStatusJSON(http.StatusTooManyRequests, types.NewErrorResponse("Muitas requisições. Tente novamente mais tarde."))
}

// rateLimitScript incrementa e garante TTL atomicamente: a versão
// INCR + Expire separado deixava chave sem TTL para sempre quando o
// Expire falhava (usuário/IP bloqueado eternamente) e contava sem
// janela entre os dois comandos.
var rateLimitScript = redis.NewScript(`
local count = redis.call('INCR', KEYS[1])
if redis.call('PTTL', KEYS[1]) < 0 then
  redis.call('PEXPIRE', KEYS[1], ARGV[1])
end
return count
`)

// checkRateLimit conta uma requisição na chave dada. Sem Redis (ou
// com erro), cai para o limiter em memória da instância — nunca
// fail-open: Redis fora não pode desligar o limite das rotas
// sensíveis nem o global. O parâmetro strictMemoryFallback fica por
// compatibilidade de assinatura; o fallback é sempre aplicado.
func checkRateLimit(c *gin.Context, key string, limit int, window time.Duration, strictMemoryFallback bool) bool {
	client := cache.GetRedisClient()
	if client == nil {
		return checkMemoryRateLimit(key, limit, window)
	}
	count, err := rateLimitScript.Run(c.Request.Context(), client,
		[]string{key}, window.Milliseconds()).Int64()
	if err != nil {
		logger.WarnCtx(c.Request.Context(), "RATELIMIT", "⚠️ Erro no Redis — usando rate limiter em memória para %s: %v", c.FullPath(), err)
		return checkMemoryRateLimit(key, limit, window)
	}
	return count <= int64(limit)
}

// RateLimit limita a taxa de requisições por IP usando o Redis, com fallback em memória para rotas sensíveis.
func RateLimit(limit int, window time.Duration) gin.HandlerFunc {
	return RateLimitStrict(limit, window, false)
}

// RateLimitStrict permite forçar o uso do rate limiter em memória caso o Redis esteja fora.
func RateLimitStrict(limit int, window time.Duration, strictMemoryFallback bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		ip := c.ClientIP()
		key := fmt.Sprintf("rl:%s:%s", c.FullPath(), ip)
		strict := strictMemoryFallback || c.FullPath() == "/api/login"
		if !checkRateLimit(c, key, limit, window, strict) {
			rateLimitExceeded(c)
			return
		}
		c.Next()
	}
}

// RateLimitUser limita por usuário autenticado (userID injetado pelo
// JWT), além do limite por IP: trocar de IP/XFF não anula o teto de
// uma conta nas rotas sensíveis (auditoria S2). Sem userID no
// contexto (rota pública), não limita — o limite por IP cobre.
// Sempre strict: sem Redis, cai para o limiter em memória.
func RateLimitUser(limit int, window time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		raw, exists := c.Get("userID")
		if !exists {
			c.Next()
			return
		}
		userID, ok := raw.(int64)
		if !ok || userID == 0 {
			c.Next()
			return
		}
		key := "rl:user:" + c.FullPath() + ":" + strconv.FormatInt(userID, 10)
		if !checkRateLimit(c, key, limit, window, true) {
			rateLimitExceeded(c)
			return
		}
		c.Next()
	}
}
