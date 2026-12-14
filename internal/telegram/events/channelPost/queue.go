package channelpost

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/metrics"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/mymmrac/telego"
	"github.com/redis/go-redis/v9"
)

// Fila durável do pipeline de channelPost (Frente D1), mesmo padrão da
// fila de broadcast da Camada 5: Redis como caminho principal
// (queue → processing via BLMOVE → ack via LREM, retry com backoff,
// dead-letter) e chan em memória como fallback quando o Redis está fora
// — post de canal não para porque o Redis caiu.
//
// Diferenças deliberadas em relação ao broadcast, necessárias para 2+
// instâncias (o broadcast assume instância única na recuperação):
//   - Cada job em processamento tem um claim com heartbeat
//     (channelpost:claims:v1). A recuperação (no start e periódica) só
//     devolve para a fila jobs cujo claim expirou — nunca rouba job em
//     andamento em outra instância.
//   - Serialização por canal usa lock distribuído no Redis (D2) além do
//     mutex local, fail-open se o Redis cair.
//
// O payload serializado é só dado (update do Telegram + estado do media
// group). Canal e permissões são recarregados na instância que executa:
// nada de model do banco, bot ou closure na fila. Consequência: mudança
// de configuração do canal entre enqueue e execução vale na execução
// (normalmente milissegundos depois; em retry, vale a configuração nova).
//
// Semântica: at-least-once. Crash após o envio e antes do ack, ou retry
// após falha parcial, pode duplicar efeito (ex.: separador). É o mesmo
// trade-off já aceito no broadcast; ver docs/ESCALA-HORIZONTAL.md.
const (
	ChannelPostQueueKey      = "channelpost:queue:v1"
	ChannelPostProcessingKey = "channelpost:processing:v1"
	ChannelPostDeadKey       = "channelpost:dead:v1"
	ChannelPostClaimsKey     = "channelpost:claims:v1"

	channelPostWorkers     = 20 // mesmo número de workers de antes
	channelPostQueueCap    = 5000
	channelPostMaxAttempts = 3
	// Dead-letter com teto e TTL (últimos N por 30 dias), como no
	// broadcast; inspecionável/replayável pelo endpoint admin.
	channelPostDeadCap = 1000
	channelPostDeadTTL = 30 * 24 * time.Hour

	// channelLockTTL é o TTL do lock distribuído por canal; a renovação
	// automática do DistLock mantém o lock enquanto o job roda.
	channelLockTTL = 30 * time.Second
	// channelLockMaxWait limita a espera pelo lock de outro processo.
	// Estourado o prazo, processa sem o lock distribuído (fail-open
	// documentado) em vez de descartar o post.
	channelLockMaxWait = 10 * time.Minute
	// channelSpacing é o intervalo mínimo entre jobs do mesmo canal
	// (comportamento anterior, antes só local).
	channelSpacing = 500 * time.Millisecond
)

// errSkipJob marca job que deve ser confirmado (ack) sem retry nem
// dead-letter: pipeline interrompido de propósito ou canal sem permissão
// de edição/botões na hora da execução.
var errSkipJob = errors.New("channelpost: job ignorado sem retry")

// moveProcessingToQueueScript move um payload específico de
// processing para a fila atomicamente (LREM+RPush num passo só).
var moveProcessingToQueueScript = redis.NewScript(`
if redis.call('LREM', KEYS[1], 1, ARGV[1]) == 1 then
  redis.call('RPUSH', KEYS[2], ARGV[1])
  return 1
end
return 0
`)

// channelPostJob é o payload serializável da fila.
type channelPostJob struct {
	ID            string               `json:"id"`
	Update        telego.Update        `json:"update"`
	MessageType   MessageType          `json:"message_type"`
	IsMediaGroup  bool                 `json:"is_media_group,omitempty"`
	MediaGroupID  string               `json:"media_group_id,omitempty"`
	GroupMessages []MediaMessageTelego `json:"group_messages,omitempty"`
	Attempts      int                  `json:"attempts,omitempty"`
	EnqueuedAt    time.Time            `json:"enqueued_at"`
}

func (j channelPostJob) channelID() int64 {
	if j.Update.ChannelPost != nil {
		return j.Update.ChannelPost.Chat.ID
	}
	return 0
}

func newChannelPostJobID() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		// crypto/rand falhando é praticamente impossível; timestamp
		// ainda mantém o ID único o bastante para o claim.
		return fmt.Sprintf("ts-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}

// MessageQueue é a fila de jobs do pipeline (Redis durável + fallback).
type MessageQueue struct {
	clientFn    func() *redis.Client
	blockingFn  func() *redis.Client
	snapshotFn  func() *redis.Client
	fallback    chan channelPostJob
	workers     int
	maxAttempts int
	backoff     func(attempts int) time.Duration
	// claimLease é o tempo sem heartbeat para um job em processamento
	// ser considerado abandonado e voltar para a fila.
	claimLease  time.Duration
	reaperEvery time.Duration
	// execute roda um job; nil usa o pipeline real (deps/bot do
	// Configure). Injetável para testes sem Telegram/banco.
	execute func(ctx context.Context, job channelPostJob) error

	fallbackMu   sync.Mutex
	fallbackAges map[int64]int

	mu           sync.Mutex
	deps         Deps
	configured   bool
	startOnce    sync.Once
	lastProcess  sync.Map // map[int64]time.Time — spacing local (fallback)
	channelLocks sync.Map // map[int64]*sync.Mutex — serializa jobs do mesmo canal nesta instância
	// unclaimedSeen registra quando o reaper viu pela primeira vez um
	// job em processamento sem claim (janela entre BLMOVE e o HSET do
	// claim, ou crash nessa janela).
	unclaimedSeen sync.Map // map[string]time.Time (jobID ou hash do raw)
}

func NewMessageQueue() *MessageQueue {
	return &MessageQueue{
		clientFn:     cache.GetRedisClient,
		blockingFn:   cache.GetRedisBlockingClient,
		snapshotFn:   cache.PeekRedisClient,
		fallback:     make(chan channelPostJob, channelPostQueueCap),
		fallbackAges: make(map[int64]int),
		workers:      channelPostWorkers,
		maxAttempts:  channelPostMaxAttempts,
		backoff:      func(attempts int) time.Duration { return time.Duration(attempts) * 500 * time.Millisecond },
		claimLease:   3 * time.Minute,
		reaperEvery:  30 * time.Second,
	}
}

func newMessageQueueWithClient(client *redis.Client) *MessageQueue {
	q := NewMessageQueue()
	q.clientFn = func() *redis.Client { return client }
	q.blockingFn = q.clientFn
	q.snapshotFn = q.clientFn
	q.backoff = func(int) time.Duration { return 0 }
	return q
}

func (q *MessageQueue) client() *redis.Client {
	if q.clientFn == nil {
		return nil
	}
	return q.clientFn()
}

// blockingClient é o cliente de pool dedicado para o BLMove; sem
// ele (testes/montagens antigas), cai no cliente geral.
func (q *MessageQueue) blockingClient() *redis.Client {
	if q.clientFn == nil {
		return nil
	}
	if q.blockingFn != nil {
		return q.blockingFn()
	}
	return q.client()
}

// Configure registra as dependências de execução (deps + bot desta
// instância) e sobe os workers uma única vez. Chamado por HandlerTelego
// na montagem dos handlers; antes disso nenhum job é enfileirado, porque
// o enqueue só acontece dentro do próprio handler.
func (q *MessageQueue) Configure(deps Deps) {
	q.mu.Lock()
	q.deps = deps
	q.configured = true
	q.mu.Unlock()
	// Workers vivem pelo tempo de vida do processo, como antes
	// (isRunning permanente); o shutdown é o fim do processo e os jobs
	// em processamento voltam pela recuperação de claim expirado.
	q.Start(context.Background())
}

// Start recupera jobs abandonados e sobe workers + reaper. Idempotente.
func (q *MessageQueue) Start(ctx context.Context) {
	q.startOnce.Do(func() {
		q.recoverExpiredClaims(ctx)
		go q.reaperLoop(ctx)
		for i := 0; i < q.workers; i++ {
			go q.worker(ctx)
		}
	})
}

func (q *MessageQueue) executor() func(ctx context.Context, job channelPostJob) error {
	if q.execute != nil {
		return q.execute
	}
	return q.executePipelineJob
}

// AddTelegoToQueue enfileira o job de execução a partir do contexto de
// descoberta (preflight/special/media grouping já rodaram). Não bloqueia
// o handler: fila cheia (Redis no teto ou fallback cheio) descarta com
// métrica, como antes.
func (q *MessageQueue) AddTelegoToQueue(pCtx *ProcessingContextTelego) {
	job := channelPostJob{
		ID:            newChannelPostJobID(),
		Update:        pCtx.Update,
		MessageType:   pCtx.MessageType,
		IsMediaGroup:  pCtx.IsMediaGroup,
		MediaGroupID:  pCtx.MediaGroupID,
		GroupMessages: pCtx.GroupMessages,
		EnqueuedAt:    time.Now().UTC(),
	}
	base := pCtx.Ctx
	if base == nil {
		base = context.Background()
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(base), 5*time.Second)
	defer cancel()
	q.enqueue(ctx, job)
}

// enqueueJob enfileira um job já montado (media group flush, testes).
// Retorna false se a fila estava cheia e o job NÃO entrou — o flush
// do media group só marca processado com true.
func (q *MessageQueue) enqueueJob(ctx context.Context, job channelPostJob) bool {
	if job.ID == "" {
		job.ID = newChannelPostJobID()
	}
	if job.EnqueuedAt.IsZero() {
		job.EnqueuedAt = time.Now().UTC()
	}
	return q.enqueue(ctx, job)
}

func (q *MessageQueue) trackFallback(job channelPostJob) {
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

func (q *MessageQueue) untrackFallback(job channelPostJob) {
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

func (q *MessageQueue) enqueue(ctx context.Context, job channelPostJob) bool {
	if client := q.client(); client != nil {
		if raw, err := json.Marshal(job); err == nil {
			// Teto aproximado (corrida entre instâncias pode passar um
			// pouco): preserva o descarte por fila cheia de antes e
			// protege a memória do Redis.
			if n, err := client.LLen(ctx, ChannelPostQueueKey).Result(); err == nil && n >= channelPostQueueCap {
				metrics.Inc("channelpost_posts_total", "Posts de canal processados pelo pipeline de execucao por resultado.", metrics.Labels{"result": "dropped_queue_full"})
				logger.BotCtx(ctx, "⚠️ Fila cheia (%d), descartando mensagem Telego", n)
				return false
			}
			if err := client.RPush(ctx, ChannelPostQueueKey, raw).Err(); err == nil {
				metrics.Inc("channelpost_enqueue_total", "Jobs do pipeline channelPost enfileirados por backend.", metrics.Labels{"backend": "redis"})
				logger.BotCtx(ctx, "📥 Mensagem Telego adicionada à fila durável")
				return true
			} else {
				logger.WarnCtx(ctx, "BOT", "ChannelPost: Redis falhou no enqueue (%v), usando fila em memória", err)
			}
		} else {
			logger.WarnCtx(ctx, "BOT", "ChannelPost: erro ao serializar job (%v), usando fila em memória", err)
		}
	} else {
		logger.WarnCtx(ctx, "BOT", "ChannelPost: Redis indisponível, usando fila em memória")
	}
	q.trackFallback(job)
	select {
	case q.fallback <- job:
		metrics.Inc("channelpost_enqueue_total", "Jobs do pipeline channelPost enfileirados por backend.", metrics.Labels{"backend": "fallback"})
		logger.BotCtx(ctx, "📥 Mensagem Telego adicionada à fila (tamanho: %d)", len(q.fallback))
		return true
	default:
		q.untrackFallback(job)
		metrics.Inc("channelpost_posts_total", "Posts de canal processados pelo pipeline de execucao por resultado.", metrics.Labels{"result": "dropped_queue_full"})
		logger.BotCtx(ctx, "⚠️ Fila cheia, descartando mensagem Telego")
		return false
	}
}

// Snapshot devolve profundidade e idade do job mais antigo (segundos)
// para o scrape. Erro de Redis não vira zero: listas Redis ficam fora
// dos mapas e err != nil (série ausente = desconhecido).
func (q *MessageQueue) Snapshot(ctx context.Context) (depths map[string]int64, ages map[string]float64, err error) {
	depths = map[string]int64{"fallback": int64(len(q.fallback))}
	ages = map[string]float64{}
	now := time.Now()
	if depths["fallback"] > 0 {
		q.fallbackMu.Lock()
		var oldest int64
		for ts := range q.fallbackAges {
			if oldest == 0 || ts < oldest {
				oldest = ts
			}
		}
		q.fallbackMu.Unlock()
		if oldest != 0 {
			age := now.Unix() - oldest
			if age < 0 {
				age = 0
			}
			ages["fallback"] = float64(age)
		}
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
		"queue":      ChannelPostQueueKey,
		"processing": ChannelPostProcessingKey,
		"dead":       ChannelPostDeadKey,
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
	}
	return depths, ages, nil
}

// QueueSnapshot expõe o snapshot da fila global para /metrics.
func QueueSnapshot(ctx context.Context) (map[string]int64, map[string]float64, error) {
	return messageQueue.Snapshot(ctx)
}

func (q *MessageQueue) worker(ctx context.Context) {
	for ctx.Err() == nil {
		client := q.client()
		blocking := q.blockingClient()
		if client == nil || blocking == nil {
			select {
			case <-ctx.Done():
				return
			case job := <-q.fallback:
				q.processJob(ctx, nil, "", job)
			}
			continue
		}

		raw, err := blocking.BLMove(ctx, ChannelPostQueueKey, ChannelPostProcessingKey, "LEFT", "RIGHT", time.Second).Result()
		switch {
		case err == nil:
			q.processRedisJob(ctx, client, raw)
			// Não deixar job do fallback esperando atrás da fila Redis.
			select {
			case job := <-q.fallback:
				q.processJob(ctx, client, "", job)
			default:
			}
		case errors.Is(err, redis.Nil):
			q.waitFallback(ctx, client, 100*time.Millisecond)
		case ctx.Err() != nil:
			return
		default:
			logger.WarnCtx(ctx, "BOT", "ChannelPost: erro no BLMOVE (%v), consumindo fallback", err)
			q.waitFallback(ctx, client, time.Second)
		}
	}
}

func (q *MessageQueue) waitFallback(ctx context.Context, client *redis.Client, d time.Duration) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	case job := <-q.fallback:
		q.processJob(ctx, client, "", job)
	}
}

func (q *MessageQueue) processRedisJob(ctx context.Context, client *redis.Client, raw string) {
	var job channelPostJob
	if err := json.Unmarshal([]byte(raw), &job); err != nil {
		logger.ErrorCtx(ctx, "BOT", "ChannelPost: job inválido na fila, movendo pra dead-letter: %v", err)
		// Destino antes do ack (B3).
		if !pushChannelPostDead(ctx, client, raw) {
			logger.ErrorCtx(ctx, "BOT", "ChannelPost: erro ao gravar job inválido na dead-letter (fica em processing)")
			return
		}
		_ = client.LRem(ctx, ChannelPostProcessingKey, 1, raw).Err()
		metrics.Inc("channelpost_dead_letter_total", "Jobs do pipeline channelPost movidos para dead-letter.", nil)
		metrics.Inc("channelpost_posts_total", "Posts de canal processados pelo pipeline de execucao por resultado.", metrics.Labels{"result": "error"})
		return
	}
	q.processJob(ctx, client, raw, job)
}

// processJob executa um job com claim/heartbeat (se veio do Redis),
// serialização por canal e política de ack/retry/dead-letter.
// raw é o payload em processamento (vazio se veio do fallback).
func (q *MessageQueue) processJob(ctx context.Context, client *redis.Client, raw string, job channelPostJob) {
	var claim *channelPostClaim
	if raw == "" {
		q.untrackFallback(job)
	}
	if client != nil && raw != "" {
		claim = q.startClaimHeartbeat(ctx, client, job.ID)
		defer claim.release(ctx)
	}

	start := time.Now()
	err := q.runWithChannelLock(ctx, client, job)
	metrics.ObserveJob("channelpost_processing_duration_seconds", "Duracao do pipeline de execucao de posts de canal em segundos.",
		time.Since(start).Seconds(), metrics.Labels{"result": attemptResult(err)})

	switch {
	case err == nil:
		metrics.Inc("channelpost_posts_total", "Posts de canal processados pelo pipeline de execucao por resultado.", metrics.Labels{"result": "ok"})
		metrics.RecordPost("channel_post", "ok")
		q.ack(ctx, client, raw, job, claim)
	case errors.Is(err, errSkipJob):
		metrics.Inc("channelpost_posts_total", "Posts de canal processados pelo pipeline de execucao por resultado.", metrics.Labels{"result": "skip"})
		q.ack(ctx, client, raw, job, claim)
	default:
		logger.ErrorCtx(ctx, "BOT", "❌ Erro ao processar job da fila (canal %d, tentativa %d): %v", job.channelID(), job.Attempts+1, err)
		q.handleFailure(ctx, client, raw, job, claim)
	}
}

func attemptResult(err error) string {
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, errSkipJob):
		return "skip"
	default:
		return "error"
	}
}

func (q *MessageQueue) ack(ctx context.Context, client *redis.Client, raw string, job channelPostJob, claim *channelPostClaim) {
	if client == nil || raw == "" {
		return
	}
	ackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := client.LRem(ackCtx, ChannelPostProcessingKey, 1, raw).Err(); err != nil {
		logger.WarnCtx(ctx, "BOT", "ChannelPost: erro no ack do job %s (pode reprocessar após o claim expirar): %v", job.ID, err)
	}
	// Libera só o nosso claim (token): ack atrasado não apaga o claim
	// de outra instância que assumiu o job após o lease expirar.
	if claim != nil {
		claim.release(ctx)
	}
}

// handleFailure incrementa Attempts; reenfileira com backoff se ainda há
// tentativas, senão move pra dead-letter (mesma política do broadcast).
//
// Ordem destino-antes-do-ack (auditoria B3): grava na fila/dead-letter
// ANTES de remover de processing e apagar o claim. Crash/erro entre as
// operações vira duplicado raro (at-least-once), nunca perda. O backoff
// roda em contexto desacoplado: shutdown durante a espera não descarta
// o job (antes o retorno no ctx.Done() pós-ack perdia o job).
func (q *MessageQueue) handleFailure(ctx context.Context, client *redis.Client, raw string, job channelPostJob, claim *channelPostClaim) {
	job.Attempts++

	if job.Attempts >= q.maxAttempts {
		metrics.Inc("channelpost_dead_letter_total", "Jobs do pipeline channelPost movidos para dead-letter.", nil)
		metrics.Inc("channelpost_posts_total", "Posts de canal processados pelo pipeline de execucao por resultado.", metrics.Labels{"result": "error"})
		logger.ErrorCtx(ctx, "BOT", "ChannelPost: job do canal %d falhou %d vezes, movendo pra dead-letter", job.channelID(), job.Attempts)
		if client != nil {
			if payload, err := json.Marshal(job); err == nil {
				deadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
				ok := pushChannelPostDead(deadCtx, client, string(payload))
				cancel()
				if !ok {
					logger.ErrorCtx(ctx, "BOT", "ChannelPost: erro ao gravar dead-letter (job mantido em processing)")
					return
				}
				q.ack(ctx, client, raw, job, claim)
				return
			}
		}
		logger.ErrorCtx(ctx, "BOT", "ChannelPost: sem Redis, job do canal %d descartado após %d tentativas", job.channelID(), job.Attempts)
		return
	}

	if d := q.backoff(job.Attempts); d > 0 {
		// Espera desacoplada do shutdown; o job segue em processing
		// (claim com heartbeat parado só ao fim desta função).
		timer := time.NewTimer(d)
		<-timer.C
	}

	metrics.Inc("channelpost_retries_total", "Jobs do pipeline channelPost reenfileirados apos falha.", nil)
	if client != nil {
		if payload, err := json.Marshal(job); err == nil {
			requeueCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			err := client.RPush(requeueCtx, ChannelPostQueueKey, payload).Err()
			cancel()
			if err == nil {
				q.ack(ctx, client, raw, job, claim)
				return
			} else {
				logger.WarnCtx(ctx, "BOT", "ChannelPost: erro ao reenfileirar (%v), usando memória", err)
			}
		}
	}
	q.trackFallback(job)
	select {
	case q.fallback <- job:
		q.ack(ctx, client, raw, job, claim)
	default:
		// Fallback cheio e Redis fora: mantém em processing para a
		// recuperação por claim expirado devolver à fila.
		q.untrackFallback(job)
		logger.ErrorCtx(ctx, "BOT", "ChannelPost: fallback cheio no requeue, job do canal %d mantido em processing", job.channelID())
	}
}

// channelPostClaim é o claim de um job em processamento, com token de
// dono: heartbeat e liberação só tocam o claim se o token for o nosso.
type channelPostClaim struct {
	client *redis.Client
	jobID  string
	token  string
	done   chan struct{}
	once   sync.Once
}

var channelPostClaimHeartbeatScript = redis.NewScript(`
local cur = redis.call("HGET", KEYS[1], ARGV[1])
if cur == false or string.sub(cur, 1, string.len(ARGV[2])) == ARGV[2] then
  redis.call("HSET", KEYS[1], ARGV[1], ARGV[3])
  return 1
end
return 0`)

var channelPostClaimReleaseScript = redis.NewScript(`
local cur = redis.call("HGET", KEYS[1], ARGV[1])
if cur and string.sub(cur, 1, string.len(ARGV[2])) == ARGV[2] then
  return redis.call("HDEL", KEYS[1], ARGV[1])
end
return 0`)

// startClaimHeartbeat registra o claim do job e renova até release.
// Se esta instância morrer, o heartbeat para e o reaper devolve o job
// para a fila após claimLease. Heartbeat tardio após o release não
// recria o claim: o loop para antes e o script exige o nosso token.
func (q *MessageQueue) startClaimHeartbeat(ctx context.Context, client *redis.Client, jobID string) *channelPostClaim {
	claim := &channelPostClaim{client: client, jobID: jobID, token: newChannelPostJobID(), done: make(chan struct{})}
	beat := func() {
		hctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		value := claim.token + ":" + strconv.FormatInt(time.Now().Unix(), 10)
		if err := channelPostClaimHeartbeatScript.Run(hctx, client, []string{ChannelPostClaimsKey}, jobID, claim.token+":", value).Err(); err != nil {
			logger.WarnCtx(ctx, "BOT", "ChannelPost: erro ao registrar claim do job %s: %v", jobID, err)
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

// release para o heartbeat e apaga o claim se ainda formos o dono.
// Idempotente (ack e defer do processJob podem chamar os dois).
func (cl *channelPostClaim) release(ctx context.Context) {
	cl.once.Do(func() {
		close(cl.done)
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = channelPostClaimReleaseScript.Run(rctx, cl.client, []string{ChannelPostClaimsKey}, cl.jobID, cl.token+":").Err()
	})
}

// pushChannelPostDead grava na dead-letter com teto e TTL.
func pushChannelPostDead(ctx context.Context, client *redis.Client, raw string) bool {
	pipe := client.TxPipeline()
	pipe.RPush(ctx, ChannelPostDeadKey, raw)
	pipe.LTrim(ctx, ChannelPostDeadKey, -channelPostDeadCap, -1)
	pipe.Expire(ctx, ChannelPostDeadKey, channelPostDeadTTL)
	if _, err := pipe.Exec(ctx); err != nil {
		logger.ErrorCtx(ctx, "BOT", "ChannelPost: erro ao gravar dead-letter: %v", err)
		return false
	}
	return true
}

func (q *MessageQueue) reaperLoop(ctx context.Context) {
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

// recoverExpiredClaims devolve para a fila jobs presos em processamento
// cujo claim expirou (instância dona morreu). Seguro com 2+ instâncias:
// job com heartbeat vivo nunca é tocado, e o LREM garante que só um
// reaper reenfileira cada job.
func (q *MessageQueue) recoverExpiredClaims(ctx context.Context) {
	client := q.client()
	if client == nil {
		return
	}
	raws, err := client.LRange(ctx, ChannelPostProcessingKey, 0, 999).Result()
	if err != nil {
		logger.WarnCtx(ctx, "BOT", "ChannelPost: erro ao inspecionar jobs em processamento: %v", err)
		return
	}
	now := time.Now()
	seen := make(map[string]bool, len(raws))
	recovered := 0
	for _, raw := range raws {
		var head struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal([]byte(raw), &head)
		seenKey := head.ID
		if seenKey == "" {
			seenKey = "raw:" + raw
		}
		seen[seenKey] = true

		expired := false
		if head.ID != "" {
			claimRaw, err := client.HGet(ctx, ChannelPostClaimsKey, head.ID).Result()
			switch {
			case err == nil:
				expired = channelPostClaimExpired(claimRaw, now, q.claimLease)
				q.unclaimedSeen.Delete(seenKey)
			case errors.Is(err, redis.Nil):
				expired = q.unclaimedExpired(seenKey, now)
			default:
				continue // Redis falhou na leitura: não mexe
			}
		} else {
			expired = q.unclaimedExpired(seenKey, now)
		}
		if !expired {
			continue
		}
		// Move atômico processing -> fila (B3): sem janela em que o
		// job não está em lista nenhuma, e só um reaper move.
		moved, err := moveProcessingToQueueScript.Run(ctx, client,
			[]string{ChannelPostProcessingKey, ChannelPostQueueKey}, raw).Int64()
		if err != nil {
			logger.ErrorCtx(ctx, "BOT", "ChannelPost: erro ao devolver job abandonado pra fila: %v", err)
			continue
		}
		if moved == 0 {
			continue // outro reaper ganhou, ou o job terminou agora
		}
		if head.ID != "" {
			_ = client.HDel(ctx, ChannelPostClaimsKey, head.ID).Err()
		}
		q.unclaimedSeen.Delete(seenKey)
		recovered++
	}
	// Limpa registros de jobs que saíram do processamento.
	q.unclaimedSeen.Range(func(key, _ any) bool {
		if !seen[key.(string)] {
			q.unclaimedSeen.Delete(key)
		}
		return true
	})
	// Órfãos no hash de claims (HDel falho/heartbeat tardio): com a
	// lista inteira visível, claim expirado sem job é apagado.
	if len(raws) < 1000 {
		if claims, err := client.HGetAll(ctx, ChannelPostClaimsKey).Result(); err == nil {
			for claimID, claimRaw := range claims {
				if !seen[claimID] && channelPostClaimExpired(claimRaw, now, q.claimLease) {
					_ = client.HDel(ctx, ChannelPostClaimsKey, claimID).Err()
				}
			}
		}
	}
	q.cleanupLocalState(now)
	if recovered > 0 {
		metrics.Add("channelpost_recovered_total", "Jobs do pipeline channelPost recuperados de processamento abandonado.", float64(recovered), nil)
		logger.BotCtx(ctx, "ChannelPost: %d job(s) recuperados de processamento abandonado", recovered)
	}
}

// unclaimedExpired decide sobre job sem claim: só considera abandonado
// depois de vê-lo sem claim por claimLease inteiro (cobre a janela entre
// o BLMOVE de outra instância e o HSET do claim dela).
func (q *MessageQueue) unclaimedExpired(seenKey string, now time.Time) bool {
	first, loaded := q.unclaimedSeen.LoadOrStore(seenKey, now)
	if !loaded {
		return false
	}
	return now.Sub(first.(time.Time)) > q.claimLease
}

// channelPostClaimExpired interpreta "token:unix" (ou "unix" legado).
func channelPostClaimExpired(claimRaw string, now time.Time, lease time.Duration) bool {
	tsStr := claimRaw
	if idx := strings.LastIndex(claimRaw, ":"); idx >= 0 {
		tsStr = claimRaw[idx+1:]
	}
	ts, err := strconv.ParseInt(tsStr, 10, 64)
	if err != nil {
		return true // claim ilegível não protege o job
	}
	return now.Sub(time.Unix(ts, 0)) > lease
}

// cleanupLocalState encolhe os sync.Map históricos: lastProcess velho
// não espaça mais nada e mutex de canal ocioso pode ser recriado.
// Só apaga mutex que conseguir travar na hora (ninguém usando); a
// corrida residual (outro job pegando o mesmo mutex entre TryLock e
// Delete) só perde a serialização local daquele instante — o lock
// distribuído continua valendo.
func (q *MessageQueue) cleanupLocalState(now time.Time) {
	q.lastProcess.Range(func(key, value any) bool {
		if ts, ok := value.(time.Time); ok && now.Sub(ts) > time.Hour {
			q.lastProcess.Delete(key)
		}
		return true
	})
	q.channelLocks.Range(func(key, value any) bool {
		if mu, ok := value.(*sync.Mutex); ok && mu.TryLock() {
			q.channelLocks.Delete(key)
			mu.Unlock()
		}
		return true
	})
}

// DeadLetters/ReplayDead/ClearDead expõem a dead-letter do pipeline
// para o endpoint admin (mesmo contrato da fila de broadcast).
func DeadLetters(ctx context.Context, limit int) ([]string, int64, error) {
	return messageQueue.deadLetters(ctx, limit)
}

func ReplayDead(ctx context.Context, limit int) (int, error) {
	return messageQueue.replayDead(ctx, limit)
}

func ClearDead(ctx context.Context) (int64, error) {
	return messageQueue.clearDead(ctx)
}

func (q *MessageQueue) deadLetters(ctx context.Context, limit int) ([]string, int64, error) {
	client := q.client()
	if client == nil {
		return nil, 0, errors.New("redis indisponível")
	}
	if limit <= 0 || limit > channelPostDeadCap {
		limit = 50
	}
	total, err := client.LLen(ctx, ChannelPostDeadKey).Result()
	if err != nil {
		return nil, 0, err
	}
	raws, err := client.LRange(ctx, ChannelPostDeadKey, -int64(limit), -1).Result()
	return raws, total, err
}

func (q *MessageQueue) replayDead(ctx context.Context, limit int) (int, error) {
	client := q.client()
	if client == nil {
		return 0, errors.New("redis indisponível")
	}
	if limit <= 0 || limit > channelPostDeadCap {
		limit = 100
	}
	replayed := 0
	for i := 0; i < limit; i++ {
		raw, err := client.LPop(ctx, ChannelPostDeadKey).Result()
		if errors.Is(err, redis.Nil) {
			break
		}
		if err != nil {
			return replayed, err
		}
		var job channelPostJob
		if err := json.Unmarshal([]byte(raw), &job); err != nil {
			logger.WarnCtx(ctx, "BOT", "ChannelPost: dead-letter ilegível descartada no replay: %v", err)
			continue
		}
		job.ID = newChannelPostJobID()
		job.Attempts = 0
		job.EnqueuedAt = time.Now().UTC()
		payload, err := json.Marshal(job)
		if err != nil {
			continue
		}
		if err := client.RPush(ctx, ChannelPostQueueKey, payload).Err(); err != nil {
			_ = client.LPush(ctx, ChannelPostDeadKey, raw).Err()
			return replayed, err
		}
		replayed++
	}
	if replayed > 0 {
		metrics.Add("channelpost_dead_replayed_total", "Jobs do pipeline channelPost replayados da dead-letter.", float64(replayed), nil)
	}
	return replayed, nil
}

func (q *MessageQueue) clearDead(ctx context.Context) (int64, error) {
	client := q.client()
	if client == nil {
		return 0, errors.New("redis indisponível")
	}
	total, err := client.LLen(ctx, ChannelPostDeadKey).Result()
	if err != nil {
		return 0, err
	}
	if err := client.Del(ctx, ChannelPostDeadKey).Err(); err != nil {
		return 0, err
	}
	return total, nil
}

// runWithChannelLock serializa jobs do mesmo canal: mutex local primeiro
// (reduz contenção no Redis), depois lock distribuído (D2) fail-open.
func (q *MessageQueue) runWithChannelLock(ctx context.Context, client *redis.Client, job channelPostJob) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic no job do canal %d: %v", job.channelID(), r)
		}
	}()

	channelID := job.channelID()
	if channelID == 0 {
		return q.executor()(ctx, job)
	}

	lockI, _ := q.channelLocks.LoadOrStore(channelID, &sync.Mutex{})
	localLock := lockI.(*sync.Mutex)
	localLock.Lock()
	defer localLock.Unlock()

	if client != nil {
		distLock, acquired, lockErr := cache.AcquireDistLockWithClient(ctx, client,
			fmt.Sprintf("channelpost:lock:%d:v1", channelID), channelLockTTL, channelLockMaxWait)
		switch {
		case lockErr != nil:
			// Fail-open justificado: travar o bot porque o Redis caiu é
			// pior que perder a serialização entre instâncias; o mutex
			// local continua serializando esta instância.
			metrics.Inc("channelpost_lock_fail_open_total", "Jobs executados sem lock distribuido de canal (Redis fora ou espera esgotada).", nil)
			logger.WarnCtx(ctx, "BOT", "ChannelPost: lock distribuído do canal %d indisponível (%v), seguindo com lock local", channelID, lockErr)
		case !acquired:
			metrics.Inc("channelpost_lock_fail_open_total", "Jobs executados sem lock distribuido de canal (Redis fora ou espera esgotada).", nil)
			logger.WarnCtx(ctx, "BOT", "ChannelPost: espera pelo lock do canal %d esgotada, seguindo sem lock distribuído", channelID)
		default:
			defer func() {
				releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
				defer cancel()
				if err := distLock.Release(releaseCtx); err != nil {
					logger.WarnCtx(ctx, "BOT", "ChannelPost: erro ao liberar lock do canal %d: %v", channelID, err)
				}
				if distLock.Lost() {
					logger.WarnCtx(ctx, "BOT", "ChannelPost: lock do canal %d foi perdido durante o job (TTL expirou)", channelID)
				}
			}()
		}
	}

	q.applyChannelSpacing(ctx, client, channelID)
	return q.executor()(ctx, job)
}

// applyChannelSpacing mantém o intervalo mínimo entre jobs do canal.
// Com Redis, o timestamp é compartilhado entre instâncias; sem, cai para
// o registro local (comportamento anterior).
func (q *MessageQueue) applyChannelSpacing(ctx context.Context, client *redis.Client, channelID int64) {
	if client != nil {
		key := fmt.Sprintf("channelpost:last:%d:v1", channelID)
		if raw, err := client.Get(ctx, key).Result(); err == nil {
			if ts, perr := strconv.ParseInt(raw, 10, 64); perr == nil {
				if elapsed := time.Since(time.UnixMilli(ts)); elapsed < channelSpacing {
					sleepCtx(ctx, channelSpacing-elapsed)
				}
			}
		}
		_ = client.Set(ctx, key, time.Now().UnixMilli(), time.Minute).Err()
		return
	}
	if last, ok := q.lastProcess.Load(channelID); ok {
		if elapsed := time.Since(last.(time.Time)); elapsed < channelSpacing {
			sleepCtx(ctx, channelSpacing-elapsed)
		}
	}
	q.lastProcess.Store(channelID, time.Now())
}

func sleepCtx(ctx context.Context, d time.Duration) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}

// executePipelineJob reconstrói o contexto de execução nesta instância:
// canal e permissões recarregados, pipeline de execução remontado com as
// deps locais e o bot local. Prazo de 2min por job, como antes.
func (q *MessageQueue) executePipelineJob(ctx context.Context, job channelPostJob) error {
	q.mu.Lock()
	deps, configured := q.deps, q.configured
	q.mu.Unlock()
	if !configured || deps.Bot == nil || deps.ChannelService == nil {
		return fmt.Errorf("channelpost: fila sem deps/bot configurados")
	}
	channelID := job.channelID()
	if channelID == 0 {
		return errSkipJob
	}

	jobCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	jobCtx = logger.WithUpdateID(jobCtx, int64(job.Update.UpdateID))

	channel, err := deps.ChannelService.GetChannelWithRelations(jobCtx, channelID)
	if err != nil {
		return fmt.Errorf("recarregar canal %d: %w", channelID, err)
	}
	permissions := GetPermissionManager().CheckPermissions(channel, job.MessageType)
	if !permissions.CanEdit && !permissions.CanAddButtons {
		logger.BotCtx(jobCtx, "⏭️ Sem permissões de Edição ou Botões para o canal %d (execução)", channelID)
		return errSkipJob
	}

	executionPipeline := NewNamedPipelineTelego(
		"Execution",
		Named("transform", StageTransformTelego(deps)),
		Named("decorate", StageDecorateTelego(deps)),
		Named("send", StageSendTelego(deps)),
		Named("native_reactions", StageNativeReactionsTelego(deps)),
	)
	pCtx := &ProcessingContextTelego{
		Ctx:           jobCtx,
		Bot:           deps.Bot,
		Update:        job.Update,
		MessageType:   job.MessageType,
		Channel:       channel,
		Permissions:   permissions,
		IsMediaGroup:  job.IsMediaGroup,
		MediaGroupID:  job.MediaGroupID,
		GroupMessages: job.GroupMessages,
		Pipeline:      executionPipeline,
	}
	if err := executionPipeline.Execute(pCtx); err != nil {
		return err
	}
	if pCtx.StopPipeline {
		return errSkipJob
	}
	return nil
}
