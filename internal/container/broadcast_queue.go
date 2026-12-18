package container

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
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
	// BroadcastSeenKey guarda os IDs já enfileirados (dedup do
	// enqueue idempotente): repetir o enqueue do mesmo job, ou
	// retentar após erro ambíguo de rede, não duplica o envio.
	BroadcastSeenKey = "broadcast:seen:v1"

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
	// workersWg rastreia workers+reaper p/ o shutdown esperar o
	// envio em andamento (A14).
	workersWg sync.WaitGroup
	// requeueWg rastreia os requeueAsync em background: o
	// shutdown espera (com o prazo do WaitBackground) em vez de
	// matar o job só-em-memória no meio da retentativa.
	requeueWg sync.WaitGroup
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
	// seenMu/lastSeenCleanup: limpeza horária do hash de dedup.
	seenMu          sync.Mutex
	lastSeenCleanup time.Time
	// onDeadLetter é avisado quando um job morre de vez (dead-letter
	// ou descarte sem Redis): o container usa para fechar a conta
	// do auto-delete do lote (deleted+failed == enqueued).
	onDeadLetter func(job BroadcastJob)
	// onOutcome é avisado em TODO desfecho final do job (sent,
	// failed, unreachable, discarded): o container conta no lote,
	// marca usuário inalcançável e fecha o lote/evento.
	onOutcome func(job BroadcastJob, outcome BroadcastJobOutcome, err error)
	// fallbackSeen dedupa enqueue idempotente no fallback em
	// memória (jobID -> quando entrou): sem Redis, retry com a
	// mesma Idempotency-Key não duplica quem já está no chan.
	fallbackSeenMu sync.Mutex
	fallbackSeen   map[string]time.Time
}

// BroadcastJobOutcome é o desfecho final de um job de broadcast.
type BroadcastJobOutcome string

const (
	BroadcastOutcomeSent        BroadcastJobOutcome = "sent"
	BroadcastOutcomeFailed      BroadcastJobOutcome = "failed"
	BroadcastOutcomeUnreachable BroadcastJobOutcome = "unreachable"
	BroadcastOutcomeDiscarded   BroadcastJobOutcome = "discarded"
)

// ErrBroadcastDiscarded é devolvido pelo sender quando o job é
// descartado na revalidação (blacklist, destinatário inexistente,
// ator sem tier, mídia inválida): desfecho final sem retry e sem
// dead-letter, contado como discarded no lote.
var ErrBroadcastDiscarded = errors.New("broadcast: job descartado na revalidação")

// BroadcastDiscardedError carrega o MOTIVO do descarte (preservado
// no last_error do job e na linha de auto-delete do lote).
type BroadcastDiscardedError struct{ Reason string }

func (e *BroadcastDiscardedError) Error() string {
	if e.Reason == "" {
		return ErrBroadcastDiscarded.Error()
	}
	return "broadcast: job descartado na revalidação: " + e.Reason
}
func (e *BroadcastDiscardedError) Unwrap() error { return ErrBroadcastDiscarded }

// DiscardBroadcastJob monta o erro de descarte com motivo.
func DiscardBroadcastJob(reason string) error {
	return &BroadcastDiscardedError{Reason: reason}
}

// SetDeadLetterHook registra o aviso de morte definitiva do job.
func (q *BroadcastQueue) SetDeadLetterHook(fn func(job BroadcastJob)) {
	q.onDeadLetter = fn
}

// SetOutcomeHook registra o aviso de desfecho final do job.
func (q *BroadcastQueue) SetOutcomeHook(fn func(job BroadcastJob, outcome BroadcastJobOutcome, err error)) {
	q.onOutcome = fn
}

func (q *BroadcastQueue) notifyOutcome(job BroadcastJob, outcome BroadcastJobOutcome, err error) {
	metrics.Inc("broadcast_final_outcomes_total", "Desfechos finais de jobs de broadcast.", metrics.Labels{"outcome": string(outcome)})
	if q.onOutcome != nil {
		q.onOutcome(job, outcome, err)
	}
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

// Enqueue coloca o job na fila Redis de forma idempotente pelo ID
// do job (script Lua com hash de dedup). Quem retenta o enqueue
// deve mandar ID estável do chamador (ex.: derivado da
// Idempotency-Key + destinatário): ID gerado aqui é novo a cada
// chamada e o dedup/seen não reconhece a retentativa. erro ambíguo de rede no
// RPush não cai mais no fallback duplicando o envio — verifica o
// dedup e só usa memória se comprovadamente não enfileirou; se não
// dá para verificar, devolve o erro. Sem Redis, cai pro chan em
// memória. Fila no teto devolve ErrBroadcastQueueFull.
func (q *BroadcastQueue) Enqueue(ctx context.Context, job BroadcastJob) error {
	if job.ID == "" {
		job.ID = newBroadcastJobID()
	}
	if job.EnqueuedAt.IsZero() {
		job.EnqueuedAt = time.Now().UTC()
	}
	if client := q.client(); client != nil {
		raw, err := json.Marshal(job)
		if err != nil {
			logger.WarnCtx(ctx, "APP", "Broadcast: erro ao serializar job (%v), usando fila em memória", err)
		} else {
			res, serr := broadcastEnqueueScript.Run(ctx, client,
				[]string{BroadcastQueueKey, BroadcastSeenKey},
				job.ID, raw, time.Now().Unix(), broadcastQueueCap).Int64()
			switch {
			case serr == nil && res == 1:
				metrics.Inc("broadcast_enqueue_total", "Jobs de broadcast enfileirados por backend.", metrics.Labels{"backend": "redis"})
				return nil
			case serr == nil && res == 0:
				// Mesmo ID já enfileirado: retry do chamador ou
				// retentativa pós-erro ambíguo. Sucesso sem duplicar.
				metrics.Inc("broadcast_enqueue_total", "Jobs de broadcast enfileirados por backend.", metrics.Labels{"backend": "duplicate"})
				return nil
			case serr == nil && res == -1:
				metrics.Inc("broadcast_enqueue_total", "Jobs de broadcast enfileirados por backend.", metrics.Labels{"backend": "dropped_full"})
				return fmt.Errorf("%w (%d jobs)", ErrBroadcastQueueFull, broadcastQueueCap)
			default:
				// Erro ambíguo: o script pode ter executado. Só cai
				// no fallback se o dedup comprovar que não entrou.
				seen, verr := client.HExists(ctx, BroadcastSeenKey, job.ID).Result()
				if verr == nil && seen {
					metrics.Inc("broadcast_enqueue_total", "Jobs de broadcast enfileirados por backend.", metrics.Labels{"backend": "redis"})
					return nil
				}
				if verr != nil {
					logger.ErrorCtx(ctx, "APP", "Broadcast: enqueue ambíguo e sem como verificar (%v / %v)", serr, verr)
					return fmt.Errorf("broadcast: enqueue ambíguo: %w", serr)
				}
				logger.WarnCtx(ctx, "APP", "Broadcast: Redis falhou no enqueue (%v), usando fila em memória", serr)
			}
		}
	} else {
		logger.WarnCtx(ctx, "APP", "Broadcast: Redis indisponível, usando fila em memória")
	}
	if q.markFallbackSeen(job.ID) {
		// Retry idempotente sem Redis: já entrou no fallback.
		metrics.Inc("broadcast_enqueue_total", "Jobs de broadcast enfileirados por backend.", metrics.Labels{"backend": "duplicate"})
		return nil
	}
	q.trackFallback(job)
	select {
	case q.fallback <- job:
		metrics.Inc("broadcast_enqueue_total", "Jobs de broadcast enfileirados por backend.", metrics.Labels{"backend": "fallback"})
		return nil
	default:
		q.unmarkFallbackSeen(job.ID)
		// Não bloqueia o chamador até o ctx expirar: fallback cheio
		// é erro imediato e visível.
		q.untrackFallback(job)
		metrics.Inc("broadcast_enqueue_total", "Jobs de broadcast enfileirados por backend.", metrics.Labels{"backend": "dropped_full"})
		return ErrBroadcastQueueFull
	}
}

// markFallbackSeen registra o jobID no dedup do fallback e diz se
// ele já estava lá (retry). Entradas vencem em 24h (TTL da
// Idempotency-Key); limpeza oportunista quando o mapa cresce.
func (q *BroadcastQueue) markFallbackSeen(jobID string) bool {
	if jobID == "" {
		return false
	}
	q.fallbackSeenMu.Lock()
	defer q.fallbackSeenMu.Unlock()
	if q.fallbackSeen == nil {
		q.fallbackSeen = make(map[string]time.Time)
	}
	now := time.Now()
	if at, ok := q.fallbackSeen[jobID]; ok && now.Sub(at) < 24*time.Hour {
		return true
	}
	if len(q.fallbackSeen) > 10000 {
		for id, at := range q.fallbackSeen {
			if now.Sub(at) >= 24*time.Hour {
				delete(q.fallbackSeen, id)
			}
		}
	}
	q.fallbackSeen[jobID] = now
	return false
}

func (q *BroadcastQueue) unmarkFallbackSeen(jobID string) {
	q.fallbackSeenMu.Lock()
	defer q.fallbackSeenMu.Unlock()
	delete(q.fallbackSeen, jobID)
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
	q.workersWg.Add(1)
	go func() {
		defer q.workersWg.Done()
		q.reaperLoop(ctx)
	}()
	for i := 0; i < workers; i++ {
		q.workersWg.Add(1)
		go func() {
			defer q.workersWg.Done()
			q.worker(ctx, sender)
		}()
	}
}

// Wait bloqueia até workers, reaper e requeues em background
// encerrarem (ctx cancelado no shutdown; job em envio termina
// antes do retorno do worker).
func (q *BroadcastQueue) Wait() {
	q.workersWg.Wait()
	q.requeueWg.Wait()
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
		// Extrai o que der do payload quebrado (broadcast_id/job/
		// chat) para o lote fechar a conta como failed em vez de
		// ficar pending para sempre; a dead-letter guarda
		// last_error/failed_at e o payload cru truncado.
		job = extractInvalidBroadcastJob(raw, err)
		payload, merr := json.Marshal(job)
		if merr != nil {
			payload = []byte(raw)
		}
		if !q.pushDead(ctx, client, string(payload)) {
			if found, verr := listContains(ctx, client, BroadcastDeadKey, string(payload)); verr != nil || !found {
				logger.ErrorCtx(ctx, "APP", "Broadcast: erro ao gravar job inválido na dead-letter (fica em processing)")
				return
			}
		}
		q.notifyOutcome(job, BroadcastOutcomeFailed, err)
		_ = client.LRem(ctx, BroadcastProcessingKey, 1, raw).Err()
		metrics.Inc("broadcast_dead_letter_total", "Jobs de broadcast movidos para dead-letter.", nil)
		return
	}

	if job.ID == "" {
		// Job legado sem ID: o claim usa o MESMO identificador
		// determinístico que o reaper deriva do payload cru
		// (hash). ID aleatório aqui fazia o reaper não enxergar
		// o claim e devolver o job em processamento: duplicado.
		job.ID = broadcastClaimID(job, raw)
	}
	claim := q.startClaimHeartbeat(ctx, client, job.ID)
	defer claim.release(ctx)

	if err := q.send(ctx, job, sender); err != nil {
		if errors.Is(err, ErrBroadcastDiscarded) {
			job.LastError = truncateBroadcastError(err)
			now := time.Now().UTC()
			job.FailedAt = &now
			q.notifyOutcome(job, BroadcastOutcomeDiscarded, err)
			q.ackProcessing(ctx, client, raw)
			return
		}
		logger.ErrorCtx(ctx, "APP", "Erro ao enviar para %d: %v", job.ChatID, err)
		q.handleFailure(ctx, client, raw, job, err)
		return
	}
	// Desfecho ANTES do ack: crash/ack falho reprocessa, mas o
	// claim por job_id impede contar/marcas de novo. Ack primeiro
	// perdia o desfecho para sempre.
	q.notifyOutcome(job, BroadcastOutcomeSent, nil)
	if err := client.LRem(ctx, BroadcastProcessingKey, 1, raw).Err(); err != nil {
		logger.WarnCtx(ctx, "APP", "Broadcast: erro no ack do job %d (pode reenviar após restart): %v", job.ChatID, err)
	}
}

var (
	invalidJobStringField = func(field string) *regexp.Regexp {
		return regexp.MustCompile(`"` + field + `"\s*:\s*"([^"]+)"`)
	}
	invalidJobIDRe        = invalidJobStringField("id")
	invalidJobBroadcastRe = invalidJobStringField("broadcast_id")
	invalidJobChatRe      = regexp.MustCompile(`"chat_id"\s*:\s*(-?\d+)`)
	invalidJobActorRe     = regexp.MustCompile(`"actor_id"\s*:\s*(-?\d+)`)
	invalidJobDeleteRe    = regexp.MustCompile(`"delete_after_minutes"\s*:\s*(\d+)`)
)

// extractInvalidBroadcastJob monta o job mínimo de um payload
// ilegível: IDs extraídos por regex (quando presentes), motivo em
// LastError, FailedAt agora e o cru truncado em InvalidRaw (o
// replay descarta em vez de reenviar job vazio).
func extractInvalidBroadcastJob(raw string, parseErr error) BroadcastJob {
	now := time.Now().UTC()
	job := BroadcastJob{
		LastError:  truncateBroadcastError(fmt.Errorf("job inválido na fila: %w", parseErr)),
		FailedAt:   &now,
		InvalidRaw: truncateRunes(raw, 2000),
	}
	if m := invalidJobIDRe.FindStringSubmatch(raw); m != nil {
		job.ID = m[1]
	} else {
		job.ID = broadcastClaimID(BroadcastJob{}, raw)
	}
	if m := invalidJobBroadcastRe.FindStringSubmatch(raw); m != nil {
		job.BroadcastID = m[1]
	}
	if m := invalidJobChatRe.FindStringSubmatch(raw); m != nil {
		job.ChatID, _ = strconv.ParseInt(m[1], 10, 64)
	}
	if m := invalidJobActorRe.FindStringSubmatch(raw); m != nil {
		job.ActorID, _ = strconv.ParseInt(m[1], 10, 64)
	}
	if m := invalidJobDeleteRe.FindStringSubmatch(raw); m != nil {
		job.DeleteAfterMinutes, _ = strconv.Atoi(m[1])
	}
	return job
}

func truncateRunes(s string, max int) string {
	if r := []rune(s); len(r) > max {
		return string(r[:max]) + "…"
	}
	return s
}

func (q *BroadcastQueue) processFallbackJob(ctx context.Context, job BroadcastJob, sender BroadcastSender) {
	q.untrackFallback(job)
	if err := q.send(ctx, job, sender); err != nil {
		if errors.Is(err, ErrBroadcastDiscarded) {
			job.LastError = truncateBroadcastError(err)
			now := time.Now().UTC()
			job.FailedAt = &now
			q.notifyOutcome(job, BroadcastOutcomeDiscarded, err)
			return
		}
		logger.ErrorCtx(ctx, "APP", "Erro ao enviar para %d: %v", job.ChatID, err)
		q.handleFailure(ctx, q.client(), "", job, err)
		return
	}
	q.notifyOutcome(job, BroadcastOutcomeSent, nil)
}

func (q *BroadcastQueue) send(ctx context.Context, job BroadcastJob, sender BroadcastSender) error {
	if err := q.waitSendSlot(ctx); err != nil {
		return err
	}
	sendCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	err := sender(sendCtx, job)
	result := "sent"
	if errors.Is(err, ErrBroadcastDiscarded) {
		result = "discarded"
	} else if err != nil {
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
	job.LastError = truncateBroadcastError(sendErr)
	// Erro permanente (bloqueado/desativado/chat inexistente/sem
	// direitos, via tgerr): retry não conserta e dead-letter
	// replayável só repetiria a recusa. Desfecho final
	// unreachable: ack, conta no lote e marca o usuário para sair
	// dos próximos broadcasts (hook do container).
	if tgerr.Classify(sendErr).Blocked {
		now := time.Now().UTC()
		job.FailedAt = &now
		logger.WarnCtx(ctx, "APP", "Broadcast: destinatário %d inalcançável (erro permanente): %v", job.ChatID, sendErr)
		q.notifyOutcome(job, BroadcastOutcomeUnreachable, sendErr)
		q.ackProcessing(ctx, client, raw)
		return
	}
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
		now := time.Now().UTC()
		job.FailedAt = &now
		metrics.Inc("broadcast_dead_letter_total", "Jobs de broadcast movidos para dead-letter.", nil)
		logger.ErrorCtx(ctx, "APP", "Broadcast: job para %d falhou %d vezes, movendo pra dead-letter", job.ChatID, job.Attempts)
		if client != nil {
			if payload, err := json.Marshal(job); err == nil {
				deadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
				ok := q.pushDead(deadCtx, client, string(payload))
				if !ok {
					// Ambíguo: se já está na dead-letter, ack sai;
					// sem gravar o destino, NÃO dá ack — o job fica
					// em processing e volta na recuperação.
					if found, verr := listContains(deadCtx, client, BroadcastDeadKey, string(payload)); verr == nil && found {
						ok = true
					}
				}
				cancel()
				if !ok {
					logger.ErrorCtx(ctx, "APP", "Broadcast: erro ao gravar dead-letter (job mantido em processing)")
					return
				}
			} else {
				// Sem destino gravado, sem ack (B3): fica em
				// processing para a recuperação.
				logger.ErrorCtx(ctx, "APP", "Broadcast: erro ao serializar job para dead-letter (mantido em processing): %v", err)
				return
			}
			q.notifyDeadLetter(job)
			q.notifyOutcome(job, BroadcastOutcomeFailed, sendErr)
			q.ackProcessing(ctx, client, raw)
			return
		}
		logger.ErrorCtx(ctx, "APP", "Broadcast: sem Redis, job para %d descartado após %d tentativas", job.ChatID, job.Attempts)
		q.notifyDeadLetter(job)
		q.notifyOutcome(job, BroadcastOutcomeFailed, sendErr)
		return
	}

	// Backoff desacoplado do ctx do worker: se o shutdown cancelou o
	// ctx, a espera encurta mas o requeue acontece mesmo assim.
	q.wait(context.WithoutCancel(ctx), q.backoff(job.Attempts))
	q.requeue(ctx, client, raw, job)
}

// truncateBroadcastError limita o last_error gravado no job
// (payload da dead-letter expõe; descrição do Telegram é curta,
// mas erro de rede pode vir gigante).
func truncateBroadcastError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if r := []rune(msg); len(r) > 500 {
		return string(r[:500]) + "…"
	}
	return msg
}

func (q *BroadcastQueue) notifyDeadLetter(job BroadcastJob) {
	if q.onDeadLetter != nil {
		q.onDeadLetter(job)
	}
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
// O push no Redis é idempotente por tentativa (dedup jobID#tentativa):
// erro ambíguo não duplica via fallback. Fallback cheio com job só
// em memória (raw vazio) não perde o job logando "mantido": uma
// goroutine retenta Redis/fallback até conseguir ou estourar o prazo.
// Usa contexto desacoplado com timeout: shutdown durante a espera
// não descarta o job.
func (q *BroadcastQueue) requeue(ctx context.Context, client *redis.Client, raw string, job BroadcastJob) {
	requeueCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()

	metrics.Inc("broadcast_retries_total", "Jobs de broadcast reenfileirados apos falha.", nil)
	if client != nil && q.pushRequeue(requeueCtx, client, job) {
		q.ackProcessing(ctx, client, raw)
		return
	}
	if job.EnqueuedAt.IsZero() {
		job.EnqueuedAt = time.Now().UTC()
	}
	q.trackFallback(job)
	select {
	case q.fallback <- job:
		q.ackProcessing(ctx, client, raw)
	case <-requeueCtx.Done():
		q.untrackFallback(job)
		if raw != "" {
			// Sem destino gravado: mantém em processing para a
			// recuperação por claim expirado devolver à fila.
			logger.ErrorCtx(ctx, "APP", "Broadcast: fila de fallback cheia no requeue, job para %d mantido em processing", job.ChatID)
			return
		}
		// Job só em memória: sem processing para recuperar, retenta
		// em background em vez de descartar.
		logger.WarnCtx(ctx, "APP", "Broadcast: fallback cheio no requeue do job para %d, retentando em background", job.ChatID)
		q.requeueWg.Add(1)
		go func() {
			defer q.requeueWg.Done()
			q.requeueAsync(job)
		}()
	}
}

// pushRequeue grava o job de volta na fila Redis via script de
// dedup por tentativa. True = está na fila (gravou agora ou já
// tinha gravado num erro ambíguo anterior). False = comprovadamente
// não gravou ou não deu para verificar.
func (q *BroadcastQueue) pushRequeue(ctx context.Context, client *redis.Client, job BroadcastJob) bool {
	payload, err := json.Marshal(job)
	if err != nil {
		return false
	}
	dedupID := fmt.Sprintf("%s#r%d#w%d", job.ID, job.Attempts, job.RateLimitWaits)
	res, serr := broadcastEnqueueScript.Run(ctx, client,
		[]string{BroadcastQueueKey, BroadcastSeenKey},
		dedupID, payload, time.Now().Unix(), broadcastQueueCap).Int64()
	if serr == nil {
		return res >= 0 // 1 gravou, 0 já estava, -1 teto
	}
	seen, verr := client.HExists(ctx, BroadcastSeenKey, dedupID).Result()
	return verr == nil && seen
}

// requeueAsyncTimeout é o prazo da retentativa em background
// (variável para teste não esperar 10min).
var requeueAsyncTimeout = 10 * time.Minute

// requeueAsync retenta gravar o job (Redis ou fallback) por até
// 10min. Só para job sem cópia em processing; o processo cair no
// meio perde o job, como qualquer job do fallback em memória.
func (q *BroadcastQueue) requeueAsync(job BroadcastJob) {
	deadline := time.Now().Add(requeueAsyncTimeout)
	for time.Now().Before(deadline) {
		if client := q.client(); client != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			ok := q.pushRequeue(ctx, client, job)
			cancel()
			if ok {
				return
			}
		}
		q.trackFallback(job)
		select {
		case q.fallback <- job:
			return
		default:
			q.untrackFallback(job)
		}
		time.Sleep(2 * time.Second)
	}
	logger.ErrorCtx(context.Background(), "APP", "Broadcast: requeue em background desistiu do job para %d após 10min", job.ChatID)
	// Morte definitiva também por aqui: sem o hook, o lote de
	// auto-delete nunca fecha (enqueued contou este job).
	now := time.Now().UTC()
	job.FailedAt = &now
	if job.LastError == "" {
		job.LastError = "requeue em background desistiu após 10min"
	}
	q.notifyDeadLetter(job)
	q.notifyOutcome(job, BroadcastOutcomeFailed, errors.New(job.LastError))
}
