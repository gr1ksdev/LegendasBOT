package channelpost

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/cache"
	dbmodels "github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/mymmrac/telego"
	"github.com/redis/go-redis/v9"
)

// Estado por canal: quando recebeu !newpack e está aguardando sticker.
// Frente D4: o estado vive no Redis (TTL de 1h) para o comando e o
// sticker poderem cair em instâncias diferentes; o mapa local é
// fallback/cache quando o Redis está fora (comportamento anterior).
// A expiração em 1h é a única mudança: antes o estado esperava para
// sempre; na prática o sticker vem em segundos.
type newPackState struct {
	WaitingForSticker bool `json:"waiting_for_sticker"`
	MessageID         int  `json:"message_id"`
}

const newPackStateTTL = time.Hour

type newPackLocalEntry struct {
	state     newPackState
	expiresAt time.Time
}

type newPackStore struct {
	clientFn func() *redis.Client
	local    sync.Map // map[int64]newPackLocalEntry (expira como o Redis)
}

var globalNewPackStore = &newPackStore{clientFn: cache.GetRedisClient}

func newPackKey(channelID int64) string {
	return fmt.Sprintf("newpack:waiting:%d:v1", channelID)
}

func (s *newPackStore) store(ctx context.Context, channelID int64, state newPackState) {
	s.local.Store(channelID, newPackLocalEntry{state: state, expiresAt: time.Now().Add(newPackStateTTL)})
	s.pruneLocal()
	if client := s.clientFn(); client != nil {
		if raw, err := json.Marshal(state); err == nil {
			if err := client.Set(ctx, newPackKey(channelID), raw, newPackStateTTL).Err(); err != nil {
				logger.WarnCtx(ctx, "BOT", "NewPack: erro ao gravar estado no Redis (canal %d): %v", channelID, err)
			}
		}
	}
}

func (s *newPackStore) load(ctx context.Context, channelID int64) (newPackState, bool) {
	if client := s.clientFn(); client != nil {
		raw, err := client.Get(ctx, newPackKey(channelID)).Result()
		if err == nil {
			var state newPackState
			if json.Unmarshal([]byte(raw), &state) == nil {
				s.local.Store(channelID, newPackLocalEntry{state: state, expiresAt: time.Now().Add(newPackStateTTL)})
				return state, true
			}
		}
		if errors.Is(err, redis.Nil) {
			// Redis acessível e sem estado: ele é a autoridade (outra
			// instância pode ter concluído/apagado). O cache local não
			// pode ressuscitar estado apagado.
			s.local.Delete(channelID)
			return newPackState{}, false
		}
		// Erro de conexão: cai para o estado local.
	}
	v, ok := s.local.Load(channelID)
	if !ok {
		return newPackState{}, false
	}
	entry := v.(newPackLocalEntry)
	if time.Now().After(entry.expiresAt) {
		s.local.Delete(channelID)
		return newPackState{}, false
	}
	return entry.state, true
}

// pruneLocal apaga estados locais expirados (o mapa não guarda canal
// histórico para sempre quando o Redis está fora).
func (s *newPackStore) pruneLocal() {
	now := time.Now()
	s.local.Range(func(key, value any) bool {
		if entry, ok := value.(newPackLocalEntry); ok && now.After(entry.expiresAt) {
			s.local.Delete(key)
		}
		return true
	})
}

func (s *newPackStore) delete(ctx context.Context, channelID int64) {
	s.local.Delete(channelID)
	if client := s.clientFn(); client != nil {
		_ = client.Del(ctx, newPackKey(channelID)).Err()
	}
}

var cmdNewPackRegex = regexp.MustCompile(`^[!/]newpack(?:\s|$)`)

func TryHandleNewPackTelego(ctx context.Context, b *telego.Bot, channel dbmodels.Channel, post telego.Message) (handled bool, err error) {
	channelID := post.Chat.ID

	if post.Text != "" && cmdNewPackRegex.MatchString(strings.TrimSpace(post.Text)) {
		globalNewPackStore.store(ctx, channelID, newPackState{
			WaitingForSticker: true,
			MessageID:         post.MessageID,
		})

		_, err := b.EditMessageText(ctx, &telego.EditMessageTextParams{
			ChatID:    telego.ChatID{ID: channelID},
			MessageID: post.MessageID,
			Text:      "Envie-me um sticker do seu pack...",
		})
		if err != nil {
			logger.ErrorCtx(ctx, "BOT", "falha ao solicitar sticker newpack: %v", err)
			globalNewPackStore.delete(ctx, channelID)
			return true, err
		}
		return true, nil
	}

	if post.Sticker != nil {
		state, ok := globalNewPackStore.load(ctx, channelID)
		if !ok {
			return false, nil
		}
		if !state.WaitingForSticker {
			return false, nil
		}

		setName := post.Sticker.SetName
		if strings.TrimSpace(setName) == "" {
			_, _ = b.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: telego.ChatID{ID: channelID},
				Text:   "Sticker não faz parte de um pack público.",
			})
			globalNewPackStore.delete(ctx, channelID)
			return true, nil
		}

		pack, err := b.GetStickerSet(ctx, &telego.GetStickerSetParams{
			Name: setName,
		})
		if err != nil {
			globalNewPackStore.delete(ctx, channelID)
			return true, err
		}

		packURL := fmt.Sprintf("https://t.me/addstickers/%s", setName)

		title := strings.TrimSpace(pack.Title)
		if title == "" {
			title = "Meu Pack"
		}
		link := fmt.Sprintf("https://t.me/addstickers/%s", setName)

		tpl := channel.NewPackCaption
		if strings.TrimSpace(tpl) == "" {
			tpl = "$titulo\n$link"
		}

		stickerCount := len(pack.Stickers)
		caption := renderNewPackTemplate(tpl, title, link, stickerCount)
		captionHTML := renderNewPackHTML(caption)
		messageButtons := newPackButtonEnabled(channel.NewPackMessageButtons)
		stickerButtons := newPackButtonEnabled(channel.NewPackStickerButtons)
		messagePosition := newPackMessagePosition(channel.NewPackMessagePosition)
		replyToSticker := newPackReplyToSticker(channel.NewPackReplyToSticker) && messagePosition == "below"

		logger.BotCtx(ctx, "🧩 NewPack canal=%d set=%s title=%q stickers=%d msgButton=%v stickerButton=%v position=%s replySticker=%v", channelID, setName, title, stickerCount, messageButtons, stickerButtons, messagePosition, replyToSticker)
		logger.BotCtx(ctx, "🧩 NewPack template bruto: %q", tpl)
		logger.BotCtx(ctx, "🧩 NewPack caption renderizada: %q", caption)
		logger.BotCtx(ctx, "🧩 NewPack HTML final: %q", captionHTML)

		pm := GetPermissionManager()
		perms := pm.CheckPermissions(&channel, MessageTypeText)
		disableLP := !perms.CanUseLinkPreview
		logger.BotCtx(ctx, "🧩 NewPack link preview habilitado=%v", !disableLP)

		kb := telego.InlineKeyboardMarkup{
			InlineKeyboard: [][]telego.InlineKeyboardButton{
				{
					{Text: title, URL: packURL},
				},
			},
		}

		if messagePosition == "below" {
			sendParams := telego.SendMessageParams{
				ChatID:    telego.ChatID{ID: channelID},
				Text:      captionHTML,
				ParseMode: telego.ModeHTML,
			}
			if disableLP {
				sendParams.LinkPreviewOptions = &telego.LinkPreviewOptions{IsDisabled: true}
			}
			if messageButtons {
				sendParams.ReplyMarkup = &kb
			}
			if replyToSticker {
				sendParams.ReplyParameters = &telego.ReplyParameters{MessageID: post.MessageID, AllowSendingWithoutReply: true}
			}

			if _, err = b.SendMessage(ctx, &sendParams); err != nil {
				logger.ErrorCtx(ctx, "BOT", "falha ao enviar mensagem newpack abaixo: %v | html=%q", err, captionHTML)
				globalNewPackStore.delete(ctx, channelID)
				return true, err
			}

			if err := b.DeleteMessage(ctx, &telego.DeleteMessageParams{ChatID: telego.ChatID{ID: channelID}, MessageID: state.MessageID}); err != nil {
				logger.ErrorCtx(ctx, "BOT", "falha ao apagar mensagem de espera newpack: %v", err)
			}
		} else {
			editParams := telego.EditMessageTextParams{
				ChatID:    telego.ChatID{ID: channelID},
				MessageID: state.MessageID,
				Text:      captionHTML,
				ParseMode: telego.ModeHTML,
			}
			if disableLP {
				editParams.LinkPreviewOptions = &telego.LinkPreviewOptions{IsDisabled: true}
			}
			if messageButtons {
				editParams.ReplyMarkup = &kb
			}

			if _, err = b.EditMessageText(ctx, &editParams); err != nil {
				logger.ErrorCtx(ctx, "BOT", "falha ao editar mensagem newpack: %v | html=%q", err, captionHTML)
				globalNewPackStore.delete(ctx, channelID)
				return true, err
			}
		}

		if stickerButtons {
			_, err = b.EditMessageReplyMarkup(ctx, &telego.EditMessageReplyMarkupParams{
				ChatID:      telego.ChatID{ID: channelID},
				MessageID:   post.MessageID,
				ReplyMarkup: &kb,
			})

			if err != nil {
				logger.ErrorCtx(ctx, "BOT", "falha ao editar reply markup newpack: %v", err)
			}
		}

		if channel.Separator != nil && channel.Separator.SeparatorID != "" {
			_, _ = b.SendSticker(ctx, &telego.SendStickerParams{
				ChatID:  telego.ChatID{ID: channelID},
				Sticker: telego.InputFile{FileID: channel.Separator.SeparatorID},
			})
		}

		globalNewPackStore.delete(ctx, channelID)
		return true, nil
	}

	return false, nil
}

func newPackButtonEnabled(value *bool) bool {
	if value == nil {
		return true
	}
	return *value
}

func newPackMessagePosition(value *string) string {
	if value == nil || *value != "below" {
		return "above"
	}
	return "below"
}

func newPackReplyToSticker(value *bool) bool {
	if value == nil {
		return false
	}
	return *value
}

func renderNewPackTemplate(tpl, title, link string, stickerCount int) string {
	count := fmt.Sprintf("%d", stickerCount)
	res := strings.ReplaceAll(tpl, "$titulo", title)
	res = strings.ReplaceAll(res, "$title", title)
	res = strings.ReplaceAll(res, "$name", title)
	res = strings.ReplaceAll(res, "$link", link)
	res = strings.ReplaceAll(res, "$count", count)
	res = strings.ReplaceAll(res, "$total", count)
	res = strings.ReplaceAll(res, "$stickers", count)
	return res
}

func renderNewPackHTML(text string) string {
	if text == "" {
		return ""
	}

	res := html.EscapeString(text)
	linkRegex := regexp.MustCompile(`\[(.*?)\]\((.*?)\)`)
	links := make([]string, 0)
	res = linkRegex.ReplaceAllStringFunc(res, func(m string) string {
		matches := linkRegex.FindStringSubmatch(m)
		if len(matches) != 3 {
			return m
		}

		label := matches[1]
		url := strings.TrimSpace(matches[2])
		if url == "" {
			return m
		}
		if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "tg://") {
			url = "https://" + url
		}

		token := fmt.Sprintf("NEWPACKLINKTOKEN%d", len(links))
		links = append(links, fmt.Sprintf(`<a href="%s">%s</a>`, url, label))
		return token
	})

	boldRegex := regexp.MustCompile(`\*([^\*\n]+)\*`)
	res = boldRegex.ReplaceAllString(res, "<b>$1</b>")

	italicRegex := regexp.MustCompile(`_([^_\n]+)_`)
	res = italicRegex.ReplaceAllString(res, "<i>$1</i>")

	codeRegex := regexp.MustCompile("`([^`\\n]+)`")
	res = codeRegex.ReplaceAllString(res, "<code>$1</code>")

	for i, link := range links {
		res = strings.ReplaceAll(res, fmt.Sprintf("NEWPACKLINKTOKEN%d", i), link)
	}

	return res
}
