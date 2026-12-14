package channelpost

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/mymmrac/telego"
	"github.com/redis/go-redis/v9"
)

// setupMediaGroupTest troca os globais (cliente Redis, fila, debounce)
// por versões de teste e restaura ao final. Não usar t.Parallel.
func setupMediaGroupTest(t *testing.T) *redis.Client {
	t.Helper()
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis: %v", err)
	}
	t.Cleanup(mr.Close)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })

	oldClientFn := mediaGroupRedisClientFn
	oldQueue := messageQueue
	oldDebounce := mediaGroupDebounce
	oldPoll := mediaGroupPollInterval
	mediaGroupRedisClientFn = func() *redis.Client { return client }
	messageQueue = newMessageQueueWithClient(client)
	mediaGroupDebounce = func(int) time.Duration { return 30 * time.Millisecond }
	mediaGroupPollInterval = 10 * time.Millisecond
	t.Cleanup(func() {
		mediaGroupRedisClientFn = oldClientFn
		messageQueue = oldQueue
		mediaGroupDebounce = oldDebounce
		mediaGroupPollInterval = oldPoll
	})
	return client
}

func mediaGroupUpdate(channelID int64, messageID int, groupID string) telego.Update {
	return telego.Update{
		UpdateID: messageID,
		ChannelPost: &telego.Message{
			MessageID:    messageID,
			Chat:         telego.Chat{ID: channelID, Type: "channel"},
			MediaGroupID: groupID,
		},
	}
}

func TestMediaGroupRedisAccumulateAndFlushOnce(t *testing.T) {
	client := setupMediaGroupTest(t)
	ctx := context.Background()
	groupID := "album-1"

	// Mensagens chegando "em instâncias diferentes" (appends separados,
	// fora de ordem) acumulam no mesmo grupo.
	for _, messageID := range []int{12, 10, 11} {
		_, accumulated, err := appendMediaGroupRedis(ctx, groupID,
			MediaMessageTelego{MessageID: messageID, FileID: "f"},
			mediaGroupContext{Update: mediaGroupUpdate(-3001, messageID, groupID), MessageType: MessageTypePhoto})
		if err != nil || !accumulated {
			t.Fatalf("append %d: accumulated=%v err=%v", messageID, accumulated, err)
		}
		scheduleMediaGroupFlush(groupID)
	}

	// Um único job de execução, mensagens ordenadas por ID.
	waitForQueue(t, "job do álbum enfileirado", func() bool {
		n, _ := client.LLen(ctx, ChannelPostQueueKey).Result()
		return n == 1
	})
	raw, err := client.LIndex(ctx, ChannelPostQueueKey, 0).Result()
	if err != nil {
		t.Fatalf("lindex: %v", err)
	}
	var job channelPostJob
	if err := json.Unmarshal([]byte(raw), &job); err != nil {
		t.Fatalf("job json: %v", err)
	}
	if !job.IsMediaGroup || job.MediaGroupID != groupID || len(job.GroupMessages) != 3 {
		t.Fatalf("job do álbum inesperado: %+v", job)
	}
	for i, want := range []int{10, 11, 12} {
		if job.GroupMessages[i].MessageID != want {
			t.Fatalf("ordem das mensagens = %+v, want IDs 10,11,12", job.GroupMessages)
		}
	}
	if job.channelID() != -3001 || job.MessageType != MessageTypePhoto {
		t.Fatalf("contexto do job inesperado: %+v", job)
	}

	// Grupo processado não aceita mensagem tardia nem gera outro job.
	_, accumulated, err := appendMediaGroupRedis(ctx, groupID,
		MediaMessageTelego{MessageID: 13, FileID: "f"},
		mediaGroupContext{Update: mediaGroupUpdate(-3001, 13, groupID), MessageType: MessageTypePhoto})
	if err != nil || accumulated {
		t.Fatalf("append após flush: accumulated=%v err=%v", accumulated, err)
	}
	time.Sleep(150 * time.Millisecond)
	if n, _ := client.LLen(ctx, ChannelPostQueueKey).Result(); n != 1 {
		t.Fatalf("jobs na fila = %d, want 1 (flush único)", n)
	}
	if n, _ := client.LLen(ctx, mediaGroupMsgsKey(groupID)).Result(); n != 0 {
		t.Fatalf("acúmulo não limpo: %d", n)
	}
}

func TestMediaGroupRedisUnavailableFallsBack(t *testing.T) {
	setupMediaGroupTest(t)
	mediaGroupRedisClientFn = func() *redis.Client { return nil }

	_, _, err := appendMediaGroupRedis(context.Background(), "album-x",
		MediaMessageTelego{MessageID: 1},
		mediaGroupContext{Update: mediaGroupUpdate(-3002, 1, "album-x"), MessageType: MessageTypePhoto})
	if err == nil {
		t.Fatal("sem Redis, append deveria retornar erro para o fallback local")
	}
}

func TestNewPackStoreSharedAcrossInstances(t *testing.T) {
	client := setupMediaGroupTest(t)
	ctx := context.Background()

	// Duas "instâncias": stores distintos, mesmo Redis.
	instanceA := &newPackStore{clientFn: func() *redis.Client { return client }}
	instanceB := &newPackStore{clientFn: func() *redis.Client { return client }}

	instanceA.store(ctx, -4001, newPackState{WaitingForSticker: true, MessageID: 77})
	state, ok := instanceB.load(ctx, -4001)
	if !ok || !state.WaitingForSticker || state.MessageID != 77 {
		t.Fatalf("instância B não viu o estado: %+v ok=%v", state, ok)
	}
	instanceB.delete(ctx, -4001)
	if _, ok := instanceA.load(ctx, -4001); ok {
		t.Fatal("estado deveria ter sido apagado para as duas instâncias")
	}
}

func TestNewPackStoreLocalFallbackWithoutRedis(t *testing.T) {
	store := &newPackStore{clientFn: func() *redis.Client { return nil }, local: sync.Map{}}
	ctx := context.Background()

	store.store(ctx, -4002, newPackState{WaitingForSticker: true, MessageID: 5})
	state, ok := store.load(ctx, -4002)
	if !ok || state.MessageID != 5 {
		t.Fatalf("fallback local: %+v ok=%v", state, ok)
	}
	store.delete(ctx, -4002)
	if _, ok := store.load(ctx, -4002); ok {
		t.Fatal("fallback local não apagou")
	}
}

// Fila cheia no flush: o álbum volta para a lista (não é marcado
// processado nem perdido) e fecha quando a fila drena.
func TestMediaGroupFlushRestoresWhenQueueFull(t *testing.T) {
	client := setupMediaGroupTest(t)
	ctx := context.Background()
	groupID := "album-cheio"

	pipe := client.Pipeline()
	for i := 0; i < channelPostQueueCap; i++ {
		pipe.RPush(ctx, ChannelPostQueueKey, "{}")
	}
	if _, err := pipe.Exec(ctx); err != nil {
		t.Fatalf("encher fila: %v", err)
	}

	for _, messageID := range []int{20, 21} {
		_, accumulated, err := appendMediaGroupRedis(ctx, groupID,
			MediaMessageTelego{MessageID: messageID, FileID: "f"},
			mediaGroupContext{Update: mediaGroupUpdate(-3003, messageID, groupID), MessageType: MessageTypePhoto})
		if err != nil || !accumulated {
			t.Fatalf("append %d: accumulated=%v err=%v", messageID, accumulated, err)
		}
	}
	scheduleMediaGroupFlush(groupID)

	// Flush tenta, fila cheia: mensagens continuam acumuladas e o
	// grupo não é marcado processado.
	time.Sleep(400 * time.Millisecond)
	if n, _ := client.LLen(ctx, mediaGroupMsgsKey(groupID)).Result(); n != 2 {
		t.Fatalf("álbum deveria ter voltado para a lista, msgs=%d", n)
	}
	if done, _ := client.Exists(ctx, mediaGroupDoneKey(groupID)).Result(); done != 0 {
		t.Fatal("grupo marcado processado sem enfileirar")
	}

	// Drena a fila: o loop retenta e fecha o álbum.
	if err := client.Del(ctx, ChannelPostQueueKey).Err(); err != nil {
		t.Fatalf("drenar fila: %v", err)
	}
	waitForQueue(t, "álbum enfileirado após drenar", func() bool {
		n, _ := client.LLen(ctx, ChannelPostQueueKey).Result()
		return n == 1
	})
	waitForQueue(t, "grupo marcado processado", func() bool {
		done, _ := client.Exists(ctx, mediaGroupDoneKey(groupID)).Result()
		return done > 0
	})
}
