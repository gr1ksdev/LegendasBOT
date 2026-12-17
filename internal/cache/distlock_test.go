package cache

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func setupDistLockTest(t *testing.T) (*miniredis.Miniredis, *redis.Client) {
	t.Helper()
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis: %v", err)
	}
	t.Cleanup(mr.Close)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	return mr, client
}

func TestDistLockExclusionAndRelease(t *testing.T) {
	_, client := setupDistLockTest(t)
	ctx := context.Background()

	lock1, acquired, err := TryAcquireDistLockWithClient(ctx, client, "test:lock", 5*time.Second)
	if err != nil || !acquired {
		t.Fatalf("primeira aquisição: acquired=%v err=%v", acquired, err)
	}
	_, acquired, err = TryAcquireDistLockWithClient(ctx, client, "test:lock", 5*time.Second)
	if err != nil || acquired {
		t.Fatalf("segunda aquisição deveria falhar: acquired=%v err=%v", acquired, err)
	}
	if err := lock1.Release(ctx); err != nil {
		t.Fatalf("release: %v", err)
	}
	// Release é idempotente.
	if err := lock1.Release(ctx); err != nil {
		t.Fatalf("release repetido: %v", err)
	}
	lock2, acquired, err := TryAcquireDistLockWithClient(ctx, client, "test:lock", 5*time.Second)
	if err != nil || !acquired {
		t.Fatalf("aquisição após release: acquired=%v err=%v", acquired, err)
	}
	_ = lock2.Release(ctx)
}

func TestDistLockReleaseOnlyOwner(t *testing.T) {
	mr, client := setupDistLockTest(t)
	ctx := context.Background()

	lock1, acquired, err := TryAcquireDistLockWithClient(ctx, client, "test:lock", 300*time.Millisecond)
	if err != nil || !acquired {
		t.Fatalf("aquisição: acquired=%v err=%v", acquired, err)
	}
	// Para a renovação do dono antigo e deixa o TTL expirar: outra
	// instância assume. O release tardio do dono antigo não pode
	// apagar o lock novo.
	close(lock1.stopRenew)
	<-lock1.renewDone
	mr.FastForward(400 * time.Millisecond)

	lock2, acquired, err := TryAcquireDistLockWithClient(ctx, client, "test:lock", 5*time.Second)
	if err != nil || !acquired {
		t.Fatalf("aquisição após expiração: acquired=%v err=%v", acquired, err)
	}
	lock1.released.Store(false) // simula release tardio sem o guard local
	if err := distLockReleaseScript.Run(ctx, client, []string{"test:lock"}, lock1.token).Err(); err != nil {
		t.Fatalf("release script dono antigo: %v", err)
	}
	if _, acquired, _ := TryAcquireDistLockWithClient(ctx, client, "test:lock", time.Second); acquired {
		t.Fatal("lock do novo dono foi apagado pelo release do dono antigo")
	}
	_ = lock2.Release(ctx)
}

func TestDistLockRenewalKeepsAlive(t *testing.T) {
	_, client := setupDistLockTest(t)
	ctx := context.Background()

	lock, acquired, err := TryAcquireDistLockWithClient(ctx, client, "test:lock", 300*time.Millisecond)
	if err != nil || !acquired {
		t.Fatalf("aquisição: acquired=%v err=%v", acquired, err)
	}
	defer func() { _ = lock.Release(ctx) }()

	// Bem além do TTL: a renovação mantém o lock.
	time.Sleep(900 * time.Millisecond)
	if lock.Lost() {
		t.Fatal("lock perdido apesar da renovação")
	}
	if _, acquired, _ := TryAcquireDistLockWithClient(ctx, client, "test:lock", time.Second); acquired {
		t.Fatal("outra instância adquiriu lock renovado")
	}
}

func TestAcquireDistLockWaitsAndTimesOut(t *testing.T) {
	_, client := setupDistLockTest(t)
	ctx := context.Background()

	lock1, acquired, err := TryAcquireDistLockWithClient(ctx, client, "test:lock", 5*time.Second)
	if err != nil || !acquired {
		t.Fatalf("aquisição: acquired=%v err=%v", acquired, err)
	}

	// Espera curta com lock ocupado: timeout sem erro.
	start := time.Now()
	_, acquired, err = AcquireDistLockWithClient(ctx, client, "test:lock", time.Second, 200*time.Millisecond)
	if err != nil || acquired {
		t.Fatalf("espera deveria esgotar: acquired=%v err=%v", acquired, err)
	}
	if time.Since(start) < 200*time.Millisecond {
		t.Fatal("retornou antes do prazo de espera")
	}

	// Liberando durante a espera, adquire.
	go func() {
		time.Sleep(150 * time.Millisecond)
		_ = lock1.Release(ctx)
	}()
	lock2, acquired, err := AcquireDistLockWithClient(ctx, client, "test:lock", time.Second, 3*time.Second)
	if err != nil || !acquired {
		t.Fatalf("aquisição após espera: acquired=%v err=%v", acquired, err)
	}
	_ = lock2.Release(ctx)
}

func TestDistLockNilClient(t *testing.T) {
	ctx := context.Background()
	if _, _, err := TryAcquireDistLockWithClient(ctx, nil, "test:lock", time.Second); err != ErrRedisUnavailable {
		t.Fatalf("cliente nil: err=%v, want ErrRedisUnavailable", err)
	}
	if _, err := TryClaimOnceWithClient(ctx, nil, "test:claim", time.Second); err != ErrRedisUnavailable {
		t.Fatalf("claim cliente nil: err=%v, want ErrRedisUnavailable", err)
	}
}

func TestTryClaimOnce(t *testing.T) {
	mr, client := setupDistLockTest(t)
	ctx := context.Background()

	claimed, err := TryClaimOnceWithClient(ctx, client, "test:claim", time.Minute)
	if err != nil || !claimed {
		t.Fatalf("primeiro claim: claimed=%v err=%v", claimed, err)
	}
	claimed, err = TryClaimOnceWithClient(ctx, client, "test:claim", time.Minute)
	if err != nil || claimed {
		t.Fatalf("segundo claim na janela: claimed=%v err=%v", claimed, err)
	}
	mr.FastForward(2 * time.Minute)
	claimed, err = TryClaimOnceWithClient(ctx, client, "test:claim", time.Minute)
	if err != nil || !claimed {
		t.Fatalf("claim após TTL: claimed=%v err=%v", claimed, err)
	}
}

// Claim liberado pelo dono pode ser reivindicado de novo (retry do
// backup diário); token errado não libera claim alheio.
func TestClaimReleaseAllowsRetry(t *testing.T) {
	_, client := setupDistLockTest(t)
	ctx := context.Background()
	claimed, token, err := TryClaimOnceWithToken(ctx, client, "test:claim-retry", time.Minute)
	if err != nil || !claimed || token == "" {
		t.Fatalf("claim inicial: claimed=%v token=%q err=%v", claimed, token, err)
	}
	if err := ReleaseClaimWithClient(ctx, client, "test:claim-retry", "token-errado"); err != nil {
		t.Fatal(err)
	}
	if claimed, _, _ := TryClaimOnceWithToken(ctx, client, "test:claim-retry", time.Minute); claimed {
		t.Fatal("token errado liberou claim alheio")
	}
	if err := ReleaseClaimWithClient(ctx, client, "test:claim-retry", token); err != nil {
		t.Fatal(err)
	}
	if claimed, _, _ := TryClaimOnceWithToken(ctx, client, "test:claim-retry", time.Minute); !claimed {
		t.Fatal("claim liberado deveria poder ser reivindicado de novo")
	}
}
