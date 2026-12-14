package channelpost

import (
	"context"
	"time"

	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/mymmrac/telego"
)

// StageMediaGroupingTelego acumula as mensagens de um álbum e enfileira
// um único job de execução quando o álbum fecha. Com Redis, o acúmulo é
// compartilhado entre instâncias (media_group_telego.go, Frente D4);
// sem Redis, cai para o acúmulo local com timer de antes.
func StageMediaGroupingTelego(c Deps) StageTelego {
	return func(pCtx *ProcessingContextTelego) error {
		post := pCtx.Update.ChannelPost
		if post.MediaGroupID == "" {
			return nil
		}
		mediaGroupID := post.MediaGroupID
		pCtx.StopPipeline = true

		msg := MediaMessageTelego{
			MessageID:       post.MessageID,
			FileID:          getFileIDTelego(post),
			HasCaption:      post.Caption != "",
			Caption:         post.Caption,
			CaptionEntities: post.CaptionEntities,
		}

		// Caminho compartilhado (Redis).
		appendCtx, cancel := context.WithTimeout(context.WithoutCancel(pCtx.Ctx), 5*time.Second)
		_, accumulated, err := appendMediaGroupRedis(appendCtx, mediaGroupID, msg, mediaGroupContext{
			Update:      pCtx.Update,
			MessageType: pCtx.MessageType,
		})
		cancel()
		if err == nil {
			if accumulated {
				scheduleMediaGroupFlush(mediaGroupID)
			}
			// accumulated == false: grupo já processado, ignora.
			return nil
		}
		logger.WarnCtx(pCtx.Ctx, "BOT", "MediaGroup %s: acúmulo no Redis falhou (%v), usando acúmulo local", mediaGroupID, err)

		// Fallback local: acúmulo atômico por grupo (LoadOrStore) —
		// mensagens paralelas do mesmo álbum não se sobrescrevem.
		mgm := GetMediaGroupManagerTelego()
		group := mgm.GetOrCreateMediaGroup(mediaGroupID, post.Chat.ID)

		group.mu.Lock()
		defer group.mu.Unlock()

		if group.Processed || mgm.IsProcessed(mediaGroupID) {
			return nil
		}

		group.Messages = append(group.Messages, msg)
		group.update = pCtx.Update
		group.messageType = pCtx.MessageType
		group.lastAppend = time.Now()

		if group.Timer != nil {
			group.Timer.Stop()
		}
		timeout := mediaGroupDebounce(len(group.Messages))
		group.Timer = time.AfterFunc(timeout, func() {
			flushLocalMediaGroup(mgm, mediaGroupID, group)
		})

		return nil
	}
}

func getFileIDTelego(post *telego.Message) string {
	if post == nil {
		return ""
	}
	switch {
	case post.Audio != nil:
		return post.Audio.FileID
	case post.Document != nil:
		return post.Document.FileID
	case post.Video != nil:
		return post.Video.FileID
	case post.Animation != nil:
		return post.Animation.FileID
	case post.Photo != nil && len(post.Photo) > 0:
		return post.Photo[len(post.Photo)-1].FileID
	}
	return ""
}

// flushLocalMediaGroup fecha o álbum local. Só marca processado
// DEPOIS do enqueue confirmar; fila cheia agenda retry limitado em
// vez de perder o álbum.
func flushLocalMediaGroup(mgm *MediaGroupManagerTelego, groupID string, group *MediaGroupTelego) {
	group.mu.Lock()
	if group.Processed {
		group.mu.Unlock()
		return
	}
	msgs := append([]MediaMessageTelego(nil), group.Messages...)
	update := group.update
	messageType := group.messageType
	group.mu.Unlock()

	logCtx := logger.WithUpdateID(context.Background(), int64(update.UpdateID))
	logger.BotCtx(logCtx, "📸 Media group ready Telego: %s (%d messages)", groupID, len(msgs))
	enqueued := messageQueue.enqueueJob(context.Background(), channelPostJob{
		Update:        update,
		MessageType:   messageType,
		IsMediaGroup:  true,
		MediaGroupID:  groupID,
		GroupMessages: msgs,
	})

	group.mu.Lock()
	defer group.mu.Unlock()
	if enqueued {
		group.Processed = true
		mgm.MarkProcessed(groupID)
		mgm.DeleteMediaGroup(groupID)
		return
	}
	group.flushTries++
	if group.flushTries > 30 {
		logger.ErrorCtx(logCtx, "BOT", "MediaGroup %s: fila cheia após %d tentativas de flush, álbum descartado", groupID, group.flushTries)
		group.Processed = true
		mgm.MarkProcessed(groupID)
		mgm.DeleteMediaGroup(groupID)
		return
	}
	logger.WarnCtx(logCtx, "BOT", "MediaGroup %s: fila cheia no flush local, retry %d", groupID, group.flushTries)
	group.Timer = time.AfterFunc(2*time.Second, func() {
		flushLocalMediaGroup(mgm, groupID, group)
	})
}
