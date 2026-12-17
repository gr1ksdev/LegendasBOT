package admin

import (
	"fmt"
	"html"
	"strings"
	"sync"

	userModes "github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/pkg/config"
	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
)

func ToggleMaintenceHandlerTelego(app Deps) telegohandler.Handler {
	return func(ctx *telegohandler.Context, update telego.Update) error {
		bot := ctx.Bot()
		if update.Message == nil {
			return nil
		}
		// Tier owner-only (auditoria S1).
		if !app.requireOwner(ctx, update, "toggle_maintenance") {
			return nil
		}

		maintenance, err := app.ServerService.ToggleMaintenance(ctx)
		if err != nil {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ Erro ao alterar o modo de manutenção.",
			})
			return nil
		}

		app.audit(ctx, update, "toggle_maintenance", "server",
			map[string]any{"maintenance": maintenance, "via": "telegram"})

		var msg string
		if maintenance {
			msg = "⚠️ <b>Modo de manutenção ativado</b>\n\nO bot pode ficar temporariamente indisponível."
		} else {
			msg = "✅ <b>Modo de manutenção desativado</b>\n\nO bot voltou a funcionar normalmente."
		}

		_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
			ChatID:    update.Message.Chat.ChatID(),
			Text:      msg,
			ParseMode: telego.ModeHTML,
			ReplyParameters: &telego.ReplyParameters{
				MessageID: update.Message.MessageID,
			},
		})
		return nil
	}
}

func CheckBotAdminHandlerTelego(app Deps) telegohandler.Handler {
	return func(ctx *telegohandler.Context, update telego.Update) error {
		targetBotID := config.AuditTargetBotID
		targetBotUser := config.AuditTargetBotUser
		bot := ctx.Bot()
		if update.Message == nil {
			return nil
		}

		channels, err := app.ChannelService.GetAllChannels(ctx)
		if err != nil {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ Erro ao buscar canais do banco.",
			})
			return nil
		}

		statusMsg, _ := bot.SendMessage(ctx, &telego.SendMessageParams{
			ChatID:    update.Message.Chat.ChatID(),
			Text:      fmt.Sprintf("🔍 Verificando <b>%d</b> canais... Isso pode levar um tempo.", len(channels)),
			ParseMode: telego.ModeHTML,
			ReplyParameters: &telego.ReplyParameters{
				MessageID: update.Message.MessageID,
			},
		})

		type FoundChannel struct {
			OwnerID int64
			Info    string
		}

		var foundChannels []FoundChannel
		var mu sync.Mutex
		count := 0
		unknownCount := 0

		chQueue := make(chan *userModes.Channel, len(channels))
		for i := range channels {
			chQueue <- &channels[i]
		}
		close(chQueue)

		var wg sync.WaitGroup
		numWorkers := 10
		if len(channels) < numWorkers {
			numWorkers = len(channels)
		}

		for i := 0; i < numWorkers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for ch := range chQueue {
					member, err := bot.GetChatMember(ctx, &telego.GetChatMemberParams{
						ChatID: telego.ChatID{ID: ch.ID},
						UserID: targetBotID,
					})

					if err != nil {
						mu.Lock()
						unknownCount++
						mu.Unlock()
					} else {
						status := member.MemberStatus()
						if status == telego.MemberStatusAdministrator || status == telego.MemberStatusCreator {
							info := fmt.Sprintf(
								"<b>Canal:</b> %s\n<b>ID:</b> <code>%d</code>\n<b>Link:</b> %s\n",
								html.EscapeString(ch.Title),
								ch.ID,
								ch.InviteURL,
							)

							mu.Lock()
							foundChannels = append(foundChannels, FoundChannel{
								OwnerID: ch.OwnerID,
								Info:    info,
							})
							count++
							mu.Unlock()
						}
					}
				}
			}()
		}
		wg.Wait()

		unknownNote := ""
		if unknownCount > 0 {
			unknownNote = fmt.Sprintf("\n⚠️ %d canais inconclusivos (erro ao verificar).", unknownCount)
		}
		editStatus := func(text string) {
			if statusMsg == nil {
				_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
					ChatID:    update.Message.Chat.ChatID(),
					Text:      text,
					ParseMode: telego.ModeHTML,
				})
				return
			}
			_, _ = bot.EditMessageText(ctx, &telego.EditMessageTextParams{
				ChatID:    update.Message.Chat.ChatID(),
				MessageID: statusMsg.MessageID,
				Text:      text,
				ParseMode: telego.ModeHTML,
			})
		}

		if count == 0 {
			editStatus(fmt.Sprintf("✅ O bot %s não foi encontrado como admin em nenhum canal.%s", targetBotUser, unknownNote))
			return nil
		}

		// Agrupar por Usuário
		userGroups := make(map[int64][]string)
		var userOrder []int64
		for _, fc := range foundChannels {
			if _, ok := userGroups[fc.OwnerID]; !ok {
				userOrder = append(userOrder, fc.OwnerID)
			}
			userGroups[fc.OwnerID] = append(userGroups[fc.OwnerID], fc.Info)
		}

		editStatus(fmt.Sprintf("🤖 <b>Bot %s encontrado em %d canais!</b>\nListando resultados por usuário:%s", targetBotUser, count, unknownNote))

		for _, ownerID := range userOrder {
			owner, _ := app.UserService.GetUserByID(ctx, ownerID)
			ownerName := "Desconhecido"
			if owner != nil {
				ownerName = owner.FirstName
			}

			var sb strings.Builder
			sb.WriteString(fmt.Sprintf("👤 <b>Dono:</b> <a href='tg://user?id=%d'>%s</a> (<code>%d</code>)\n\n",
				ownerID, html.EscapeString(ownerName), ownerID))

			channelsList := userGroups[ownerID]
			for i, info := range channelsList {
				sb.WriteString(info)
				if i < len(channelsList)-1 {
					sb.WriteString("──────────\n")
				}
			}

			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID:             update.Message.Chat.ChatID(),
				Text:               sb.String(),
				ParseMode:          telego.ModeHTML,
				LinkPreviewOptions: &telego.LinkPreviewOptions{IsDisabled: true},
			})
		}

		return nil
	}
}

func GetMediaIDHandlerTelego(app Deps) telegohandler.Handler {
	return func(ctx *telegohandler.Context, update telego.Update) error {
		bot := ctx.Bot()
		if update.Message == nil {
			return nil
		}

		// Alvo: a mensagem respondida; sem reply, a própria mensagem do
		// comando (ex.: "/getid <emoji customizado>").
		target := update.Message.ReplyToMessage
		if target == nil {
			target = update.Message
		}

		var fileID string
		var mediaType string

		switch {
		case len(target.Photo) > 0:
			fileID = target.Photo[len(target.Photo)-1].FileID
			mediaType = "Foto"
		case target.Video != nil:
			fileID = target.Video.FileID
			mediaType = "Vídeo"
		case target.Animation != nil:
			fileID = target.Animation.FileID
			mediaType = "GIF/Animação"
		case target.Audio != nil:
			fileID = target.Audio.FileID
			mediaType = "Áudio"
		case target.Document != nil:
			fileID = target.Document.FileID
			mediaType = "Documento"
		case target.Sticker != nil:
			fileID = target.Sticker.FileID
			mediaType = "Sticker"
		case target.VideoNote != nil:
			fileID = target.VideoNote.FileID
			mediaType = "Video Note"
		case target.Voice != nil:
			fileID = target.Voice.FileID
			mediaType = "Voz"
		}

		// Emojis do alvo e, quando houver reply, também da própria
		// mensagem do comando (deduplicados pela ordem de aparição).
		emojiIDs := customEmojiIDs(target.Entities, target.CaptionEntities,
			update.Message.Entities, update.Message.CaptionEntities)

		if fileID == "" && len(emojiIDs) == 0 {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ Nenhuma mídia ou emoji customizado encontrado. Responda a uma mídia/mensagem com emoji ou envie o /getid junto ao emoji customizado.",
			})
			return nil
		}

		var sb strings.Builder
		if fileID != "" {
			fmt.Fprintf(&sb, "✅ <b>%s detectada!</b>\n\n<code>%s</code>", html.EscapeString(mediaType), html.EscapeString(fileID))
		}
		if len(emojiIDs) > 0 {
			if sb.Len() > 0 {
				sb.WriteString("\n\n")
			}
			if len(emojiIDs) == 1 {
				sb.WriteString("✅ <b>Emoji customizado detectado!</b>\n")
			} else {
				sb.WriteString("✅ <b>Emojis customizados detectados!</b>\n")
			}
			for _, id := range emojiIDs {
				fmt.Fprintf(&sb, "\n<code>%s</code>", html.EscapeString(id))
			}
		}
		msg := sb.String()
		_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
			ChatID:    update.Message.Chat.ChatID(),
			Text:      msg,
			ParseMode: telego.ModeHTML,
			ReplyParameters: &telego.ReplyParameters{
				MessageID: update.Message.MessageID,
			},
		})

		return nil
	}
}

// customEmojiIDs extrai, sem repetir e na ordem de aparição, os IDs dos
// emojis customizados de todos os grupos de entidades informados
// (texto e legenda, por exemplo).
func customEmojiIDs(groups ...[]telego.MessageEntity) []string {
	seen := make(map[string]struct{})
	var ids []string
	for _, entities := range groups {
		for _, e := range entities {
			if e.Type != "custom_emoji" || e.CustomEmojiID == "" {
				continue
			}
			if _, ok := seen[e.CustomEmojiID]; ok {
				continue
			}
			seen[e.CustomEmojiID] = struct{}{}
			ids = append(ids, e.CustomEmojiID)
		}
	}
	return ids
}
