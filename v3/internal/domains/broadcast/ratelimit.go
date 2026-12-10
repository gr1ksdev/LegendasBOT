package broadcast

import (
	"context"
	"sync"
	"time"
)

// RateLimiter é um token bucket simples (rate por segundo, burst máximo).
type RateLimiter struct {
	mu     sync.Mutex
	rate   float64 // tokens por segundo
	burst  float64
	tokens float64
	last   time.Time
	now    func() time.Time
}

// NewRateLimiter cria o limitador. rate<=0 desabilita (sem espera).
func NewRateLimiter(ratePerSecond, burst float64) *RateLimiter {
	if ratePerSecond <= 0 {
		return &RateLimiter{rate: 0, burst: 0, tokens: 0, now: time.Now}
	}
	if burst <= 0 {
		burst = ratePerSecond
	}
	return &RateLimiter{
		rate:   ratePerSecond,
		burst:  burst,
		tokens: burst,
		last:   time.Now(),
		now:    time.Now,
	}
}

// Wait bloqueia até haver um token disponível ou o contexto acabar.
func (l *RateLimiter) Wait(ctx context.Context) error {
	if l == nil || l.rate <= 0 {
		return nil
	}

	for {
		l.mu.Lock()
		now := l.now()
		elapsed := now.Sub(l.last).Seconds()
		l.last = now
		l.tokens += elapsed * l.rate
		if l.tokens > l.burst {
			l.tokens = l.burst
		}
		if l.tokens >= 1 {
			l.tokens--
			l.mu.Unlock()
			return nil
		}
		missing := 1 - l.tokens
		wait := time.Duration(missing / l.rate * float64(time.Second))
		l.mu.Unlock()

		if wait <= 0 {
			wait = time.Millisecond
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}
