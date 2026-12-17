package cache

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"
)

// Lock distribuído no Redis (Frente D — escala horizontal).
//
// Padrão clássico SET NX com token aleatório + TTL, renovação periódica
// enquanto o dono trabalha e liberação via Lua compare-and-delete (só o
// dono libera; nunca apaga o lock de outra instância que assumiu após o
// TTL expirar).
//
// Semântica de falha é decisão do chamador:
//   - fail-open: se o Redis está fora, segue sem lock (não trava o bot;
//     em instância única o comportamento é o de antes, com lock local).
//   - fail-safe: se o Redis está fora, não executa (só onde duplicar é
//     pior que atrasar).
//
// Limitação conhecida (documentada em docs/ESCALA-HORIZONTAL.md): é um
// lock de coordenação, não fencing token. Se o processo pausar (GC,
// suspensão) por mais que o TTL e outra instância assumir, a primeira
// pode acordar e agir achando que ainda é dona. Lost() sinaliza a perda
// detectada na renovação, mas não elimina a janela.

var ErrRedisUnavailable = errors.New("redis indisponível para lock distribuído")

const distLockReleaseSrc = `
if redis.call("GET", KEYS[1]) == ARGV[1] then
  return redis.call("DEL", KEYS[1])
end
return 0`

var (
	distLockReleaseScript = redis.NewScript(distLockReleaseSrc)
	distLockRenewScript   = redis.NewScript(`
if redis.call("GET", KEYS[1]) == ARGV[1] then
  return redis.call("PEXPIRE", KEYS[1], ARGV[2])
end
return 0`)
)

// DistLock é um lock distribuído adquirido. Release é idempotente.
type DistLock struct {
	client *redis.Client
	key    string
	token  string
	ttl    time.Duration

	stopRenew chan struct{}
	renewDone chan struct{}
	released  atomic.Bool
	lost      atomic.Bool
}

func newDistLockToken() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// TryAcquireDistLock tenta adquirir o lock sem esperar. Retorna
// (lock, true, nil) se adquiriu, (nil, false, nil) se outra instância é
// dona, e erro se o Redis está indisponível/falhou (chamador decide
// fail-open ou fail-safe).
func TryAcquireDistLock(ctx context.Context, key string, ttl time.Duration) (*DistLock, bool, error) {
	return TryAcquireDistLockWithClient(ctx, GetRedisClient(), key, ttl)
}

// TryAcquireDistLockWithClient é TryAcquireDistLock com cliente injetado
// (testes com miniredis).
func TryAcquireDistLockWithClient(ctx context.Context, client *redis.Client, key string, ttl time.Duration) (*DistLock, bool, error) {
	if client == nil {
		return nil, false, ErrRedisUnavailable
	}
	if ttl <= 0 {
		ttl = 30 * time.Second
	}
	token, err := newDistLockToken()
	if err != nil {
		return nil, false, err
	}
	ok, err := client.SetNX(ctx, key, token, ttl).Result()
	if err != nil {
		return nil, false, err
	}
	if !ok {
		return nil, false, nil
	}
	lock := &DistLock{
		client:    client,
		key:       key,
		token:     token,
		ttl:       ttl,
		stopRenew: make(chan struct{}),
		renewDone: make(chan struct{}),
	}
	go lock.renewLoop()
	return lock, true, nil
}

// AcquireDistLock espera até maxWait pelo lock, tentando periodicamente.
// Retorna (nil, false, nil) se o prazo esgotar com outra instância dona.
func AcquireDistLock(ctx context.Context, key string, ttl, maxWait time.Duration) (*DistLock, bool, error) {
	return AcquireDistLockWithClient(ctx, GetRedisClient(), key, ttl, maxWait)
}

// AcquireDistLockWithClient é AcquireDistLock com cliente injetado.
func AcquireDistLockWithClient(ctx context.Context, client *redis.Client, key string, ttl, maxWait time.Duration) (*DistLock, bool, error) {
	deadline := time.Now().Add(maxWait)
	for {
		lock, acquired, err := TryAcquireDistLockWithClient(ctx, client, key, ttl)
		if err != nil || acquired {
			return lock, acquired, err
		}
		if !time.Now().Before(deadline) {
			return nil, false, nil
		}
		timer := time.NewTimer(75 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, false, ctx.Err()
		case <-timer.C:
		}
	}
}

// TryClaimOnce faz um claim atômico SET NX com TTL, sem renovação nem
// liberação: a primeira instância a reivindicar "ganha" a janela e as
// demais pulam até o TTL expirar. Serve para jobs periódicos idempotentes
// (ex.: limpeza horária) em que só uma instância deve disparar por janela.
func TryClaimOnce(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	return TryClaimOnceWithClient(ctx, GetRedisClient(), key, ttl)
}

// TryClaimOnceWithClient é TryClaimOnce com cliente injetado.
func TryClaimOnceWithClient(ctx context.Context, client *redis.Client, key string, ttl time.Duration) (bool, error) {
	claimed, _, err := TryClaimOnceWithToken(ctx, client, key, ttl)
	return claimed, err
}

// TryClaimOnceWithToken é o claim com o token devolvido, para o
// dono poder liberar a janela se o trabalho falhar (ReleaseClaim):
// sem isso, uma falha transitória queimava o claim até o TTL e
// ninguém tentava de novo na janela (backup diário).
func TryClaimOnceWithToken(ctx context.Context, client *redis.Client, key string, ttl time.Duration) (bool, string, error) {
	if client == nil {
		return false, "", ErrRedisUnavailable
	}
	token, err := newDistLockToken()
	if err != nil {
		return false, "", err
	}
	claimed, err := client.SetNX(ctx, key, token, ttl).Result()
	if err != nil || !claimed {
		return claimed, "", err
	}
	return true, token, nil
}

// ReleaseClaim libera um claim adquirido com TryClaimOnceWithToken,
// só se ainda formos o dono (compare-and-delete, mesmo script do
// DistLock). Token vazio = nada a liberar.
func ReleaseClaim(ctx context.Context, key, token string) error {
	return ReleaseClaimWithClient(ctx, GetRedisClient(), key, token)
}

// ReleaseClaimWithClient é ReleaseClaim com cliente injetado.
func ReleaseClaimWithClient(ctx context.Context, client *redis.Client, key, token string) error {
	if client == nil {
		return ErrRedisUnavailable
	}
	if token == "" {
		return nil
	}
	return distLockReleaseScript.Run(ctx, client, []string{key}, token).Err()
}

func (l *DistLock) renewLoop() {
	defer close(l.renewDone)
	interval := l.ttl / 3
	if interval < 10*time.Millisecond {
		interval = 10 * time.Millisecond
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-l.stopRenew:
			return
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			res, err := distLockRenewScript.Run(ctx, l.client, []string{l.key}, l.token, l.ttl.Milliseconds()).Int64()
			cancel()
			if err == nil && res == 0 {
				// Outra instância assumiu (TTL expirou antes da renovação).
				l.lost.Store(true)
				return
			}
			// Erro de rede na renovação: tenta de novo no próximo tick;
			// se o Redis voltar antes do TTL, o lock se mantém.
		}
	}
}

// Lost indica que a renovação detectou que o lock não é mais nosso.
func (l *DistLock) Lost() bool {
	return l.lost.Load()
}

// Release para a renovação e libera o lock se ainda formos o dono.
// Idempotente; erro de rede na liberação é devolvido mas o TTL garante a
// expiração eventual.
func (l *DistLock) Release(ctx context.Context) error {
	if !l.released.CompareAndSwap(false, true) {
		return nil
	}
	close(l.stopRenew)
	<-l.renewDone
	return distLockReleaseScript.Run(ctx, l.client, []string{l.key}, l.token).Err()
}

// QueueRelease enfileira a liberação do lock num pipeline do chamador,
// para ack+claim+lock saírem num único round-trip. Para a renovação
// antes de enfileirar; se o pipeline falhar, o TTL expira o lock.
// Idempotente como Release.
func (l *DistLock) QueueRelease(pipe redis.Pipeliner) {
	if !l.released.CompareAndSwap(false, true) {
		return
	}
	close(l.stopRenew)
	<-l.renewDone
	// Eval (não EVALSHA): script em pipeline não tem fallback NOSCRIPT.
	pipe.Eval(context.Background(), distLockReleaseSrc, []string{l.key}, l.token)
}
