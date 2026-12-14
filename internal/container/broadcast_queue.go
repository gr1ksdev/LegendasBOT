package container

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/metrics"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/leirbagxis/FreddyBot/pkg/tgerr"
	"github.com/redis/go-redis/v9"
)

// Chaves da fila durável de broadcast (Camada 5).
const (
	BroadcastQueueKey      = "broadcast:queue:v1"
	BroadcastProcessingKey = "broadcast:processing:v1"
	BroadcastDeadKey       = "broadcast:dead:v1"
	// BroadcastClaimsKey guarda o claim+heartbeat de cada job em
	// processamento (jobID -> "token:unix"), como no channelPost:
	// a recuperação só devolve job cujo claim expirou, nunca rouba
	// job em envio em outra instância (B6).
	BroadcastClaimsKey = "broadcast:claims:v1"

	broadcastMaxAttempts = 3
	// broadcastSendInterval é o espaçamento GLOBAL entre envios
	// (todos os workers somados): ~30/s, o teto do Telegram. Antes
	// eram 35ms por worker x 5 = ~142/s, auto-infligindo 429.
	broadcastSendInterval = 34 * time.Millisecond
	// Teto da fila durável: acima disso Enqueue devolve
	// ErrBroadcastQueueFull em vez de crescer o Redis sem limite.
	broadcastQueueCap = 50000
	// Dead-letter com teto e TTL: últimos N jobs por 30 dias,
	// inspecionáveis/replayáveis pelo endpoint admin.
	broadcastDeadCap = 1000
	broadcastDeadTTL = 30 * 24 * time.Hour

	// Flood control (429): espera o retry_after do Telegram sem queimar
	// tentativa comum. O teto por espera evita um worker preso por horas
	// num retry_after extremo (ao reenfileirar, o próximo 429 espera de
	// novo); o teto de esperas evita loop infinito num chat limitado
	// para sempre — estourado ele, a falha volta a contar como comum.
	broadcastMaxRateLimitWait  = 5 * time.Minute
	broadcastMaxRateLimitWaits = 20
)

// BroadcastSender envia um job (extraído para permitir teste sem Telegram).
type BroadcastSender func(ctx context.Context, job BroadcastJob) error

// BroadcastQueue é a fila de broadcast: Redis como caminho principal
// (durável, com ack/retry/dead-letter) e chan em memória como fallback
// quando o Redis está indisponível — broadcast não para porque o Redis caiu.
// ErrBroadcastQueueFull é devolvido quando a fila (Redis no teto ou
// fallback em memória cheio) não aceita mais jobs.
var ErrBroadcastQueueFull = errors.New("broadcast: fila cheia")

type BroadcastQueue struct {
	clientFn   func() *redis.Client
	blockingFn func() *redis.Client
	// snapshotFn lê sem discar (scrape não conecta no Redis).
	snapshotFn func() *redis.Client
	fallback   chan BroadcastJob
	// fallbackAges conta jobs do fallback por segundo de enqueue:
	// chan não permite espiar o mais antigo sem drenar.
	fallbackMu   sync.Mutex
	fallbackAges map[int64]int
	// rateLimit é o intervalo global entre envios (0 desliga, testes).
	rateLimit time.Duration
	backoff   func(attempts int) time.Duration
	// wait dorme d respeitando o ctx; injetável para teste sem sleep real.
	wait func(ctx context.Context, d time.Duration)

	// limiter serializa os slots de envio entre todos os workers.
	limiterMu   sync.Mutex
	nextSendAt  time.Time
	claimLease  time.Duration
	reaperEvery time.Duration
	// unclaimedSeen: primeira vez que o reaper viu job em
	// processamento sem claim (janela BLMOVE->HSET ou crash nela).
	unclaimedSeen sync.Map // map[string]time.Time
}

func NewBroadcastQueue() *BroadcastQueue {
	return &BroadcastQueue{
		clientFn:     cache.GetRedisClient,
		blockingFn:   cache.GetRedisBlockingClient,
		snapshotFn:   cache.PeekRedisClient,
		fallback:     make(chan BroadcastJob, 10000),
		fallbackAges: make(map[int64]int),
		rateLimit:    broadcastSendInterval,
		backoff:      func(attempts int) time.Duration { return time.Duration(attempts) * 500 * time.Millisecond },
		wait:         waitContext,
		claimLease:   3 * time.Minute,
		reaperEvery:  30 * time.Second,
	}
}

// NewBroadcastQueueWithClient monta a fila sobre um cliente Redis
// explícito (testes de integração e montagens alternativas).
func NewBroadcastQueueWithClient(client *redis.Client) *BroadcastQueue {
	return newBroadcastQueueWithClient(client)
}

func newBroadcastQueueWithClient(client *redis.Client) *BroadcastQueue {
	q := NewBroadcastQueue()
	q.clientFn = func() *redis.Client { return client }
	q.blockingFn = q.clientFn
	q.snapshotFn = q.clientFn
	q.rateLimit = 0
	q.backoff = func(int) time.Duration { return 0 }
	q.wait = func(context.Context, time.Duration) {}
	return q
}

func waitContext(ctx context.Context, d time.Duration) {
	if d <= 0 {
		return
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}

func (q *BroadcastQueue) client() *redis.Client {
	if q.clientFn == nil {
		return nil
	}
	return q.clientFn()
}

// blockingClient é o cliente de pool dedicado para o BLMove; sem
// ele (testes/montagens antigas), cai no cliente geral.
func (q *BroadcastQueue) blockingClient() *redis.Client {
	if q.clientFn == nil {
		return nil
	}
	if q.blockingFn != nil {
		return q.blockingFn()
	}
	return q.client()
}

func (q *BroadcastQueue) trackFallback(job BroadcastJob) {
	if job.EnqueuedAt.IsZero() {
		return
	}
	q.fallbackMu.Lock()
	defer q.fallbackMu.Unlock()
	if q.fallbackAges == nil {
		q.fallbackAges = make(map[int64]int)
	}
	q.fallbackAges[job.EnqueuedAt.Unix()]++
}

func (q *BroadcastQueue) untrackFallback(job BroadcastJob) {
	if job.EnqueuedAt.IsZero() {
		return
	}
	q.fallbackMu.Lock()
	defer q.fallbackMu.Unlock()
	key := job.EnqueuedAt.Unix()
	if q.fallbackAges[key] <= 1 {
		delete(q.fallbackAges, key)
	} else {
		q.fallbackAges[key]--
	}
}

func (q *BroadcastQueue) oldestFallbackAge(now time.Time) (float64, bool) {
	q.fallbackMu.Lock()
	defer q.fallbackMu.Unlock()
	var oldest int64
	for ts := range q.fallbackAges {
		if oldest == 0 || ts < oldest {
			oldest = ts
		}
	}
	if oldest == 0 {
		return 0, false
	}
	age := now.Unix() - oldest
	if age < 0 {
		age = 0
	}
	return float64(age), true
}

// Enqueue coloca o job na fila Redis; sem Redis (ou com erro), cai pro
// chan em memória e loga o fallback. Fila no teto devolve
// ErrBroadcastQueueFull (não bloqueia nem cresce sem limite).
func (q *BroadcastQueue) Enqueue(ctx context.Context, job BroadcastJob) error {
	if job.ID == "" {
		job.ID = newBroadcastJobID()
	}
	if job.EnqueuedAt.IsZero() {
		job.EnqueuedAt = time.Now().UTC()
	}
	if client := q.client(); client != nil {
		raw, err := json.Marshal(job)
		if err == nil {
			if n, err := client.LLen(ctx, BroadcastQueueKey).Result(); err == nil && n >= broadcastQueueCap {
				metrics.Inc("broadcast_enqueue_total", "Jobs de broadcast enfileirados por backend.", metrics.Labels{"backend": "dropped_full"})
				return fmt.Errorf("%w (%d jobs)", ErrBroadcastQueueFull, n)
			}
			if err := client.RPush(ctx, BroadcastQueueKey, raw).Err(); err == nil {
				metrics.Inc("broadcast_enqueue_total", "Jobs de broadcast enfileirados por backend.", metrics.Labels{"backend": "redis"})
				return nil
			} else {
				logger.WarnCtx(ctx, "APP", "Broadcast: Redis falhou no enqueue (%v), usando fila em memória", err)
			}
		} else {
			logger.WarnCtx(ctx, "APP", "Broadcast: erro ao serializar job (%v), usando fila em memória", err)
		}
	} else {
		logger.WarnCtx(ctx, "APP", "Broadcast: Redis indisponível, usando fila em memória")
	}
	q.trackFallback(job)
	select {
	case q.fallback <- job:
		metrics.Inc("broadcast_enqueue_total", "Jobs de broadcast enfileirados por backend.", metrics.Labels{"backend": "fallback"})
		return nil
	default:
		// Não bloqueia o chamador até o ctx expirar: fallback cheio
		// é erro imediato e visível.
		q.untrackFallback(job)
		metrics.Inc("broadcast_enqueue_total", "Jobs de broadcast enfileirados por backend.", metrics.Labels{"backend": "dropped_full"})
		return ErrBroadcastQueueFull
	}
}

// Snapshot devolve profundidade e idade do job mais antigo (segundos)
// das filas para o scrape de /metrics. Erro de Redis NÃO vira zero:
// as listas Redis ficam fora dos mapas e err != nil — o chamador
// remove as séries (ausente = desconhecido) e marca scrape_success=0.
// O fallback em memória é sempre conhecido.
func (q *BroadcastQueue) Snapshot(ctx context.Context) (depths map[string]int64, ages map[string]float64, err error) {
	depths = map[string]int64{"fallback": int64(len(q.fallback))}
	ages = map[string]float64{}
	now := time.Now()
	if age, ok := q.oldestFallbackAge(now); ok && depths["fallback"] > 0 {
		ages["fallback"] = age
	}
	clientFn := q.snapshotFn
	if clientFn == nil {
		clientFn = q.clientFn
	}
	var client *redis.Client
	if clientFn != nil {
		client = clientFn()
	}
	if client == nil {
		return depths, ages, errors.New("redis indisponivel")
	}
	for name, key := range map[string]string{
		"queue":      BroadcastQueueKey,
		"processing": BroadcastProcessingKey,
		"dead":       BroadcastDeadKey,
	} {
		n, lerr := client.LLen(ctx, key).Result()
		if lerr != nil {
			return depths, ages, lerr
		}
		depths[name] = n
		if n == 0 {
			ages[name] = 0
			continue
		}
		raw, lerr := client.LIndex(ctx, key, 0).Result()
		if lerr != nil {
			if errors.Is(lerr, redis.Nil) {
				continue
			}
			return depths, ages, lerr
		}
		var head struct {
			EnqueuedAt time.Time `json:"enqueued_at"`
		}
		if json.Unmarshal([]byte(raw), &head) == nil && !head.EnqueuedAt.IsZero() {
			age := now.Sub(head.EnqueuedAt).Seconds()
			if age < 0 {
				age = 0
			}
			ages[name] = age
		}
		// Job antigo sem enqueued_at: idade desconhecida, série ausente.
	}
	return depths, ages, nil
}

// Start recupera jobs abandonados (claim expirado) e sobe workers +
// reaper periódico. Seguro com 2+ instâncias: job com heartbeat vivo
// em outra instância nunca é reenfileirado (B6).
func (q *BroadcastQueue) Start(ctx context.Context, workers int, sender BroadcastSender) {
	q.recoverExpiredClaims(ctx)
	go q.reaperLoop(ctx)
	for i := 0; i < workers; i++ {
		go q.worker(ctx, sender)
	}
}

func (q *BroadcastQueue) worker(ctx context.Context, sender BroadcastSender) {
	for ctx.Err() == nil {
		client := q.client()
		blocking := q.blockingClient()
		if client == nil || blocking == nil {
			select {
			case <-ctx.Done():
				return
			case job := <-q.fallback:
				q.processFallbackJob(ctx, job, sender)
			}
			continue
		}

		raw, err := blocking.BLMove(ctx, BroadcastQueueKey, BroadcastProcessingKey, "LEFT", "RIGHT", time.Second).Result()
		switch {
		case err == nil:
			q.processRedisJob(ctx, client, raw, sender)
			// Não deixar job do fallback esperando atrás da fila Redis.
			select {
			case job := <-q.fallback:
				q.processFallbackJob(ctx, job, sender)
			default:
			}
		case errors.Is(err, redis.Nil):
			q.waitFallback(ctx, sender, 100*time.Millisecond)
		case ctx.Err() != nil:
			return
		default:
			logger.WarnCtx(ctx, "APP", "Broadcast: erro no BLMOVE (%v), consumindo fallback", err)
			q.waitFallback(ctx, sender, time.Second)
		}
	}
}

func (q *BroadcastQueue) waitFallback(ctx context.Context, sender BroadcastSender, d time.Duration) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	case job := <-q.fallback:
		q.processFallbackJob(ctx, job, sender)
	}
}

func (q *BroadcastQueue) processRedisJob(ctx context.Context, client *redis.Client, raw string, sender BroadcastSender) {
	var job BroadcastJob
	if err := json.Unmarshal([]byte(raw), &job); err != nil {
		logger.ErrorCtx(ctx, "APP", "Broadcast: job inválido na fila, movendo pra dead-letter: %v", err)
		// Destino antes do ack (B3): grava na dead-letter e só
		// depois remove de processing.
		if !q.pushDead(ctx, client, raw) {
			logger.ErrorCtx(ctx, "APP", "Broadcast: erro ao gravar job inválido na dead-letter (fica em processing)")
			return
		}
		_ = client.LRem(ctx, BroadcastProcessingKey, 1, raw).Err()
		metrics.Inc("broadcast_dead_letter_total", "Jobs de broadcast movidos para dead-letter.", nil)
		return
	}

	claim := q.startClaimHeartbeat(ctx, client, broadcastClaimID(job, raw))
	defer claim.release(ctx)

	if err := q.send(ctx, job, sender); err != nil {
		logger.ErrorCtx(ctx, "APP", "Erro ao enviar para %d: %v", job.ChatID, err)
		q.handleFailure(ctx, client, raw, job, err)
		return
	}
	// Ack: sai da lista de processamento. O ID do job torna o LREM
	// não-ambíguo entre jobs idênticos para o mesmo chat.
	if err := client.LRem(ctx, BroadcastProcessingKey, 1, raw).Err(); err != nil {
		logger.WarnCtx(ctx, "APP", "Broadcast: erro no ack do job %d (pode reenviar após restart): %v", job.ChatID, err)
	}
}

func (q *BroadcastQueue) processFallbackJob(ctx context.Context, job BroadcastJob, sender BroadcastSender) {
	q.untrackFallback(job)
	if err := q.send(ctx, job, sender); err != nil {
		logger.ErrorCtx(ctx, "APP", "Erro ao enviar para %d: %v", job.ChatID, err)
		q.handleFailure(ctx, q.client(), "", job, err)
		return
	}
}

func (q *BroadcastQueue) send(ctx context.Context, job BroadcastJob, sender BroadcastSender) error {
	if err := q.waitSendSlot(ctx); err != nil {
		return err
	}
	sendCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	err := sender(sendCtx, job)
	result := "sent"
	if err != nil {
		result = "failed"
	}
	metrics.Inc("broadcast_send_attempts_total", "Tentativas de envio de broadcast por resultado.", metrics.Labels{"result": result})
	metrics.RecordPost("broadcast", result)
	return err
}

// handleFailure trata a falha de envio. Flood control (429 com
// retry_after) espera o tempo pedido pelo Telegram e reenfileira sem
// queimar tentativa comum. Falha comum incrementa Attempts; reenfileira
// com backoff se ainda há tentativas, senão move pra dead-letter.
// raw é o payload em processamento (vazio quando o job veio do fallback
// em memória).
//
// Ordem destino-antes-do-ack (auditoria B3): o job é gravado na fila
// ou na dead-letter ANTES de sair da lista de processamento. Crash ou
// erro entre as duas operações vira duplicado raro (at-least-once),
// nunca perda silenciosa. O backoff usa contexto desacoplado: shutdown
// durante a espera não descarta o job.
func (q *BroadcastQueue) handleFailure(ctx context.Context, client *redis.Client, raw string, job BroadcastJob, sendErr error) {
	if wait, ok := tgerr.RetryAfter(sendErr); ok && job.RateLimitWaits < broadcastMaxRateLimitWaits {
		job.RateLimitWaits++
		capped := wait
		if capped > broadcastMaxRateLimitWait {
			capped = broadcastMaxRateLimitWait
			logger.WarnCtx(ctx, "APP", "Broadcast: retry_after de %v para %d acima do teto, esperando %v", wait, job.ChatID, capped)
		}
		logger.BotCtx(ctx, "Broadcast: flood control para %d, aguardando %v antes de reenfileirar (espera %d)", job.ChatID, capped, job.RateLimitWaits)
		metrics.Inc("broadcast_rate_limit_waits_total", "Esperas de broadcast por flood control (429) do Telegram.", nil)
		// O job fica na lista de processamento durante a espera: se o
		// processo cair, a recuperação por claim expirado devolve pra fila.
		q.wait(ctx, capped)
		q.requeue(ctx, client, raw, job)
		return
	}

	job.Attempts++

	if job.Attempts >= broadcastMaxAttempts {
		metrics.Inc("broadcast_dead_letter_total", "Jobs de broadcast movidos para dead-letter.", nil)
		logger.ErrorCtx(ctx, "APP", "Broadcast: job para %d falhou %d vezes, movendo pra dead-letter", job.ChatID, job.Attempts)
		if client != nil {
			if payload, err := json.Marshal(job); err == nil {
				deadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
				ok := q.pushDead(deadCtx, client, string(payload))
				cancel()
				if !ok {
					// Sem gravar o destino, NÃO dá ack: o job fica
					// em processing e volta na recuperação.
					logger.ErrorCtx(ctx, "APP", "Broadcast: erro ao gravar dead-letter (job mantido em processing)")
					return
				}
			} else {
				// Sem destino gravado, sem ack (B3): fica em
				// processing para a recuperação.
				logger.ErrorCtx(ctx, "APP", "Broadcast: erro ao serializar job para dead-letter (mantido em processing): %v", err)
				return
			}
			q.ackProcessing(ctx, client, raw)
			return
		}
		logger.ErrorCtx(ctx, "APP", "Broadcast: sem Redis, job para %d descartado após %d tentativas", job.ChatID, job.Attempts)
		return
	}

	// Backoff desacoplado do ctx do worker: se o shutdown cancelou o
	// ctx, a espera encurta mas o requeue acontece mesmo assim.
	q.wait(context.WithoutCancel(ctx), q.backoff(job.Attempts))
	q.requeue(ctx, client, raw, job)
}

// ackProcessing remove o payload antigo da lista de processamento.
// Só é chamado depois que o destino (fila/dead-letter) já foi
// gravado (B3).
func (q *BroadcastQueue) ackProcessing(ctx context.Context, client *redis.Client, raw string) {
	if client == nil || raw == "" {
		return
	}
	ackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := client.LRem(ackCtx, BroadcastProcessingKey, 1, raw).Err(); err != nil {
		logger.WarnCtx(ctx, "APP", "Broadcast: erro no ack após gravar destino (pode duplicar após restart): %v", err)
	}
}

// requeue devolve o job pra fila (Redis se houver, senão o chan de
// fallback) e só depois tira o payload antigo de processing (B3).
// Usa contexto desacoplado com timeout: se o shutdown cancelou o ctx
// durante a espera (backoff ou retry_after), o job ainda assim volta
// pra fila em vez de sumir.
func (q *BroadcastQueue) requeue(ctx context.Context, client *redis.Client, raw string, job BroadcastJob) {
	requeueCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()

	metrics.Inc("broadcast_retries_total", "Jobs de broadcast reenfileirados apos falha.", nil)
	if client != nil {
		if payload, err := json.Marshal(job); err == nil {
			if err := client.RPush(requeueCtx, BroadcastQueueKey, payload).Err(); err == nil {
				q.ackProcessing(ctx, client, raw)
				return
			} else {
				logger.WarnCtx(ctx, "APP", "Broadcast: erro ao reenfileirar (%v), usando memória", err)
			}
		}
	}
	if job.EnqueuedAt.IsZero() {
		job.EnqueuedAt = time.Now().UTC()
	}
	q.trackFallback(job)
	select {
	case q.fallback <- job:
		q.ackProcessing(ctx, client, raw)
	case <-requeueCtx.Done():
		// Não gravou destino nenhum: mantém em processing para a
		// recuperação devolver à fila, em vez de descartar.
		q.untrackFallback(job)
		logger.ErrorCtx(ctx, "APP", "Broadcast: fila de fallback cheia no requeue, job para %d mantido em processing", job.ChatID)
	}
}
