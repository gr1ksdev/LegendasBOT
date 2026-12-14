package channelpost

import (
	"fmt"
	"sync"
	"time"

	dbmodels "github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/mymmrac/telego"
)

// Estado local do separador (auditoria Pacote 2): o anti-loop não
// descarta mais qualquer post legítimo até 3s após o separador — só
// ignora o post que É o separador (ID da mensagem que enviamos, ou
// conteúdo idêntico ao separador dentro da janela). Os mapas expiram:
// canal histórico não fica para sempre na memória.

const (
	separatorStateTTL    = 10 * time.Minute
	separatorContentWin  = 10 * time.Second
	separatorRateLimit   = 3 * time.Second
	maxTrackedSeparators = 4096
)

var (
	// botSeparatorMessageIDs: "channelID:messageID" -> expiração.
	botSeparatorMessageIDs sync.Map
	separatorStateMu       sync.Mutex
)

func recordSeparatorSent(channelID int64, messageID int, now time.Time) {
	BotLastSeparatorSent.Store(channelID, now)
	if messageID != 0 {
		botSeparatorMessageIDs.Store(fmt.Sprintf("%d:%d", channelID, messageID), now.Add(separatorStateTTL))
	}
	pruneSeparatorState(now)
}

func separatorSentRecently(channelID int64, now time.Time, window time.Duration) bool {
	if lastTime, ok := BotLastSeparatorSent.Load(channelID); ok {
		return now.Sub(lastTime.(time.Time)) < window
	}
	return false
}

// isBotSeparatorPost diz se o post é o separador que o próprio bot
// acabou de enviar. channel pode ser nil (check só por ID).
func isBotSeparatorPost(post *telego.Message, channel *dbmodels.Channel, now time.Time) bool {
	if post == nil {
		return false
	}
	if expiry, ok := botSeparatorMessageIDs.Load(fmt.Sprintf("%d:%d", post.Chat.ID, post.MessageID)); ok {
		if now.Before(expiry.(time.Time)) {
			return true
		}
		botSeparatorMessageIDs.Delete(fmt.Sprintf("%d:%d", post.Chat.ID, post.MessageID))
	}
	if channel == nil || channel.Separator == nil {
		return false
	}
	if !separatorSentRecently(post.Chat.ID, now, separatorContentWin) {
		return false
	}
	sep := channel.Separator
	switch {
	case sep.Type == "custom_emoji":
		return sep.EmojiText != "" && post.Text == sep.EmojiText
	default: // sticker
		return sep.SeparatorID != "" && post.Sticker != nil && post.Sticker.FileID == sep.SeparatorID
	}
}

// pruneSeparatorState apaga entradas expiradas dos dois mapas. Roda
// no envio do separador (barato e sem goroutine nova); o teto de IDs
// rastreados protege contra crescimento patológico.
func pruneSeparatorState(now time.Time) {
	separatorStateMu.Lock()
	defer separatorStateMu.Unlock()
	BotLastSeparatorSent.Range(func(key, value any) bool {
		if ts, ok := value.(time.Time); ok && now.Sub(ts) > separatorStateTTL {
			BotLastSeparatorSent.Delete(key)
		}
		return true
	})
	count := 0
	botSeparatorMessageIDs.Range(func(key, value any) bool {
		count++
		if expiry, ok := value.(time.Time); ok && now.After(expiry) {
			botSeparatorMessageIDs.Delete(key)
			count--
		}
		return true
	})
	if count > maxTrackedSeparators {
		// Estouro improvável: zera o rastreio por ID (o check por
		// conteúdo+janela continua protegendo o loop).
		botSeparatorMessageIDs.Range(func(key, _ any) bool {
			botSeparatorMessageIDs.Delete(key)
			return true
		})
	}
}
