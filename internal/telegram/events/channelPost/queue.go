package channelpost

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
	"sync"
	"sync/atomic"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/container"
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
	// ChannelPostSeenKey guarda os IDs já enfileirados (dedup do
	// enqueue idempotente, como no broadcast).
	ChannelPostSeenKey = "channelpost:seen:v1"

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
// processing para a fila atomicamente (LREM+RPush num passo só),
// reconferindo a expiração do claim dentro do script: heartbeat que
// reviveu entre a leitura do reaper e o move aborta a recuperação
// (auditoria A7/A8). rawNew permite atribuir ID a job legado.
// KEYS: processing, queue, claims. ARGV: rawOld, rawNew, claimID,
// nowUnix, leaseSegundos.
var moveProcessingToQueueScript = redis.NewScript(`
local cur = redis.call('HGET', KEYS[3], ARGV[3])
if cur then
  local tsStr = string.match(cur, ':(%d+)$')
  local ts = nil
  if tsStr then ts = tonumber(tsStr) else ts = tonumber(cur) end
  if ts and (tonumber(ARGV[4]) - ts) <= tonumber(ARGV[5]) then
    return 0
  end
end
if redis.call('LREM', KEYS[1], 1, ARGV[1]) == 1 then
  redis.call('RPUSH', KEYS[2], ARGV[2])
  redis.call('HDEL', KEYS[3], ARGV[3])
  return 1
end
return 0
`)

// replayDeadScript move a cabeça da dead-letter para a fila
// atomicamente (auditoria A7). rawNew vazio descarta ilegível.
// KEYS: dead, queue. ARGV: rawOld, rawNew.
var replayDeadScript = redis.NewScript(`
if redis.call('LINDEX', KEYS[1], 0) == ARGV[1] then
  redis.call('LPOP', KEYS[1])
  if ARGV[2] ~= '' then
    redis.call('RPUSH', KEYS[2], ARGV[2])
  end
  return 1
end
return 0
`)

// enqueueDedupScript é o enqueue idempotente pelo ID do job: erro
// ambíguo de rede não duplica via fallback. Retorna 1 enfileirou,
// 0 duplicado, -1 fila no teto. KEYS: queue, seen.
// ARGV: dedupID, raw, nowUnix, cap.
var enqueueDedupScript = redis.NewScript(`
if redis.call('HEXISTS', KEYS[2], ARGV[1]) == 1 then
  return 0
end
if redis.call('LLEN', KEYS[1]) >= tonumber(ARGV[4]) then
  return -1
end
redis.call('HSET', KEYS[2], ARGV[1], ARGV[3])
redis.call('RPUSH', KEYS[1], ARGV[2])
return 1
`)

// channelSpacingScript reserva o próximo slot de espaçamento do canal
// num único round-trip (antes GET+SET sequenciais): usa o relógio do
// Redis, grava o slot reservado e devolve quantos ms esperar.
var channelSpacingScript = redis.NewScript(`
local t = redis.call('TIME')
local now = tonumber(t[1]) * 1000 + math.floor(tonumber(t[2]) / 1000)
local last = tonumber(redis.call('GET', KEYS[1]) or '0')
local target = math.max(now, last + tonumber(ARGV[1]))
redis.call('SET', KEYS[1], target, 'PX', 60000)
return target - now
`)

// jobTimings mede as fases fora dos stages do pipeline (lock, spacing,
// ack) — é onde a cadência entre jobs do mesmo canal se escondia.
type jobTimings struct {
	claimStart  time.Duration
	laneWait    time.Duration
	distWait    time.Duration
	spacing     time.Duration
	reload      time.Duration
	execute     time.Duration
	finalize    time.Duration // ack+claim+lock num pipeline só
	lockRelease time.Duration // caminho de falha (lock solto antes do retry)
}

func (t *jobTimings) observeAndLog(ctx context.Context, total time.Duration) {
	if t == nil {
		return
	}
	phases := []struct {
		name string
		d    time.Duration
	}{
		{"claim_start", t.claimStart}, {"lane_wait", t.laneWait},
		{"dist_wait", t.distWait}, {"spacing", t.spacing},
		{"reload", t.reload}, {"execute", t.execute},
		{"finalize", t.finalize}, {"lock_release", t.lockRelease},
	}
	var b strings.Builder
	fmt.Fprintf(&b, "⏱️ [Queue] total=%dms", total.Milliseconds())
	for _, ph := range phases {
		fmt.Fprintf(&b, " %s=%dms", ph.name, ph.d.Milliseconds())
		metrics.Observe("channelpost_queue_duration_seconds",
			"Duracao das fases da fila channelPost fora dos stages (lock, spacing, ack).",
			ph.d.Seconds(), metrics.Labels{"phase": ph.name})
	}
	logger.InfoCtx(ctx, "PIPELINE", "%s", b.String())
}

type jobTimingsKey struct{}

func timingsFromCtx(ctx context.Context) *jobTimings {
	if t, ok := ctx.Value(jobTimingsKey{}).(*jobTimings); ok {
		return t
	}
	return nil
}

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
	// LastError é o último erro do pipeline (gravado a cada
	// falha); FailedAt é quando o job morreu de vez
	// (dead-letter). O payload da dead-letter expõe os dois.
	LastError string     `json:"last_error,omitempty"`
	FailedAt  *time.Time `json:"failed_at,omitempty"`
	// InvalidRaw guarda o payload cru truncado de job ilegível
	// movido para a dead-letter (replay descarta, não reexecuta
	// job vazio).
	InvalidRaw string `json:"invalid_raw,omitempty"`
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

// stableChannelPostJobID deriva o ID do job do conteúdo (update/
// canal/mensagem ou álbum): retentativa do enqueue pelo chamador
// (flush de media group, handler repetido) cai no dedup/seen em
// vez de duplicar o post com ID novo a cada chamada. Replay de
// dead-letter continua ganhando ID novo de propósito.
func stableChannelPostJobID(job channelPostJob) string {
	if job.MediaGroupID != "" {
		sum := sha256.Sum256([]byte(fmt.Sprintf("mg:%d:%s", job.channelID(), job.MediaGroupID)))
		return "mg:" + hex.EncodeToString(sum[:16])
	}
	if job.Update.UpdateID != 0 {
		msgID := 0
		if job.Update.ChannelPost != nil {
			msgID = job.Update.ChannelPost.MessageID
		}
		sum := sha256.Sum256([]byte(fmt.Sprintf("upd:%d:%d:%d:%s", job.Update.UpdateID, job.channelID(), msgID, job.MessageType)))
		return "upd:" + hex.EncodeToString(sum[:16])
	}
	return newChannelPostJobID()
}

// legacyClaimID é o identificador do claim de job legado sem ID:
// hash determinístico do payload cru, o MESMO no heartbeat do
// dispatcher e no reaper. ID aleatório na retirada fazia o reaper
// não enxergar o claim e devolver job em processamento.
func legacyClaimID(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return "raw:" + hex.EncodeToString(sum[:16])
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

	mu          sync.Mutex
	deps        Deps
	configured  bool
	startOnce   sync.Once
	lastProcess sync.Map // map[int64]time.Time — spacing local (fallback)
	// Lanes por canal: um dispatcher único tira da fila Redis e
	// roteia para a lane FIFO do canal. Antes 20 workers faziam
	// BLMove e esperavam num mutex local — ordem embaralhada e
	// workers/claims presos esperando o mesmo canal.
	lanesMu       sync.Mutex
	lanes         map[int64]*channelLane
	execSem       chan struct{} // teto global de execuções simultâneas
	dispatchSlots chan struct{} // teto de jobs despachados aguardando lane
	// unclaimedSeen registra quando o reaper viu pela primeira vez um
	// job em processamento sem claim (janela entre BLMOVE e o HSET do
	// claim, ou crash nessa janela).
	unclaimedSeen sync.Map // map[string]time.Time (jobID ou hash do raw)
	// seenMu/lastSeenCleanup: limpeza horária do hash de dedup.
	seenMu          sync.Mutex
	lastSeenCleanup time.Time
	// stopDispatch encerra dispatcher/reaper no shutdown sem
	// tocar nos jobs já nas lanes; requeueWg rastreia os
	// requeueAsync para o WaitIdle não fechar no meio deles.
	stopOnce      sync.Once
	stopFn        context.CancelFunc
	requeueWg     sync.WaitGroup
	requeueActive atomic.Int64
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
		lanes:        make(map[int64]*channelLane),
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
	// Monitoramento inclui o fallback em memória nos pendentes
	// (não aparece nas listas do Redis).
	container.RegisterChannelPostFallbackCounter(func() int64 {
		return int64(len(q.fallback))
	})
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
		if q.workers <= 0 {
			q.workers = channelPostWorkers
		}
		q.execSem = make(chan struct{}, q.workers)
		q.dispatchSlots = make(chan struct{}, 1024)
		q.recoverExpiredClaims(ctx)
		dispatchCtx, cancel := context.WithCancel(ctx)
		q.stopFn = cancel
		go q.reaperLoop(dispatchCtx)
		go q.dispatchRedis(dispatchCtx)
		go q.dispatchFallback(dispatchCtx)
	})
}

// StopDispatch para dispatcher e reaper (shutdown): nenhum job
// novo sai da fila Redis/fallback para as lanes enquanto o
// WaitIdle drena os já despachados. Jobs na fila ficam para o
// próximo boot. Idempotente.
func (q *MessageQueue) StopDispatch() {
	q.stopOnce.Do(func() {
		if q.stopFn != nil {
			q.stopFn()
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
		Update:        pCtx.Update,
		MessageType:   pCtx.MessageType,
		IsMediaGroup:  pCtx.IsMediaGroup,
		MediaGroupID:  pCtx.MediaGroupID,
		GroupMessages: pCtx.GroupMessages,
		EnqueuedAt:    time.Now().UTC(),
	}
	job.ID = stableChannelPostJobID(job)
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
		job.ID = stableChannelPostJobID(job)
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
			res, serr := enqueueDedupScript.Run(ctx, client,
				[]string{ChannelPostQueueKey, ChannelPostSeenKey},
				job.ID, raw, time.Now().Unix(), channelPostQueueCap).Int64()
			switch {
			case serr == nil && res == 1:
				metrics.Inc("channelpost_enqueue_total", "Jobs do pipeline channelPost enfileirados por backend.", metrics.Labels{"backend": "redis"})
				logger.BotCtx(ctx, "📥 Mensagem Telego adicionada à fila durável")
				return true
			case serr == nil && res == 0:
				// Mesmo ID já enfileirado: não duplica.
				metrics.Inc("channelpost_enqueue_total", "Jobs do pipeline channelPost enfileirados por backend.", metrics.Labels{"backend": "duplicate"})
				return true
			case serr == nil && res == -1:
				metrics.Inc("channelpost_posts_total", "Posts de canal processados pelo pipeline de execucao por resultado.", metrics.Labels{"result": "dropped_queue_full"})
				logger.BotCtx(ctx, "⚠️ Fila cheia (%d), descartando mensagem Telego", channelPostQueueCap)
				return false
			default:
				// Erro ambíguo: só cai no fallback se o dedup
				// comprovar que não enfileirou; sem como verificar,
				// não duplica (retorna false).
				seen, verr := client.HExists(ctx, ChannelPostSeenKey, job.ID).Result()
				if verr == nil && seen {
					metrics.Inc("channelpost_enqueue_total", "Jobs do pipeline channelPost enfileirados por backend.", metrics.Labels{"backend": "redis"})
					return true
				}
				if verr != nil {
					logger.ErrorCtx(ctx, "BOT", "ChannelPost: enqueue ambíguo e sem como verificar (%v / %v)", serr, verr)
					return false
				}
				logger.WarnCtx(ctx, "BOT", "ChannelPost: Redis falhou no enqueue (%v), usando fila em memória", serr)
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

// laneJob é um job já despachado aguardando a lane do canal, com o
// claim já registrado (heartbeat rodando enquanto espera a vez).
type laneJob struct {
	client     *redis.Client
	raw        string
	job        channelPostJob
	claim      *channelPostClaim
	timings    *jobTimings
	dispatched time.Time
}

// channelLane é a fila FIFO de um canal: um job por vez, na ordem em
// que o dispatcher tirou da fila Redis (antes a ordem embaralhava na
// disputa dos 20 workers pelo mutex local).
type channelLane struct {
	queue chan laneJob
	refs  int // jobs despachados ainda não concluídos (protege a lane de sumir)
}

func (q *MessageQueue) laneFor(channelID int64) *channelLane {
	q.lanesMu.Lock()
	defer q.lanesMu.Unlock()
	if q.lanes == nil {
		q.lanes = make(map[int64]*channelLane)
	}
	lane, ok := q.lanes[channelID]
	if !ok {
		lane = &channelLane{queue: make(chan laneJob, 1024)}
		q.lanes[channelID] = lane
		go q.laneLoop(channelID, lane)
	}
	lane.refs++
	return lane
}

func (q *MessageQueue) laneLoop(channelID int64, lane *channelLane) {
	for lj := range lane.queue {
		lj.timings.laneWait = time.Since(lj.dispatched)
		// O semáforo global é adquirido dentro do processJob, DEPOIS
		// do lock distribuído do canal: esperar lock de outro
		// processo não segura slot de execução (auditoria: espera de
		// lock segurava o semáforo e famintava os outros canais).
		q.processJob(context.Background(), lj)
		<-q.dispatchSlots
		q.lanesMu.Lock()
		lane.refs--
		if lane.refs == 0 && len(lane.queue) == 0 {
			delete(q.lanes, channelID)
			q.lanesMu.Unlock()
			return
		}
		q.lanesMu.Unlock()
	}
}

// dispatchRedis é o único consumidor da fila Redis: BLMove sequencial
// preserva a ordem global e roteia cada job para a lane do canal.
// dispatchSlots limita quantos jobs ficam em memória/processing
// aguardando lane — o resto espera na fila do Redis.
func (q *MessageQueue) dispatchRedis(ctx context.Context) {
	for ctx.Err() == nil {
		client := q.client()
		blocking := q.blockingClient()
		if client == nil || blocking == nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(200 * time.Millisecond):
			}
			continue
		}
		select {
		case q.dispatchSlots <- struct{}{}:
		case <-ctx.Done():
			return
		}
		raw, err := blocking.BLMove(ctx, ChannelPostQueueKey, ChannelPostProcessingKey, "LEFT", "RIGHT", time.Second).Result()
		switch {
		case err == nil:
			q.dispatchRedisJob(ctx, client, raw)
		case errors.Is(err, redis.Nil):
			<-q.dispatchSlots
		case ctx.Err() != nil:
			<-q.dispatchSlots
			return
		default:
			<-q.dispatchSlots
			logger.WarnCtx(ctx, "BOT", "ChannelPost: erro no BLMOVE (%v)", err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
		}
	}
}

func (q *MessageQueue) dispatchFallback(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case job := <-q.fallback:
			select {
			case q.dispatchSlots <- struct{}{}:
			case <-ctx.Done():
				// Shutdown com job na mão: devolve ao fallback
				// em vez de perder o job só-em-memória.
				select {
				case q.fallback <- job:
				default:
					logger.ErrorCtx(ctx, "BOT", "ChannelPost: shutdown com fallback cheio, job do canal %d perdido", job.channelID())
				}
				return
			}
			lane := q.laneFor(job.channelID())
			lane.queue <- laneJob{job: job, timings: &jobTimings{}, dispatched: time.Now()}
		}
	}
}

func (q *MessageQueue) dispatchRedisJob(ctx context.Context, client *redis.Client, raw string) {
	var job channelPostJob
	if err := json.Unmarshal([]byte(raw), &job); err != nil {
		logger.ErrorCtx(ctx, "BOT", "ChannelPost: job inválido na fila, movendo pra dead-letter: %v", err)
		// Dead-letter com last_error/failed_at e o cru truncado,
		// não o payload ilegível pelado.
		now := time.Now().UTC()
		dead := channelPostJob{
			ID:         legacyClaimID(raw),
			LastError:  truncateChannelPostError(fmt.Errorf("job inválido na fila: %w", err)),
			FailedAt:   &now,
			InvalidRaw: truncateChannelPostRaw(raw),
			EnqueuedAt: now,
		}
		payload, merr := json.Marshal(dead)
		if merr != nil {
			payload = []byte(raw)
		}
		pipe := client.TxPipeline()
		pipe.RPush(ctx, ChannelPostDeadKey, string(payload))
		pipe.LTrim(ctx, ChannelPostDeadKey, -channelPostDeadCap, -1)
		pipe.Expire(ctx, ChannelPostDeadKey, channelPostDeadTTL)
		pipe.LRem(ctx, ChannelPostProcessingKey, 1, raw)
		if _, err := pipe.Exec(ctx); err != nil {
			if found, verr := listContains(ctx, client, ChannelPostDeadKey, string(payload)); verr != nil || !found {
				logger.ErrorCtx(ctx, "BOT", "ChannelPost: erro ao gravar job inválido na dead-letter (fica em processing): %v", err)
				<-q.dispatchSlots
				return
			}
			_ = client.LRem(ctx, ChannelPostProcessingKey, 1, raw).Err()
		}
		metrics.Inc("channelpost_dead_letter_total", "Jobs do pipeline channelPost movidos para dead-letter.", nil)
		metrics.Inc("channelpost_posts_total", "Posts de canal processados pelo pipeline de execucao por resultado.", metrics.Labels{"result": "error"})
		<-q.dispatchSlots
		return
	}
	if job.ID == "" {
		// Job legado sem ID: claim pelo hash determinístico do
		// payload, o mesmo que o reaper deriva — ID aleatório
		// aqui era invisível para o reaper, que devolvia o job
		// em processamento e duplicava o post.
		job.ID = legacyClaimID(raw)
	}
	timings := &jobTimings{}
	claimStart := time.Now()
	claim := q.startClaimHeartbeat(ctx, client, job.ID)
	timings.claimStart = time.Since(claimStart)
	lane := q.laneFor(job.channelID())
	lane.queue <- laneJob{client: client, raw: raw, job: job, claim: claim, timings: timings, dispatched: time.Now()}
}

// processJob executa um job da lane: lock distribuído do canal,
// spacing, pipeline e finalização (ack+claim+lock num round-trip).
func (q *MessageQueue) processJob(ctx context.Context, lj laneJob) {
	job, client, raw, claim, timings := lj.job, lj.client, lj.raw, lj.claim, lj.timings
	if raw == "" {
		q.untrackFallback(job)
	}
	if claim != nil {
		defer claim.release(ctx)
	}
	ctx = logger.WithUpdateID(ctx, int64(job.Update.UpdateID))
	ctx = context.WithValue(ctx, jobTimingsKey{}, timings)
	ctx = context.WithValue(ctx, rawJobKey{}, raw)

	start := time.Now()
	err := q.runWithChannelLock(ctx, client, job, claim, timings)
	metrics.ObserveJob("channelpost_processing_duration_seconds", "Duracao do pipeline de execucao de posts de canal em segundos.",
		time.Since(start).Seconds(), metrics.Labels{"result": attemptResult(err)})

	switch {
	case err == nil:
		metrics.Inc("channelpost_posts_total", "Posts de canal processados pelo pipeline de execucao por resultado.", metrics.Labels{"result": "ok"})
		metrics.RecordPost("channel_post", "ok")
		// ack já saiu no finalize dentro do lock.
	case errors.Is(err, errSkipJob):
		metrics.Inc("channelpost_posts_total", "Posts de canal processados pelo pipeline de execucao por resultado.", metrics.Labels{"result": "skip"})
	default:
		logger.ErrorCtx(ctx, "BOT", "❌ Erro ao processar job da fila (canal %d, tentativa %d): %v", job.channelID(), job.Attempts+1, err)
		q.handleFailure(ctx, client, raw, job, claim, err)
	}
	timings.observeAndLog(ctx, time.Since(start))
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

// finalizeSuccess confirma o job num único round-trip: LRem de
// processing + release do claim + release do lock distribuído num
// pipeline só (antes eram 3 comandos sequenciais segurando a
// cadência do canal). Crash no meio = at-least-once, como antes.
func (q *MessageQueue) finalizeSuccess(ctx context.Context, client *redis.Client, raw string, claim *channelPostClaim, distLock *cache.DistLock, timings *jobTimings) {
	if client == nil || raw == "" {
		if distLock != nil {
			_ = distLock.Release(ctx)
		}
		return
	}
	start := time.Now()
	pipe := client.TxPipeline()
	pipe.LRem(ctx, ChannelPostProcessingKey, 1, raw)
	if claim != nil {
		claim.queueRelease(pipe)
	}
	if distLock != nil {
		distLock.QueueRelease(pipe)
	}
	if _, err := pipe.Exec(ctx); err != nil {
		logger.WarnCtx(ctx, "BOT", "ChannelPost: erro no finalize do job (pode reprocessar após o claim expirar): %v", err)
	}
	if timings != nil {
		timings.finalize = time.Since(start)
	}
}

// ack confirma sem lock (caminho de falha, lock já liberado):
// LRem + claim num pipeline só.
func (q *MessageQueue) ack(ctx context.Context, client *redis.Client, raw string, job channelPostJob, claim *channelPostClaim) {
	if client == nil || raw == "" {
		return
	}
	ackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	pipe := client.TxPipeline()
	pipe.LRem(ackCtx, ChannelPostProcessingKey, 1, raw)
	if claim != nil {
		claim.queueRelease(pipe)
	}
	if _, err := pipe.Exec(ackCtx); err != nil {
		logger.WarnCtx(ctx, "BOT", "ChannelPost: erro no ack do job %s (pode reprocessar após o claim expirar): %v", job.ID, err)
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
func (q *MessageQueue) handleFailure(ctx context.Context, client *redis.Client, raw string, job channelPostJob, claim *channelPostClaim, jobErr error) {
	if jobErr != nil {
		job.LastError = truncateChannelPostError(jobErr)
	}
	job.Attempts++

	if job.Attempts >= q.maxAttempts {
		now := time.Now().UTC()
		job.FailedAt = &now
		metrics.Inc("channelpost_dead_letter_total", "Jobs do pipeline channelPost movidos para dead-letter.", nil)
		metrics.Inc("channelpost_posts_total", "Posts de canal processados pelo pipeline de execucao por resultado.", metrics.Labels{"result": "error"})
		logger.ErrorCtx(ctx, "BOT", "ChannelPost: job do canal %d falhou %d vezes, movendo pra dead-letter", job.channelID(), job.Attempts)
		if client != nil {
			if payload, err := json.Marshal(job); err == nil {
				deadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
				ok := pushChannelPostDead(deadCtx, client, string(payload))
				if !ok {
					if found, verr := listContains(deadCtx, client, ChannelPostDeadKey, string(payload)); verr == nil && found {
						ok = true
					}
				}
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
		requeueCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		ok := q.pushRequeue(requeueCtx, client, job)
		cancel()
		if ok {
			q.ack(ctx, client, raw, job, claim)
			return
		}
		logger.WarnCtx(ctx, "BOT", "ChannelPost: erro ao reenfileirar, usando memória")
	}
	q.trackFallback(job)
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case q.fallback <- job:
		q.ack(ctx, client, raw, job, claim)
	case <-timer.C:
		q.untrackFallback(job)
		if raw != "" {
			// Fallback cheio e Redis fora: mantém em processing para
			// a recuperação por claim expirado devolver à fila.
			logger.ErrorCtx(ctx, "BOT", "ChannelPost: fallback cheio no requeue, job do canal %d mantido em processing", job.channelID())
			return
		}
		// Job só em memória: sem processing para recuperar, retenta
		// em background em vez de descartar logando "mantido".
		logger.WarnCtx(ctx, "BOT", "ChannelPost: fallback cheio no requeue do job do canal %d, retentando em background", job.channelID())
		q.requeueWg.Add(1)
		q.requeueActive.Add(1)
		go func() {
			defer q.requeueWg.Done()
			defer q.requeueActive.Add(-1)
			q.requeueAsync(job)
		}()
	}
}

func truncateChannelPostRaw(raw string) string {
	if r := []rune(raw); len(r) > 2000 {
		return string(r[:2000]) + "…"
	}
	return raw
}

// truncateChannelPostError limita o last_error gravado no job.
func truncateChannelPostError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if r := []rune(msg); len(r) > 500 {
		return string(r[:500]) + "…"
	}
	return msg
}

// pushRequeue grava o job de volta na fila via dedup por tentativa:
// erro ambíguo não duplica via fallback. True = está na fila.
func (q *MessageQueue) pushRequeue(ctx context.Context, client *redis.Client, job channelPostJob) bool {
	payload, err := json.Marshal(job)
	if err != nil {
		return false
	}
	dedupID := fmt.Sprintf("%s#r%d", job.ID, job.Attempts)
	res, serr := enqueueDedupScript.Run(ctx, client,
		[]string{ChannelPostQueueKey, ChannelPostSeenKey},
		dedupID, payload, time.Now().Unix(), channelPostQueueCap).Int64()
	if serr == nil {
		return res >= 0
	}
	seen, verr := client.HExists(ctx, ChannelPostSeenKey, dedupID).Result()
	return verr == nil && seen
}

// requeueAsyncTimeout é o prazo da retentativa em background
// (variável para teste).
var requeueAsyncTimeout = 10 * time.Minute

// requeueAsync retenta gravar o job (Redis ou fallback) por até
// 10min. Só para job sem cópia em processing.
func (q *MessageQueue) requeueAsync(job channelPostJob) {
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
	logger.ErrorCtx(context.Background(), "BOT", "ChannelPost: requeue em background desistiu do job do canal %d após 10min", job.channelID())
}

// listContains diz se o payload exato está na lista (LPOS).
func listContains(ctx context.Context, client *redis.Client, key, raw string) (bool, error) {
	_, err := client.LPos(ctx, key, raw, redis.LPosArgs{}).Result()
	if errors.Is(err, redis.Nil) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// channelPostClaim é o claim de um job em processamento, com token de
// dono: heartbeat e liberação só tocam o claim se o token for o nosso.
type channelPostClaim struct {
	client *redis.Client
	jobID  string
	token  string
	done   chan struct{}
	once   sync.Once
	// mu serializa beat em andamento com release/queueRelease:
	// beat que começou antes do release não recria o claim
	// depois do HDEL (script com cur == false gravava de novo).
	mu       sync.Mutex
	released bool
}

// Heartbeat assume claim expirado (auditoria A8, como no
// broadcast): job recuperado registra o claim novo em vez de o
// reaper devolver de novo. ARGV: jobID, "token:", "token:unix",
// nowUnix, leaseSegundos.
var channelPostClaimHeartbeatScript = redis.NewScript(`
local cur = redis.call("HGET", KEYS[1], ARGV[1])
if cur == false or string.sub(cur, 1, string.len(ARGV[2])) == ARGV[2] then
  redis.call("HSET", KEYS[1], ARGV[1], ARGV[3])
  return 1
end
local tsStr = string.match(cur, ":(%d+)$")
local ts = nil
if tsStr then ts = tonumber(tsStr) else ts = tonumber(cur) end
if ts == nil or (tonumber(ARGV[4]) - ts) > tonumber(ARGV[5]) then
  redis.call("HSET", KEYS[1], ARGV[1], ARGV[3])
  return 1
end
return 0`)

const channelPostClaimReleaseSrc = `
local cur = redis.call("HGET", KEYS[1], ARGV[1])
if cur and string.sub(cur, 1, string.len(ARGV[2])) == ARGV[2] then
  return redis.call("HDEL", KEYS[1], ARGV[1])
end
return 0`

var channelPostClaimReleaseScript = redis.NewScript(channelPostClaimReleaseSrc)

// startClaimHeartbeat registra o claim do job e renova até release.
// Se esta instância morrer, o heartbeat para e o reaper devolve o job
// para a fila após claimLease. Heartbeat tardio após o release não
// recria o claim: o loop para antes e o script exige o nosso token.
func (q *MessageQueue) startClaimHeartbeat(ctx context.Context, client *redis.Client, jobID string) *channelPostClaim {
	claim := &channelPostClaim{client: client, jobID: jobID, token: newChannelPostJobID(), done: make(chan struct{})}
	beat := func() {
		claim.mu.Lock()
		defer claim.mu.Unlock()
		if claim.released {
			return
		}
		hctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		now := time.Now()
		value := claim.token + ":" + strconv.FormatInt(now.Unix(), 10)
		leaseSecs := int64(q.claimLease / time.Second)
		if leaseSecs < 1 {
			leaseSecs = 1
		}
		if err := channelPostClaimHeartbeatScript.Run(hctx, client, []string{ChannelPostClaimsKey}, jobID, claim.token+":", value, now.Unix(), leaseSecs).Err(); err != nil {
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
		cl.mu.Lock()
		defer cl.mu.Unlock()
		cl.released = true
		close(cl.done)
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = channelPostClaimReleaseScript.Run(rctx, cl.client, []string{ChannelPostClaimsKey}, cl.jobID, cl.token+":").Err()
	})
}

// queueRelease enfileira a liberação do claim num pipeline do
// chamador (finalize/ack num round-trip só). Idempotente como release.
func (cl *channelPostClaim) queueRelease(pipe redis.Pipeliner) {
	cl.once.Do(func() {
		cl.mu.Lock()
		defer cl.mu.Unlock()
		cl.released = true
		close(cl.done)
		// Eval (não EVALSHA): script em pipeline não tem fallback NOSCRIPT.
		pipe.Eval(context.Background(), channelPostClaimReleaseSrc, []string{ChannelPostClaimsKey}, cl.jobID, cl.token+":")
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
		claimID := head.ID
		if claimID == "" {
			claimID = legacyClaimID(raw)
		}
		seenKey := claimID
		seen[seenKey] = true

		expired := false
		claimRaw, err := client.HGet(ctx, ChannelPostClaimsKey, claimID).Result()
		switch {
		case err == nil:
			expired = channelPostClaimExpired(claimRaw, now, q.claimLease)
			q.unclaimedSeen.Delete(seenKey)
		case errors.Is(err, redis.Nil):
			expired = q.unclaimedExpired(seenKey, now)
		default:
			continue // Redis falhou na leitura: não mexe
		}
		if !expired {
			continue
		}
		// Job legado sem ID ganha ID na recuperação (A8).
		rawNew := raw
		if head.ID == "" {
			var job channelPostJob
			if json.Unmarshal([]byte(raw), &job) == nil {
				job.ID = newChannelPostJobID()
				if payload, merr := json.Marshal(job); merr == nil {
					rawNew = string(payload)
				}
			}
		}
		// Move atômico processing -> fila (B3/A7): sem janela em que
		// o job não está em lista nenhuma, claim reconferido no
		// script e só um reaper move.
		leaseSecs := int64(q.claimLease / time.Second)
		if leaseSecs < 1 {
			leaseSecs = 1
		}
		moved, err := moveProcessingToQueueScript.Run(ctx, client,
			[]string{ChannelPostProcessingKey, ChannelPostQueueKey, ChannelPostClaimsKey},
			raw, rawNew, claimID, now.Unix(), leaseSecs).Int64()
		if err != nil {
			logger.ErrorCtx(ctx, "BOT", "ChannelPost: erro ao devolver job abandonado pra fila: %v", err)
			continue
		}
		if moved == 0 {
			continue // claim reviveu, outro reaper ganhou, ou o job terminou agora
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
	q.cleanupSeen(ctx, client)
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

// cleanupSeen apaga IDs de dedup velhos (>7 dias) no máximo 1x/hora.
func (q *MessageQueue) cleanupSeen(ctx context.Context, client *redis.Client) {
	q.seenMu.Lock()
	if time.Since(q.lastSeenCleanup) < time.Hour {
		q.seenMu.Unlock()
		return
	}
	q.lastSeenCleanup = time.Now()
	q.seenMu.Unlock()

	cutoff := time.Now().Add(-7 * 24 * time.Hour).Unix()
	iter := client.HScan(ctx, ChannelPostSeenKey, 0, "", 500).Iterator()
	for iter.Next(ctx) {
		id := iter.Val()
		if !iter.Next(ctx) {
			break
		}
		if ts, err := strconv.ParseInt(iter.Val(), 10, 64); err == nil && ts < cutoff {
			_ = client.HDel(ctx, ChannelPostSeenKey, id).Err()
		}
	}
}

// cleanupLocalState encolhe os sync.Map históricos: lastProcess velho
// não espaça mais nada e mutex de canal ocioso pode ser recriado.
func (q *MessageQueue) cleanupLocalState(now time.Time) {
	q.lastProcess.Range(func(key, value any) bool {
		if ts, ok := value.(time.Time); ok && now.Sub(ts) > time.Hour {
			q.lastProcess.Delete(key)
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
	// Teto de iterações: cabeça mudando sem parar (replay
	// concorrente) não vira loop infinito.
	for i, guard := 0, 0; i < limit && guard < limit*3+10; i, guard = i+1, guard+1 {
		raw, err := client.LIndex(ctx, ChannelPostDeadKey, 0).Result()
		if errors.Is(err, redis.Nil) {
			break
		}
		if err != nil {
			return replayed, err
		}
		var job channelPostJob
		payload := ""
		if err := json.Unmarshal([]byte(raw), &job); err != nil {
			logger.WarnCtx(ctx, "BOT", "ChannelPost: dead-letter ilegível descartada no replay: %v", err)
		} else if job.InvalidRaw != "" {
			logger.WarnCtx(ctx, "BOT", "ChannelPost: dead-letter de job inválido descartada no replay: %s", job.LastError)
		} else {
			job.ID = newChannelPostJobID()
			job.Attempts = 0
			// LastError/FailedAt anteriores preservados até o
			// próximo desfecho sobrescrever.
			job.EnqueuedAt = time.Now().UTC()
			rawNew, merr := json.Marshal(job)
			if merr != nil {
				continue
			}
			payload = string(rawNew)
		}
		moved, err := replayDeadScript.Run(ctx, client,
			[]string{ChannelPostDeadKey, ChannelPostQueueKey}, raw, payload).Int64()
		if err != nil {
			if payload != "" {
				if found, verr := listContains(ctx, client, ChannelPostQueueKey, payload); verr == nil && found {
					replayed++
					continue
				}
			}
			return replayed, err
		}
		if moved == 0 {
			i-- // cabeça mudou (replay concorrente)
			continue
		}
		if payload != "" {
			replayed++
		}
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

// runWithChannelLock executa o job sob o lock distribuído do canal
// (a serialização local é da lane FIFO). Sucesso/skip finaliza
// ack+claim+lock num pipeline só ainda sob o lock; falha libera só o
// lock e o retry/dead-letter acontece fora, como antes.
func (q *MessageQueue) runWithChannelLock(ctx context.Context, client *redis.Client, job channelPostJob, claim *channelPostClaim, timings *jobTimings) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic no job do canal %d: %v", job.channelID(), r)
		}
	}()

	channelID := job.channelID()
	if channelID == 0 {
		releaseSem := q.acquireExecSem()
		defer releaseSem()
		execStart := time.Now()
		err = q.executor()(ctx, job)
		timings.execute = time.Since(execStart)
		if err == nil || errors.Is(err, errSkipJob) {
			q.finalizeSuccess(ctx, client, rawFromCtx(ctx), claim, nil, timings)
		}
		return err
	}

	// Lock distribuído × semáforo global sem segurar um esperando
	// o outro por tempo longo: semáforo primeiro e lock com espera
	// curta; se o lock está com outra instância, solta o semáforo,
	// espera o lock e só então pega o semáforo de novo. Antes o
	// lock era segurado durante toda a espera pelo semáforo (e o
	// spacing já reservado), travando o canal nas outras
	// instâncias; na ordem inversa, a espera de lock de até
	// channelLockMaxWait famintava os outros canais.
	distLock, releaseSem := q.acquireLockAndSem(ctx, client, channelID, timings)
	defer releaseSem()

	spacingStart := time.Now()
	q.applyChannelSpacing(ctx, client, channelID)
	timings.spacing = time.Since(spacingStart)

	execStart := time.Now()
	err = q.executor()(ctx, job)
	timings.execute = time.Since(execStart)

	if err == nil || errors.Is(err, errSkipJob) {
		q.finalizeSuccess(ctx, client, rawFromCtx(ctx), claim, distLock, timings)
	} else if distLock != nil {
		releaseStart := time.Now()
		releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		if rerr := distLock.Release(releaseCtx); rerr != nil {
			logger.WarnCtx(ctx, "BOT", "ChannelPost: erro ao liberar lock do canal %d: %v", channelID, rerr)
		}
		cancel()
		if distLock.Lost() {
			logger.WarnCtx(ctx, "BOT", "ChannelPost: lock do canal %d foi perdido durante o job (TTL expirou)", channelID)
		}
		timings.lockRelease = time.Since(releaseStart)
	}
	return err
}

// acquireExecSem pega um slot do teto global de execuções e
// devolve a liberação (no-op se o semáforo não foi montado).
func (q *MessageQueue) acquireExecSem() func() {
	if q.execSem == nil {
		return func() {}
	}
	q.execSem <- struct{}{}
	return func() { <-q.execSem }
}

type rawJobKey struct{}

func rawFromCtx(ctx context.Context) string {
	if raw, ok := ctx.Value(rawJobKey{}).(string); ok {
		return raw
	}
	return ""
}

// applyChannelSpacing mantém o intervalo mínimo entre jobs do canal.
// Com Redis, reserva o slot num script Lua de um round-trip só
// (antes GET+SET sequenciais); sem, cai para o registro local.
func (q *MessageQueue) applyChannelSpacing(ctx context.Context, client *redis.Client, channelID int64) {
	if client != nil {
		key := fmt.Sprintf("channelpost:last:%d:v1", channelID)
		waitMs, err := channelSpacingScript.Run(ctx, client, []string{key}, channelSpacing.Milliseconds()).Int64()
		if err == nil {
			if waitMs > 0 {
				sleepCtx(ctx, time.Duration(waitMs)*time.Millisecond)
			}
			return
		}
		// Redis falhou no script: cai para o spacing local abaixo.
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
		return fmt.Errorf("channelpost: job sem canal (descartado): %w", errSkipJob)
	}

	jobCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	jobCtx = logger.WithUpdateID(jobCtx, int64(job.Update.UpdateID))

	reloadStart := time.Now()
	channel, err := deps.ChannelService.GetChannelWithRelations(jobCtx, channelID)
	if t := timingsFromCtx(ctx); t != nil {
		t.reload = time.Since(reloadStart)
	}
	if err != nil {
		return fmt.Errorf("recarregar canal %d: %w", channelID, err)
	}
	permissions := GetPermissionManager().CheckPermissions(channel, job.MessageType)
	if !permissions.CanEdit && !permissions.CanAddButtons {
		logger.BotCtx(jobCtx, "⏭️ Sem permissões de Edição ou Botões para o canal %d (execução)", channelID)
		return fmt.Errorf("channelpost: sem permissões de edição/botões no canal %d (descartado): %w", channelID, errSkipJob)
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

// channelLockShortWait é a espera pelo lock distribuído segurando
// slot do semáforo global; passou disso, solta o slot e espera o
// lock sem famintar os outros canais.
const channelLockShortWait = 2 * time.Second

// acquireLockAndSem pega semáforo global + lock distribuído do
// canal sem segurar um esperando o outro por tempo longo (ver
// runWithChannelLock). Fail-open do lock como antes: Redis fora
// ou espera esgotada executa só com a lane local, com métrica.
func (q *MessageQueue) acquireLockAndSem(ctx context.Context, client *redis.Client, channelID int64, timings *jobTimings) (*cache.DistLock, func()) {
	releaseSem := q.acquireExecSem()
	if client == nil {
		return nil, releaseSem
	}
	lockKey := fmt.Sprintf("channelpost:lock:%d:v1", channelID)
	waitStart := time.Now()
	lock, acquired, lockErr := cache.AcquireDistLockWithClient(ctx, client, lockKey, channelLockTTL, channelLockShortWait)
	if lockErr == nil && !acquired {
		// Lock com outra instância: solta o semáforo enquanto
		// espera o lock de verdade.
		releaseSem()
		lock, acquired, lockErr = cache.AcquireDistLockWithClient(ctx, client, lockKey, channelLockTTL, channelLockMaxWait)
		releaseSem = q.acquireExecSem()
	}
	timings.distWait = time.Since(waitStart)
	switch {
	case lockErr != nil:
		metrics.Inc("channelpost_lock_fail_open_total", "Jobs executados sem lock distribuido de canal (Redis fora ou espera esgotada).", nil)
		logger.WarnCtx(ctx, "BOT", "ChannelPost: lock distribuído do canal %d indisponível (%v), seguindo com lane local", channelID, lockErr)
		return nil, releaseSem
	case !acquired:
		metrics.Inc("channelpost_lock_fail_open_total", "Jobs executados sem lock distribuido de canal (Redis fora ou espera esgotada).", nil)
		logger.WarnCtx(ctx, "BOT", "ChannelPost: espera pelo lock do canal %d esgotada, seguindo sem lock distribuído", channelID)
		return nil, releaseSem
	default:
		return lock, releaseSem
	}
}
