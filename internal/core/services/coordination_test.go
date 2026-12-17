package services

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/glebarez/sqlite"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

// setupCoordinationTest injeta um miniredis como cliente de coordenação.
// Não usar t.Parallel (variável global).
func setupCoordinationTest(t *testing.T) *redis.Client {
	t.Helper()
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis: %v", err)
	}
	t.Cleanup(mr.Close)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })

	old := coordinationRedisClientFn
	coordinationRedisClientFn = func() *redis.Client { return client }
	t.Cleanup(func() { coordinationRedisClientFn = old })
	return client
}

func TestWithRebuildLockSerializesInstances(t *testing.T) {
	setupCoordinationTest(t)
	ctx := context.Background()

	var inFlight, maxInFlight atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = withRebuildLock(ctx, "TEST", "test:rebuild:lock", func() error {
				cur := inFlight.Add(1)
				for {
					max := maxInFlight.Load()
					if cur <= max || maxInFlight.CompareAndSwap(max, cur) {
						break
					}
				}
				time.Sleep(80 * time.Millisecond)
				inFlight.Add(-1)
				return nil
			})
		}()
	}
	wg.Wait()
	if maxInFlight.Load() != 1 {
		t.Fatalf("rebuilds simultâneos = %d, want 1", maxInFlight.Load())
	}
}

func TestWithRebuildLockFailOpenWithoutRedis(t *testing.T) {
	old := coordinationRedisClientFn
	coordinationRedisClientFn = func() *redis.Client { return nil }
	t.Cleanup(func() { coordinationRedisClientFn = old })

	ran := false
	err := withRebuildLock(context.Background(), "TEST", "test:rebuild:lock", func() error {
		ran = true
		return nil
	})
	if err != nil || !ran {
		t.Fatalf("fail-open deveria executar: ran=%v err=%v", ran, err)
	}
}

func TestBackupDistributedLockExcludesOtherInstance(t *testing.T) {
	client := setupCoordinationTest(t)
	ctx := context.Background()

	// Outra instância já está fazendo backup (segura o lock).
	release, acquired, err := acquireBackupLockWithClient(ctx, client)
	if err != nil || !acquired {
		t.Fatalf("lock inicial: acquired=%v err=%v", acquired, err)
	}

	svc := NewBackupServiceWithCustom(
		BackupConfig{DatabaseURL: "postgres://user:pass@localhost:5432/mydb", BackupTimeout: time.Minute},
		&mockDBDumper{},
		&mockObjectStorage{},
	)
	svc.lockFn = acquireBackupLock

	if _, err := svc.PerformBackup(ctx); !errors.Is(err, ErrBackupInProgress) {
		t.Fatalf("backup com lock ocupado: err=%v, want ErrBackupInProgress", err)
	}

	release()
	result, err := svc.PerformBackup(ctx)
	if err != nil || result == nil {
		t.Fatalf("backup após liberar lock: result=%v err=%v", result, err)
	}
	// Lock liberado ao fim: outra instância consegue adquirir.
	release2, acquired, err := acquireBackupLockWithClient(ctx, client)
	if err != nil || !acquired {
		t.Fatalf("lock não liberado após backup: acquired=%v err=%v", acquired, err)
	}
	release2()
}

func TestBackupFailOpenWithoutRedis(t *testing.T) {
	old := coordinationRedisClientFn
	coordinationRedisClientFn = func() *redis.Client { return nil }
	t.Cleanup(func() { coordinationRedisClientFn = old })

	svc := NewBackupServiceWithCustom(
		BackupConfig{DatabaseURL: "postgres://user:pass@localhost:5432/mydb", BackupTimeout: time.Minute},
		&mockDBDumper{},
		&mockObjectStorage{},
	)
	svc.lockFn = acquireBackupLock

	result, err := svc.PerformBackup(context.Background())
	if err != nil || result == nil {
		t.Fatalf("backup sem Redis deveria seguir (fail-open): result=%v err=%v", result, err)
	}
}

func TestChannelEventsCleanupClaimOncePerWindow(t *testing.T) {
	setupCoordinationTest(t)
	ctx := context.Background()

	claimed, err := claimChannelEventsCleanup(ctx)
	if err != nil || !claimed {
		t.Fatalf("primeiro claim: claimed=%v err=%v", claimed, err)
	}
	claimed, err = claimChannelEventsCleanup(ctx)
	if err != nil || claimed {
		t.Fatalf("segundo claim na janela: claimed=%v err=%v", claimed, err)
	}
}

func TestAutoDeleteClaimSingleAndRecoverStale(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:autodel-claim-%d?mode=memory&cache=shared", time.Now().UnixNano())), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&models.AutoDeletePost{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	repo := repositories.NewAutoDeleteRepository(db)
	ctx := context.Background()

	item := &models.AutoDeletePost{ChannelID: -5001, MessageID: 9, DeleteAt: time.Now(), Status: "pending"}
	if err := repo.Create(ctx, item); err != nil {
		t.Fatalf("create: %v", err)
	}

	// Duas instâncias disputando: só uma reivindica.
	var wins atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if claimed, err := repo.ClaimSingle(ctx, item.ID, time.Now()); err == nil && claimed {
				wins.Add(1)
			}
		}()
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatalf("claims vencedores = %d, want 1", wins.Load())
	}

	// Claim preso (dono morreu): recuperação devolve a pending e um
	// novo claim volta a ser possível.
	if err := repo.RecoverStaleClaims(ctx, time.Now().Add(time.Minute)); err != nil {
		t.Fatalf("recover stale: %v", err)
	}
	got, err := repo.GetByID(ctx, item.ID)
	if err != nil || got.Status != "pending" {
		t.Fatalf("após recover: status=%v err=%v", got, err)
	}
	claimed, err := repo.ClaimSingle(ctx, item.ID, time.Now())
	if err != nil || !claimed {
		t.Fatalf("claim após recover: claimed=%v err=%v", claimed, err)
	}
	// MarkDeleted aceita a partir de processing.
	if _, err := repo.MarkDeleted(ctx, item.ID, time.Now()); err != nil {
		t.Fatalf("mark deleted: %v", err)
	}
	got, _ = repo.GetByID(ctx, item.ID)
	if got.Status != "deleted" {
		t.Fatalf("status final = %s, want deleted", got.Status)
	}
}
