package botidentity

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/mymmrac/telego"
)

func TestCacheFetchesOnce(t *testing.T) {
	var calls atomic.Int32
	c := NewCache(func(ctx context.Context) (*telego.BotFullInfo, error) {
		calls.Add(1)
		return &telego.BotFullInfo{ID: 42, Username: "freddy"}, nil
	})

	// Concorrente de propósito: a primeira carga é serializada.
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			info, err := c.Get(context.Background())
			if err != nil {
				t.Errorf("Get: %v", err)
				return
			}
			if info.ID != 42 {
				t.Errorf("ID = %d, esperado 42", info.ID)
			}
		}()
	}
	wg.Wait()

	if _, err := c.Get(context.Background()); err != nil {
		t.Fatalf("Get pós-cache: %v", err)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("fetch chamado %d vezes, esperado 1 (segunda chamada não bate na rede)", got)
	}
}

func TestCacheDoesNotCacheError(t *testing.T) {
	var calls atomic.Int32
	c := NewCache(func(ctx context.Context) (*telego.BotFullInfo, error) {
		if calls.Add(1) == 1 {
			return nil, errors.New("rede caiu")
		}
		return &telego.BotFullInfo{ID: 7}, nil
	})

	if _, err := c.Get(context.Background()); err == nil {
		t.Fatal("primeira chamada deveria falhar")
	}
	info, err := c.Get(context.Background())
	if err != nil {
		t.Fatalf("segunda chamada deveria tentar de novo e passar: %v", err)
	}
	if info.ID != 7 {
		t.Fatalf("ID = %d, esperado 7", info.ID)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("fetch chamado %d vezes, esperado 2", got)
	}
}

func TestCacheSeedSkipsFetch(t *testing.T) {
	var calls atomic.Int32
	c := NewCache(func(ctx context.Context) (*telego.BotFullInfo, error) {
		calls.Add(1)
		return &telego.BotFullInfo{ID: 1}, nil
	})
	c.Seed(&telego.BotFullInfo{ID: 99})

	info, err := c.Get(context.Background())
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if info.ID != 99 {
		t.Fatalf("ID = %d, esperado 99 (seed)", info.ID)
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("fetch chamado %d vezes após Seed, esperado 0", got)
	}
}
