package channelpost

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/mymmrac/telego"
	"github.com/redis/go-redis/v9"
)

// Acúmulo de media groups (álbuns) — Frente D4.
//
// Caminho principal (Redis): as mensagens do álbum são acumuladas numa
// lista compartilhada entre instâncias, com append e flush atômicos via
// Lua (nenhuma mensagem entra depois que o flush reivindica o grupo, e
// só um flush acontece). Um lock distribuído por grupo elege a instância
// que espera o debounce e enfileira o job de execução; as demais só
// acompanham até o grupo ser marcado processado (se a eleita morrer, a
// próxima assume). TTL curto nas chaves de acúmulo; o marcador de
// processado vive CleanupTimeout, como o registro local de antes.
//
// Fallback (Redis fora): acúmulo em memória com timer, exatamente como
// antes — álbuns cujas mensagens caírem em instâncias diferentes com o
// Redis fora podem ser processados em partes; ver
// docs/ESCALA-HORIZONTAL.md.
const (
	mediaGroupAccumTTL     = 2 * time.Minute
	mediaGroupFlushLockTTL = 10 * time.Second
	mediaGroupFlushWindow  = 2 * time.Minute
)

// mediaGroupDebounce é o tempo de silêncio esperado antes de fechar o
// álbum, mesma fórmula do timer local anterior. Variável para testes.
var mediaGroupDebounce = func(count int) time.Duration {
	timeout := time.Duration(800+count*200) * time.Millisecond
	if timeout > 2*time.Second {
		timeout = 2 * time.Second
	}
	return timeout
}

// mediaGroupPollInterval é o intervalo de acompanhamento do flush pelas
// instâncias não eleitas. Variável para testes.
var mediaGroupPollInterval = 250 * time.Millisecond

// mediaGroupRedisClientFn permite injetar cliente em testes.
var mediaGroupRedisClientFn = cache.GetRedisClient

var (
	// Append atômico: não entra mensagem em grupo já processado.
	mediaGroupAppendScript = redis.NewScript(`
if redis.call("EXISTS", KEYS[3]) == 1 then
  return 0
end
redis.call("RPUSH", KEYS[1], ARGV[1])
redis.call("SET", KEYS[2], ARGV[2], "PX", ARGV[3])
redis.call("PEXPIRE", KEYS[1], ARGV[3])
return redis.call("LLEN", KEYS[1])`)

	// Flush atômico: marca processado e retira mensagens+contexto de
	// uma vez; quem perde a corrida recebe false.
	mediaGroupTakeScript = redis.NewScript(`
if redis.call("EXISTS", KEYS[3]) == 1 then
  return false
end
redis.call("SET", KEYS[3], "1", "PX", ARGV[1])
local msgs = redis.call("LRANGE", KEYS[1], 0, -1)
local ctx = redis.call("GET", KEYS[2])
redis.call("DEL", KEYS[1], KEYS[2])
return {ctx, msgs}`)
)

func mediaGroupMsgsKey(groupID string) string { return "mediagroup:" + groupID + ":msgs:v1" }
func mediaGroupCtxKey(groupID string) string  { return "mediagroup:" + groupID + ":ctx:v1" }
func mediaGroupDoneKey(groupID string) string { return "mediagroup:" + groupID + ":processed:v1" }
func mediaGroupLockKey(groupID string) string { return "mediagroup:" + groupID + ":flushlock:v1" }

// mediaGroupContext é o contexto representativo do álbum guardado no
// Redis (update da mensagem mais recente, como o timer local usava o
// pCtx da última mensagem). Canal/permissões são recarregados na
// execução do job (queue.go).
type mediaGroupContext struct {
	Update      telego.Update `json:"update"`
	MessageType MessageType   `json:"message_type"`
}

// appendMediaGroupRedis acumula uma mensagem do álbum no Redis.
// Retorna (count, true, nil) se acumulou, (0, false, nil) se o grupo já
// foi processado, e erro se o Redis está indisponível/falhou (chamador
// cai para o acúmulo local).
func appendMediaGroupRedis(ctx context.Context, groupID string, msg MediaMessageTelego, groupCtx mediaGroupContext) (int64, bool, error) {
	client := mediaGroupRedisClientFn()
	if client == nil {
		return 0, false, cache.ErrRedisUnavailable
	}
	msgRaw, err := json.Marshal(msg)
	if err != nil {
		return 0, false, err
	}
	ctxRaw, err := json.Marshal(groupCtx)
	if err != nil {
		return 0, false, err
	}
	count, err := mediaGroupAppendScript.Run(ctx, client,
		[]string{mediaGroupMsgsKey(groupID), mediaGroupCtxKey(groupID), mediaGroupDoneKey(groupID)},
		msgRaw, ctxRaw, mediaGroupAccumTTL.Milliseconds()).Int64()
	if err != nil {
		return 0, false, err
	}
	if count == 0 {
		return 0, false, nil
	}
	return count, true, nil
}

// scheduleMediaGroupFlush garante que alguma instância feche o álbum
// após o debounce. Cada mensagem acumulada chama; só a eleita pelo lock
// espera e enfileira, as outras acompanham e assumem se ela sumir.
func scheduleMediaGroupFlush(groupID string) {
	go flushMediaGroupLoop(groupID)
}

func flushMediaGroupLoop(groupID string) {
	deadline := time.Now().Add(mediaGroupFlushWindow)
	for time.Now().Before(deadline) {
		client := mediaGroupRedisClientFn()
		if client == nil {
			// Redis caiu no meio do álbum: sem acesso ao acúmulo
			// compartilhado, não há o que fechar daqui. As mensagens
			// expiram pelo TTL; documentado como limitação.
			logger.Warn("BOT", "MediaGroup %s: Redis indisponível durante o acúmulo, flush abortado", groupID)
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		done, err := client.Exists(ctx, mediaGroupDoneKey(groupID)).Result()
		cancel()
		if err == nil && done > 0 {
			return
		}

		lockCtx, lockCancel := context.WithTimeout(context.Background(), 10*time.Second)
		lock, acquired, lockErr := cache.TryAcquireDistLockWithClient(lockCtx, client, mediaGroupLockKey(groupID), mediaGroupFlushLockTTL)
		lockCancel()
		if lockErr != nil {
			logger.Warn("BOT", "MediaGroup %s: erro ao disputar flush (%v), tentando de novo", groupID, lockErr)
			time.Sleep(mediaGroupPollInterval)
			continue
		}
		if !acquired {
			time.Sleep(mediaGroupPollInterval)
			continue
		}
		flushed := flushMediaGroupOnce(client, groupID, deadline)
		releaseCtx, releaseCancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = lock.Release(releaseCtx)
		releaseCancel()
		if flushed {
			return
		}
		// Não fechou (álbum ainda crescendo além da janela ou erro
		// transitório): volta a disputar até o deadline.
		time.Sleep(mediaGroupPollInterval)
	}
	logger.Warn("BOT", "MediaGroup %s: janela de flush esgotada sem fechar o álbum", groupID)
}

// flushMediaGroupOnce, já com o lock de flush, espera o álbum ficar
// quieto pelo debounce e então retira as mensagens e enfileira o job.
// Retorna true se o grupo foi fechado (ou já estava processado).
func flushMediaGroupOnce(client *redis.Client, groupID string, deadline time.Time) bool {
	for time.Now().Before(deadline) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		count, err := client.LLen(ctx, mediaGroupMsgsKey(groupID)).Result()
		cancel()
		if err != nil {
			logger.Warn("BOT", "MediaGroup %s: erro ao contar mensagens (%v)", groupID, err)
			return false
		}
		if count == 0 {
			// Nada acumulado: ou já foi fechado, ou expirou.
			return true
		}
		time.Sleep(mediaGroupDebounce(int(count)))

		ctx, cancel = context.WithTimeout(context.Background(), 10*time.Second)
		stable, err := client.LLen(ctx, mediaGroupMsgsKey(groupID)).Result()
		cancel()
		if err != nil {
			logger.Warn("BOT", "MediaGroup %s: erro ao reconferir mensagens (%v)", groupID, err)
			return false
		}
		if stable != count {
			continue // álbum ainda recebendo mensagens
		}
		return takeAndEnqueueMediaGroup(client, groupID)
	}
	return false
}

func takeAndEnqueueMediaGroup(client *redis.Client, groupID string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := mediaGroupTakeScript.Run(ctx, client,
		[]string{mediaGroupMsgsKey(groupID), mediaGroupCtxKey(groupID), mediaGroupDoneKey(groupID)},
		CleanupTimeout.Milliseconds()).Result()
	if errors.Is(err, redis.Nil) || res == nil {
		return true // outra instância já fechou
	}
	if err != nil {
		logger.Warn("BOT", "MediaGroup %s: erro no flush atômico (%v)", groupID, err)
		return false
	}
	parts, ok := res.([]interface{})
	if !ok || len(parts) != 2 {
		logger.Error("BOT", "MediaGroup %s: resposta inesperada do flush (%T)", groupID, res)
		return true
	}
	ctxRaw, _ := parts[0].(string)
	rawMsgs, _ := parts[1].([]interface{})
	if ctxRaw == "" || len(rawMsgs) == 0 {
		logger.Error("BOT", "MediaGroup %s: contexto/mensagens ausentes no flush, álbum descartado", groupID)
		return true
	}
	var groupCtx mediaGroupContext
	if err := json.Unmarshal([]byte(ctxRaw), &groupCtx); err != nil {
		logger.Error("BOT", "MediaGroup %s: contexto inválido no flush (%v), álbum descartado", groupID, err)
		return true
	}
	msgs := make([]MediaMessageTelego, 0, len(rawMsgs))
	for _, raw := range rawMsgs {
		rawStr, _ := raw.(string)
		var msg MediaMessageTelego
		if err := json.Unmarshal([]byte(rawStr), &msg); err != nil {
			logger.Error("BOT", "MediaGroup %s: mensagem inválida no flush (%v), ignorando", groupID, err)
			continue
		}
		msgs = append(msgs, msg)
	}
	if len(msgs) == 0 {
		return true
	}
	// Ordem do álbum é a ordem dos IDs; mensagens podem ter chegado em
	// instâncias diferentes fora de ordem.
	sort.Slice(msgs, func(i, j int) bool { return msgs[i].MessageID < msgs[j].MessageID })

	logger.Bot("📸 Media group ready Telego: %s (%d messages)", groupID, len(msgs))
	messageQueue.enqueueJob(ctx, channelPostJob{
		Update:        groupCtx.Update,
		MessageType:   groupCtx.MessageType,
		IsMediaGroup:  true,
		MediaGroupID:  groupID,
		GroupMessages: msgs,
	})
	return true
}

// --- Fallback local (Redis fora): comportamento anterior, sem mudança ---

type MediaGroupTelego struct {
	Messages           []MediaMessageTelego
	Processed          bool
	Timer              *time.Timer
	MessageEditAllowed bool
	ChatID             int64
	mu                 sync.Mutex
}

type MediaGroupManagerTelego struct {
	groups          sync.Map // string -> *MediaGroupTelego
	processedGroups sync.Map // string -> ProcessedGroup
}

var globalMediaGroupManagerTelego *MediaGroupManagerTelego
var onceTelego sync.Once

func GetMediaGroupManagerTelego() *MediaGroupManagerTelego {
	onceTelego.Do(func() {
		globalMediaGroupManagerTelego = &MediaGroupManagerTelego{}
		go globalMediaGroupManagerTelego.cleanupRoutine()
	})
	return globalMediaGroupManagerTelego
}

func (mgm *MediaGroupManagerTelego) cleanupRoutine() {
	ticker := time.NewTicker(CleanupTimeout)
	defer ticker.Stop()
	for range ticker.C {
		now := time.Now()
		mgm.processedGroups.Range(func(key, value interface{}) bool {
			if group, ok := value.(ProcessedGroup); ok {
				if now.Sub(group.Timestamp) > CleanupTimeout {
					mgm.processedGroups.Delete(key)
				}
			}
			return true
		})
	}
}

func (mgm *MediaGroupManagerTelego) GetMediaGroup(groupID string) (*MediaGroupTelego, bool) {
	if value, ok := mgm.groups.Load(groupID); ok {
		return value.(*MediaGroupTelego), true
	}
	return nil, false
}

func (mgm *MediaGroupManagerTelego) SetMediaGroup(groupID string, group *MediaGroupTelego) {
	mgm.groups.Store(groupID, group)
}

func (mgm *MediaGroupManagerTelego) DeleteMediaGroup(groupID string) {
	mgm.groups.Delete(groupID)
}

func (mgm *MediaGroupManagerTelego) IsProcessed(groupID string) bool {
	_, exists := mgm.processedGroups.Load(groupID)
	return exists
}

func (mgm *MediaGroupManagerTelego) MarkProcessed(groupID string) {
	mgm.processedGroups.Store(groupID, ProcessedGroup{Timestamp: time.Now()})
}
