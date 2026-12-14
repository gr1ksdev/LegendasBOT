package cache

import (
	"time"

	"github.com/leirbagxis/FreddyBot/internal/metrics"
	"github.com/patrickmn/go-cache"
)

// localCache é o L1 em memória. Teto de itens (auditoria M2): sem
// teto, crescia com o total histórico de canais/usuários do uptime.
// Ao estourar, expirados saem primeiro; persistindo, entradas
// arbitrárias são despejadas (é cache: miss só custa um fetch).
const maxLocalCacheItems = 10000

type boundedLocalCache struct {
	inner *cache.Cache
}

var localCache *boundedLocalCache

func init() {
	// Default expiration of 5 minutes, cleanup every 10 minutes
	localCache = &boundedLocalCache{inner: cache.New(5*time.Minute, 10*time.Minute)}
}

func (c *boundedLocalCache) Get(key string) (interface{}, bool) {
	return c.inner.Get(key)
}

func (c *boundedLocalCache) Set(key string, value interface{}, expiration time.Duration) {
	if _, exists := c.inner.Get(key); !exists && c.inner.ItemCount() >= maxLocalCacheItems {
		c.inner.DeleteExpired()
		for c.inner.ItemCount() >= maxLocalCacheItems {
			evicted := false
			for k := range c.inner.Items() {
				c.inner.Delete(k)
				evicted = true
				break
			}
			if !evicted {
				break
			}
		}
	}
	c.inner.Set(key, value, expiration)
}

func (c *boundedLocalCache) Delete(key string) {
	c.inner.Delete(key)
}

func (c *boundedLocalCache) Items() map[string]cache.Item {
	return c.inner.Items()
}

func (s *Service) SetLocal(key string, value interface{}, expiration time.Duration) {
	localCache.Set(key, value, expiration)
}

func (s *Service) GetLocal(key string) (interface{}, bool) {
	val, found := localCache.Get(key)
	result := "miss"
	if found {
		result = "hit"
	}
	metrics.RecordCache("local", "l1", result)
	return val, found
}

func (s *Service) DeleteLocal(key string) {
	localCache.Delete(key)
}
