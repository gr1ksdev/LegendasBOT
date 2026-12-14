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
		logger.Warn("BOT", "MediaGroup %s: acúmulo no Redis falhou (%v), usando acúmulo local", mediaGroupID, err)

		// Fallback local (comportamento anterior).
		mgm := GetMediaGroupManagerTelego()
		group, loaded := mgm.GetMediaGroup(mediaGroupID)
		if !loaded {
			group = &MediaGroupTelego{
				Messages:           make([]MediaMessageTelego, 0, 10),
				Processed:          false,
				MessageEditAllowed: true,
				ChatID:             post.Chat.ID,
			}
			mgm.SetMediaGroup(mediaGroupID, group)
		}

		group.mu.Lock()
		defer group.mu.Unlock()

		if group.Processed || mgm.IsProcessed(mediaGroupID) {
			return nil
		}

		group.Messages = append(group.Messages, msg)

		if group.Timer != nil {
			group.Timer.Stop()
		}

		timeout := mediaGroupDebounce(len(group.Messages))
		group.Timer = time.AfterFunc(timeout, func() {
			group.mu.Lock()
			if group.Processed {
				group.mu.Unlock()
				return
			}
			group.Processed = true
			msgs := group.Messages
			group.mu.Unlock()

			mgm.MarkProcessed(mediaGroupID)
			mgm.DeleteMediaGroup(mediaGroupID)

			logger.Bot("📸 Media group ready Telego: %s (%d messages)", mediaGroupID, len(msgs))

			messageQueue.enqueueJob(context.Background(), channelPostJob{
				Update:        pCtx.Update,
				MessageType:   pCtx.MessageType,
				IsMediaGroup:  true,
				MediaGroupID:  mediaGroupID,
				GroupMessages: msgs,
			})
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
