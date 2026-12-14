// Package botidentity cacheia o resultado de Bot.GetMe.
//
// A identidade do bot (ID/username) é imutável para um dado token:
// chamar GetMe a cada post/handler é uma ida de rede ao Telegram sem
// nenhum ganho. O cache carrega uma única vez (primeiro uso ou Seed no
// startup) e só tenta de novo se a primeira carga falhar — erro não é
// cacheado. Troca de token exige restart do processo, como o resto da
// config, então não há invalidação/TTL de propósito.
package botidentity

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/mymmrac/telego"
)

// FetchFunc busca a identidade do bot (em produção: bot.GetMe).
// Injetável para teste sem rede.
type FetchFunc func(ctx context.Context) (*telego.BotFullInfo, error)

// Cache é um cache de identidade de um único bot, seguro para uso
// concorrente. A primeira carga é serializada pelo mutex: N chamadores
// simultâneos no primeiro uso geram uma única chamada de rede.
type Cache struct {
	mu    sync.Mutex
	fetch FetchFunc
	info  *telego.BotFullInfo
}

func NewCache(fetch FetchFunc) *Cache {
	return &Cache{fetch: fetch}
}

// Get devolve a identidade cacheada, buscando na primeira vez.
// A busca usa contexto desacoplado com timeout próprio: o cancelamento
// do primeiro chamador não pode envenenar a carga para todos os outros.
func (c *Cache) Get(ctx context.Context) (*telego.BotFullInfo, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.info != nil {
		return c.info, nil
	}
	if c.fetch == nil {
		return nil, errors.New("botidentity: fetch não configurado")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	info, err := c.fetch(fetchCtx)
	if err != nil {
		return nil, err // erro não cacheia: próximo chamador tenta de novo
	}
	if info == nil {
		return nil, errors.New("botidentity: GetMe retornou nil sem erro")
	}
	c.info = info
	return info, nil
}

// Seed pré-carrega a identidade (ex.: o GetMe que o startup já faz),
// eliminando até a primeira chamada de rede no caminho quente.
func (c *Cache) Seed(info *telego.BotFullInfo) {
	if info == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.info == nil {
		c.info = info
	}
}

// Cache global do processo, chaveado pelo ponteiro do bot: se um dia
// houver outro *telego.Bot (outro token), o cache é refeito em vez de
// devolver a identidade do bot anterior.
var (
	globalMu    sync.Mutex
	globalBot   *telego.Bot
	globalCache *Cache
)

func cacheFor(b *telego.Bot) *Cache {
	globalMu.Lock()
	defer globalMu.Unlock()
	if globalCache == nil || globalBot != b {
		globalBot = b
		globalCache = NewCache(b.GetMe)
	}
	return globalCache
}

// Get devolve a identidade do bot, do cache após a primeira carga.
func Get(ctx context.Context, b *telego.Bot) (*telego.BotFullInfo, error) {
	if b == nil {
		return nil, errors.New("botidentity: bot nil")
	}
	return cacheFor(b).Get(ctx)
}

// Seed registra a identidade já conhecida deste bot (startup).
func Seed(b *telego.Bot, info *telego.BotFullInfo) {
	if b == nil || info == nil {
		return
	}
	cacheFor(b).Seed(info)
}
