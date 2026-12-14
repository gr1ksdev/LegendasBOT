package container

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/metrics"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/redis/go-redis/v9"
)

// Claim+heartbeat, rate limit global e dead-letter administrável da
// fila de broadcast (auditoria Pacote 2, itens 6-7). Mesmo desenho do
// claim do channelPost, com token de dono: heartbeat e liberação só
// tocam o claim se o token ainda for o nosso — ack atrasado de uma
// instância não apaga o claim de outra que assumiu o job.

func newBroadcastJobID() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("ts-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}

// broadcastClaimID é a chave do claim: ID do job, ou hash do payload
// para jobs legados enfileirados antes do ID existir.
func broadcastClaimID(job BroadcastJob, raw string) string {
	if job.ID != "" {
		return job.ID
	}
	sum := sha256.Sum256([]byte(raw))
	return "raw:" + hex.EncodeToString(sum[:16])
}

// waitSendSlot reserva o próximo slot do rate limit global (~30/s no
// total, somando todos os workers e o fallback).
func (q *BroadcastQueue) waitSendSlot(ctx context.Context) error {
	if q.rateLimit <= 0 {
		return nil
	}
	q.limiterMu.Lock()
	now := time.Now()
	slot := q.nextSendAt
	if slot.Before(now) {
		slot = now
	}
	q.nextSendAt = slot.Add(q.rateLimit)
	q.limiterMu.Unlock()

	if wait := time.Until(slot); wait > 0 {
		timer := time.NewTimer(wait)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		}
	}
	return nil
}

var broadcastClaimReleaseScript = redis.NewScript(`
local cur = redis.call("HGET", KEYS[1], ARGV[1])
if cur and string.sub(cur, 1, string.len(ARGV[2])) == ARGV[2] then
  return redis.call("HDEL", KEYS[1], ARGV[1])
end
return 0`)

var broadcastClaimHeartbeatScript = redis.NewScript(`
local cur = redis.call("HGET", KEYS[1], ARGV[1])
if cur == false or string.sub(cur, 1, string.len(ARGV[2])) == ARGV[2] then
  redis.call("HSET", KEYS[1], ARGV[1], ARGV[3])
  return 1
end
return 0`)

type broadcastClaim struct {
	client  *redis.Client
	claimID string
	token   string
	done    chan struct{}
}

// startClaimHeartbeat registra o claim e renova até release. Se outra
// instância já é dona (token diferente e vivo), o heartbeat não
// sobrescreve — o reaper dela continua vendo o claim dela.
func (q *BroadcastQueue) startClaimHeartbeat(ctx context.Context, client *redis.Client, claimID string) *broadcastClaim {
	token := newBroadcastJobID()
	claim := &broadcastClaim{client: client, claimID: claimID, token: token, done: make(chan struct{})}
	beat := func() {
		hctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		value := token + ":" + strconv.FormatInt(time.Now().Unix(), 10)
		if err := broadcastClaimHeartbeatScript.Run(hctx, client, []string{BroadcastClaimsKey}, claimID, token+":", value).Err(); err != nil {
			logger.WarnCtx(ctx, "APP", "Broadcast: erro no heartbeat do claim %s: %v", claimID, err)
		}
	}
	beat()
	go func() {
		interval := q.claimLease / 3
		if interval < 10*time.Millisecond {
			interval = 10 * time.Millisecond
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-claim.done:
				return
			case <-ticker.C:
				beat()
			}
		}
	}()
	return claim
}

// release para o heartbeat e apaga o claim só se ainda formos o dono.
func (cl *broadcastClaim) release(ctx context.Context) {
	close(cl.done)
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_ = broadcastClaimReleaseScript.Run(rctx, cl.client, []string{BroadcastClaimsKey}, cl.claimID, cl.token+":").Err()
}

func (q *BroadcastQueue) reaperLoop(ctx context.Context) {
	ticker := time.NewTicker(q.reaperEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			q.recoverExpiredClaims(ctx)
		}
	}
}

// recoverExpiredClaims devolve para a fila jobs presos em
// processamento cujo claim expirou (dono morreu). Job com heartbeat
// vivo nunca é tocado; o LREM garante um único reaper vencedor.
func (q *BroadcastQueue) recoverExpiredClaims(ctx context.Context) {
	client := q.client()
	if client == nil {
		return
	}
	raws, err := client.LRange(ctx, BroadcastProcessingKey, 0, 999).Result()
	if err != nil {
		logger.WarnCtx(ctx, "APP", "Broadcast: erro ao inspecionar jobs em processamento: %v", err)
		return
	}
	now := time.Now()
	seen := make(map[string]bool, len(raws))
	recovered := 0
	for _, raw := range raws {
		var job BroadcastJob
		_ = json.Unmarshal([]byte(raw), &job)
		claimID := broadcastClaimID(job, raw)
		seen[claimID] = true

		expired := false
		claimRaw, err := client.HGet(ctx, BroadcastClaimsKey, claimID).Result()
		switch {
		case err == nil:
			expired = claimExpired(claimRaw, now, q.claimLease)
			q.unclaimedSeen.Delete(claimID)
		case errors.Is(err, redis.Nil):
			expired = q.unclaimedExpired(claimID, now)
		default:
			continue // Redis falhou na leitura: não mexe
		}
		if !expired {
			continue
		}
		removed, err := client.LRem(ctx, BroadcastProcessingKey, 1, raw).Result()
		if err != nil || removed == 0 {
			continue
		}
		if err := client.RPush(ctx, BroadcastQueueKey, raw).Err(); err != nil {
			logger.ErrorCtx(ctx, "APP", "Broadcast: erro ao devolver job abandonado pra fila: %v", err)
			continue
		}
		_ = client.HDel(ctx, BroadcastClaimsKey, claimID).Err()
		q.unclaimedSeen.Delete(claimID)
		recovered++
	}
	q.unclaimedSeen.Range(func(key, _ any) bool {
		if !seen[key.(string)] {
			q.unclaimedSeen.Delete(key)
		}
		return true
	})
	// Órfãos no hash de claims (HDel falho, heartbeat tardio): com a
	// lista de processamento inteira visível, claim expirado sem job
	// correspondente é apagado — o hash não cresce para sempre.
	if len(raws) < 1000 {
		if claims, err := client.HGetAll(ctx, BroadcastClaimsKey).Result(); err == nil {
			for claimID, claimRaw := range claims {
				if !seen[claimID] && claimExpired(claimRaw, now, q.claimLease) {
					_ = client.HDel(ctx, BroadcastClaimsKey, claimID).Err()
				}
			}
		}
	}
	if recovered > 0 {
		metrics.Add("broadcast_recovered_total", "Jobs de broadcast recuperados de processamento abandonado.", float64(recovered), nil)
		logger.BotCtx(ctx, "Broadcast: %d job(s) recuperados de processamento abandonado", recovered)
	}
}

// claimExpired interpreta "token:unix" (ou "unix" legado do
// channelPost). Claim ilegível não protege o job.
func claimExpired(claimRaw string, now time.Time, lease time.Duration) bool {
	tsStr := claimRaw
	if idx := strings.LastIndex(claimRaw, ":"); idx >= 0 {
		tsStr = claimRaw[idx+1:]
	}
	ts, err := strconv.ParseInt(tsStr, 10, 64)
	if err != nil {
		return true
	}
	return now.Sub(time.Unix(ts, 0)) > lease
}

func (q *BroadcastQueue) unclaimedExpired(claimID string, now time.Time) bool {
	first, loaded := q.unclaimedSeen.LoadOrStore(claimID, now)
	if !loaded {
		return false
	}
	return now.Sub(first.(time.Time)) > q.claimLease
}

// pushDead grava na dead-letter com teto (últimos broadcastDeadCap) e
// TTL renovado a cada entrada. Retorna false se o Redis falhou.
func (q *BroadcastQueue) pushDead(ctx context.Context, client *redis.Client, raw string) bool {
	pipe := client.TxPipeline()
	pipe.RPush(ctx, BroadcastDeadKey, raw)
	pipe.LTrim(ctx, BroadcastDeadKey, -broadcastDeadCap, -1)
	pipe.Expire(ctx, BroadcastDeadKey, broadcastDeadTTL)
	if _, err := pipe.Exec(ctx); err != nil {
		logger.ErrorCtx(ctx, "APP", "Broadcast: erro ao gravar dead-letter: %v", err)
		return false
	}
	return true
}

// DeadLetters devolve até limit payloads crus da dead-letter (mais
// recentes por último) para inspeção admin.
func (q *BroadcastQueue) DeadLetters(ctx context.Context, limit int) ([]string, int64, error) {
	client := q.client()
	if client == nil {
		return nil, 0, errors.New("redis indisponível")
	}
	if limit <= 0 || limit > broadcastDeadCap {
		limit = 50
	}
	total, err := client.LLen(ctx, BroadcastDeadKey).Result()
	if err != nil {
		return nil, 0, err
	}
	raws, err := client.LRange(ctx, BroadcastDeadKey, -int64(limit), -1).Result()
	return raws, total, err
}

// ReplayDead devolve até limit jobs da dead-letter para a fila, com
// tentativas zeradas e ID novo. Payload ilegível é descartado (conta
// como removido, não replayado).
func (q *BroadcastQueue) ReplayDead(ctx context.Context, limit int) (int, error) {
	client := q.client()
	if client == nil {
		return 0, errors.New("redis indisponível")
	}
	if limit <= 0 || limit > broadcastDeadCap {
		limit = 100
	}
	replayed := 0
	for i := 0; i < limit; i++ {
		raw, err := client.LPop(ctx, BroadcastDeadKey).Result()
		if errors.Is(err, redis.Nil) {
			break
		}
		if err != nil {
			return replayed, err
		}
		var job BroadcastJob
		if err := json.Unmarshal([]byte(raw), &job); err != nil {
			logger.WarnCtx(ctx, "APP", "Broadcast: dead-letter ilegível descartada no replay: %v", err)
			continue
		}
		job.ID = newBroadcastJobID()
		job.Attempts = 0
		job.RateLimitWaits = 0
		job.EnqueuedAt = time.Now().UTC()
		payload, err := json.Marshal(job)
		if err != nil {
			continue
		}
		if err := client.RPush(ctx, BroadcastQueueKey, payload).Err(); err != nil {
			// Devolve pra dead-letter: replay não pode perder o job.
			_ = client.LPush(ctx, BroadcastDeadKey, raw).Err()
			return replayed, err
		}
		replayed++
	}
	if replayed > 0 {
		metrics.Add("broadcast_dead_replayed_total", "Jobs de broadcast replayados da dead-letter.", float64(replayed), nil)
	}
	return replayed, nil
}

// ClearDead apaga a dead-letter inteira e devolve quantos jobs havia.
func (q *BroadcastQueue) ClearDead(ctx context.Context) (int64, error) {
	client := q.client()
	if client == nil {
		return 0, errors.New("redis indisponível")
	}
	total, err := client.LLen(ctx, BroadcastDeadKey).Result()
	if err != nil {
		return 0, err
	}
	if err := client.Del(ctx, BroadcastDeadKey).Err(); err != nil {
		return 0, err
	}
	return total, nil
}
