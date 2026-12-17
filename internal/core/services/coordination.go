package services

import (
	"context"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/redis/go-redis/v9"
)

// Coordenação entre instâncias (Frente D3).
//
// O disparo em si já era seguro onde importa: o scheduler reivindica
// cada post com claim atômico no banco (ScheduledPostRepository.
// ClaimSingle, pending → processing) e o auto-delete ganhou o mesmo
// claim (AutoDeleteRepository.ClaimSingle). O que faltava coordenar:
//
//   - Rebuild das filas Redis no startup: duas instâncias fazendo
//     Clear+repopulate ao mesmo tempo podem deixar a fila vazia se uma
//     cair no meio. O rebuild é serializado por lock distribuído —
//     cada instância ainda reconstrói (idempotente), só não ao mesmo
//     tempo.
//   - Backup: o guard era só um atomic local; agora um lock distribuído
//     impede dois /backup simultâneos em instâncias diferentes.
//   - Limpeza horária de channel_events: claim de janela, só uma
//     instância limpa por hora.
//
// Fail-open em todos: Redis fora não trava scheduler, auto-delete,
// backup nem limpeza — volta ao comportamento de instância única, com
// os claims do banco continuando a proteger o disparo duplicado.

// coordinationRedisClientFn permite injetar cliente em testes.
var coordinationRedisClientFn = cache.GetRedisClient

const (
	schedulerRebuildLockKey  = "scheduler:rebuild:lock:v1"
	autoDeleteRebuildLockKey = "auto_delete:rebuild:lock:v1"
	backupLockKey            = "backup:lock:v1"
	essentialBackupLockKey   = "backup:essencial:lock:v1"
	channelEventsCleanupKey  = "channel_events:cleanup:claim:v1"
	retentionCleanupKey      = "retention:cleanup:claim:v1"

	rebuildLockTTL     = 2 * time.Minute
	rebuildLockMaxWait = 30 * time.Second
	backupLockTTL      = 2 * time.Minute
	// Janela um pouco menor que o período horário da limpeza.
	channelEventsCleanupTTL = 55 * time.Minute
)

// withRebuildLock serializa fn entre instâncias. Se o lock não puder ser
// adquirido (Redis fora ou espera esgotada), executa mesmo assim
// (fail-open): rebuild é idempotente e travar o startup é pior.
func withRebuildLock(ctx context.Context, name, key string, fn func() error) error {
	client := coordinationRedisClientFn()
	if client == nil {
		logger.WarnCtx(ctx, name, "Redis indisponível, rebuild sem lock distribuído (fail-open)")
		return fn()
	}
	lock, acquired, err := cache.AcquireDistLockWithClient(ctx, client, key, rebuildLockTTL, rebuildLockMaxWait)
	if err != nil {
		logger.WarnCtx(ctx, name, "Erro ao adquirir lock de rebuild (%v), seguindo sem lock (fail-open)", err)
		return fn()
	}
	if !acquired {
		logger.WarnCtx(ctx, name, "Lock de rebuild ocupado por outra instância além da espera, seguindo sem lock (fail-open)")
		return fn()
	}
	defer func() {
		releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = lock.Release(releaseCtx)
	}()
	return fn()
}

// acquireBackupLock tenta o lock distribuído do backup sem esperar.
// Retorna (release, true, nil) se adquiriu, (nil, false, nil) se outra
// instância está fazendo backup, e erro se o Redis falhou (chamador faz
// fail-open com o guard local).
func acquireBackupLock(ctx context.Context) (func(), bool, error) {
	return acquireBackupLockWithClient(ctx, coordinationRedisClientFn())
}

func acquireBackupLockWithClient(ctx context.Context, client *redis.Client) (func(), bool, error) {
	lock, acquired, err := cache.TryAcquireDistLockWithClient(ctx, client, backupLockKey, backupLockTTL)
	if err != nil || !acquired {
		return nil, acquired, err
	}
	release := func() {
		releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = lock.Release(releaseCtx)
	}
	return release, true, nil
}

// claimChannelEventsCleanup reivindica a janela de limpeza horária.
// Erro = Redis fora (chamador faz fail-open e limpa mesmo assim, a
// operação é idempotente).
func claimChannelEventsCleanup(ctx context.Context) (bool, error) {
	return cache.TryClaimOnceWithClient(ctx, coordinationRedisClientFn(), channelEventsCleanupKey, channelEventsCleanupTTL)
}

// claimRetentionCleanup reivindica a janela horária da retenção de
// histórico (mesmo padrão da limpeza de channel_events).
func claimRetentionCleanup(ctx context.Context) (bool, error) {
	return cache.TryClaimOnceWithClient(ctx, coordinationRedisClientFn(), retentionCleanupKey, channelEventsCleanupTTL)
}

// acquireEssentialBackupLock é o guard entre instâncias do pacote
// essencial (antes só um atomic local: duas instâncias montavam o
// pacote inteiro em memória ao mesmo tempo). Mesma semântica do
// backup full: Redis fora = erro e o chamador faz fail-open com o
// guard local.
func acquireEssentialBackupLock(ctx context.Context) (func(), bool, error) {
	return acquireEssentialBackupLockWithClient(ctx, coordinationRedisClientFn())
}

func acquireEssentialBackupLockWithClient(ctx context.Context, client *redis.Client) (func(), bool, error) {
	lock, acquired, err := cache.TryAcquireDistLockWithClient(ctx, client, essentialBackupLockKey, backupLockTTL)
	if err != nil || !acquired {
		return nil, acquired, err
	}
	release := func() {
		releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = lock.Release(releaseCtx)
	}
	return release, true, nil
}
