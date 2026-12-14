package admin

import (
	"fmt"
	"html"
	"strconv"
	"strings"

	"github.com/leirbagxis/FreddyBot/internal/core/types"
	"github.com/leirbagxis/FreddyBot/internal/utils"
	"github.com/leirbagxis/FreddyBot/pkg/config"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/leirbagxis/FreddyBot/pkg/miniapp"
	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
)

func GetAllChannelsHandlerTelego(app Deps) telegohandler.Handler {
	return func(ctx *telegohandler.Context, update telego.Update) error {
		const chunkSize = 50
		offset := 0
		bot := ctx.Bot()
		if update.Message == nil {
			return nil
		}

		for {
			channels, total, err := app.ChannelService.GetAllChannelsPaginated(ctx, chunkSize, offset)
			if err != nil {
				_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
					ChatID: update.Message.Chat.ChatID(),
					Text:   "Erro ao buscar canais.",
				})
				return nil
			}

			if len(channels) == 0 {
				if offset == 0 {
					_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
						ChatID: update.Message.Chat.ChatID(),
						Text:   "Nenhum canal encontrado.",
					})
				}
				break
			}

			var sb strings.Builder
			sb.WriteString(fmt.Sprintf("📦 Total de Canais: <b>%d</b>\n<blockquote>Página %d</blockquote>\n",
				total, (offset/chunkSize)+1))

			for _, c := range channels {
				sb.WriteString(fmt.Sprintf(`<a href='%s'>%s</a> - <code>%d</code>`+"\n", c.InviteURL, c.Title, c.ID))
			}

			_, err = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID:             update.Message.Chat.ChatID(),
				Text:               sb.String(),
				ParseMode:          telego.ModeHTML,
				LinkPreviewOptions: &telego.LinkPreviewOptions{IsDisabled: true},
			})
			if err != nil {
				break
			}

			offset += chunkSize
			if int64(offset) >= total {
				break
			}
		}
		return nil
	}
}

func GetInfoChannelHandlerTelego(app Deps) telegohandler.Handler {
	return func(ctx *telegohandler.Context, update telego.Update) error {
		bot := ctx.Bot()
		if update.Message == nil || update.Message.From == nil {
			return nil
		}
		channelIDStr := commandArgs(update.Message.Text, "info")
		channelID, err := strconv.ParseInt(channelIDStr, 10, 64)
		if err != nil {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ ID inválido.",
			})
			return nil
		}

		channel, err := app.ChannelService.GetChannelByID(ctx, channelID)
		if err != nil {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ Canal não encontrado!",
			})
			return nil
		}

		owner, err := app.UserService.GetUserByID(ctx, channel.OwnerID)
		if err != nil {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ Dono não encontrado!",
			})
			return nil
		}

		miniAppURL := miniapp.GenerateMiniAppUrl(fmt.Sprintf("%d", update.Message.From.ID), channelIDStr)
		logsURL := fmt.Sprintf("%s/admin/dash?tab=logs&channelId=%d", strings.TrimRight(config.AppURL, "/"), channel.ID)
		msg := fmt.Sprintf(
			"ID: <code>%d</code>\nCanal: %s\nLink: %s\nDono: <a href='tg://user?id=%d'>%s</a> (<code>%d</code>)",
			channel.ID,
			html.EscapeString(channel.Title),
			html.EscapeString(channel.InviteURL),
			owner.UserId,
			html.EscapeString(owner.FirstName),
			owner.UserId,
		)

		_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
			ChatID:             update.Message.Chat.ChatID(),
			Text:               msg,
			ParseMode:          telego.ModeHTML,
			LinkPreviewOptions: &telego.LinkPreviewOptions{IsDisabled: true},
			ReplyMarkup: &telego.InlineKeyboardMarkup{
				InlineKeyboard: [][]telego.InlineKeyboardButton{
					{
						{
							Text: "Abrir canal na dashboard",
							WebApp: &telego.WebAppInfo{
								URL: miniAppURL,
							},
						},
					},
					{
						{
							Text: "Abrir logs do canal",
							WebApp: &telego.WebAppInfo{
								URL: logsURL,
							},
						},
					},
				},
			},
		})
		return nil
	}
}

func AddChannelCommandHandlerTelego(c Deps) telegohandler.Handler {
	return func(ctx *telegohandler.Context, update telego.Update) error {
		bot := ctx.Bot()
		if update.Message == nil {
			return nil
		}
		// B7: GetMe pode falhar — sem checar, botInfo.Username panicava.
		botInfo, err := bot.GetMe(ctx)
		if err != nil || botInfo == nil {
			logger.ErrorCtx(ctx.Context(), "ADMIN", "Erro ao buscar dados do bot no /add: %v", err)
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ Não foi possível buscar os dados do bot.",
			})
			return nil
		}

		msgText := strings.TrimSpace(update.Message.Text)
		args := strings.SplitN(msgText, " ", 3)
		if len(args) < 3 {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ Uso correto: /add <channel_id> <owner_id>",
			})
			return nil
		}

		channelIDStr := args[1]
		ownerIDStr := args[2]
		channelID, err := strconv.ParseInt(channelIDStr, 10, 64)
		ownerID, err2 := strconv.ParseInt(ownerIDStr, 10, 64)
		if err != nil || err2 != nil {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ IDs inválidos. Certifique-se de que ambos são numéricos.",
			})
			return nil
		}

		existingChannel, _ := c.ChannelService.GetChannelByID(ctx, channelID)
		if existingChannel != nil {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ Canal já existe no banco de dados.",
			})
			return nil
		}

		channelInfo, err := bot.GetChat(ctx, &telego.GetChatParams{ChatID: telego.ChatID{ID: channelID}})
		if err != nil {
			logger.ErrorCtx(ctx.Context(), "ADMIN", "Erro ao buscar canal: %v", err)
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{ChatID: update.Message.Chat.ChatID(), Text: "❌ Erro ao buscar informações do canal."})
			return nil
		}

		ownerInfo, err := bot.GetChat(ctx, &telego.GetChatParams{ChatID: telego.ChatID{ID: ownerID}})
		if err != nil {
			logger.ErrorCtx(ctx.Context(), "ADMIN", "Erro ao buscar usuário: %v", err)
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{ChatID: update.Message.Chat.ChatID(), Text: "❌ Erro ao buscar informações do usuário."})
			return nil
		}

		_ = c.UserService.UpsertUser(ctx, types.UserUpsertInput{
			UserID:    ownerID,
			FirstName: utils.RemoveHTMLTags(ownerInfo.FirstName),
		})

		newPackCaption := fmt.Sprintf(`╔═━──━═༻✧༺═━──━═╗

        𖦹⁠⁠⁠ ࣪ ⭑ ᥫ᭡
        (｡•́︿•̀｡)っ✧.*ೃ༄
        ˗ˏˋ [$name]($link) ⁠⋆｡˚ ☁︎
             彡♡ ₊˚

⋆｡˚ ❀ @%s ☽⁺₊

╚═━──━═༻✧༺═━──━═╝`, botInfo.Username)

		defaultCaption := fmt.Sprintf("➽ 𝐛𝐲 @%s", botInfo.Username)
		inviteURL := channelInfo.InviteLink
		if channelInfo.Username != "" {
			inviteURL = fmt.Sprintf("t.me/%s", channelInfo.Username)
		}

		channel, err := c.ChannelService.CreateChannelWithDefaults(ctx, channelID, channelInfo.Title, inviteURL, newPackCaption, defaultCaption, ownerID)
		if err != nil {
			logger.ErrorCtx(ctx.Context(), "ADMIN", "Erro ao criar canal: %v", err)
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{ChatID: update.Message.Chat.ChatID(), Text: "❌ Erro ao salvar canal."})
			return nil
		}

		c.audit(ctx, update, "add_channel", fmt.Sprintf("channel:%d", channelID),
			map[string]any{"owner_id": ownerID, "via": "telegram"})
		miniApp := miniapp.GenerateMiniAppUrl(fmt.Sprintf("%d", ownerID), fmt.Sprintf("%d", channelID))
		msg := fmt.Sprintf("✅ Canal salvo com sucesso - (%s - %d)\n\n%s", channel.Title, channel.ID, miniApp)

		_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
			ChatID:    update.Message.Chat.ChatID(),
			Text:      msg,
			ParseMode: telego.ModeHTML,
		})
		return nil
	}
}

func RemoveChannelHandlerTelego(app Deps) telegohandler.Handler {
	return func(ctx *telegohandler.Context, update telego.Update) error {
		bot := ctx.Bot()
		if update.Message == nil {
			return nil
		}
		channelIDStr := commandArgs(update.Message.Text, "remove")
		channelID, err := strconv.ParseInt(channelIDStr, 10, 64)
		if err != nil {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ ID inválido.",
			})
			return nil
		}

		channel, err := app.ChannelService.GetChannelByID(ctx, channelID)
		if err != nil {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ Canal não encontrado!",
			})
			return nil
		}

		if err = app.ChannelService.DisconnectChannel(ctx, channel.OwnerID, channelID); err != nil {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ Não foi possivel deletar o canal.",
			})
			return nil
		}

		app.audit(ctx, update, "remove_channel", fmt.Sprintf("channel:%d", channelID),
			map[string]any{"owner_id": channel.OwnerID, "via": "telegram"})
		_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
			ChatID:    update.Message.Chat.ChatID(),
			Text:      "✅ Canal excluído com sucesso!",
			ParseMode: telego.ModeHTML,
			ReplyParameters: &telego.ReplyParameters{
				MessageID: update.Message.MessageID,
			},
		})
		return nil
	}
}

func RegisterTransferHandlerTelego(app Deps) telegohandler.Handler {
	return func(ctx *telegohandler.Context, update telego.Update) error {
		bot := ctx.Bot()
		if update.Message == nil {
			return nil
		}
		input := commandArgs(update.Message.Text, "transfer")
		parts := strings.Fields(input)
		if len(parts) < 2 {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ Uso: /transfer <channelId> <newOwnerId>",
			})
			return nil
		}

		channelID, errCh := strconv.ParseInt(parts[0], 10, 64)
		newOwnerID, errOwn := strconv.ParseInt(parts[1], 10, 64)
		if errCh != nil || errOwn != nil {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ IDs inválidos.",
			})
			return nil
		}

		channel, err := app.ChannelService.GetChannelByID(ctx, channelID)
		if err != nil {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ Canal não encontrado!",
			})
			return nil
		}

		tgUser, err := bot.GetChat(ctx, &telego.GetChatParams{ChatID: telego.ChatID{ID: newOwnerID}})
		if err != nil || tgUser == nil || tgUser.FirstName == "" {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   fmt.Sprintf("❌ ID de usuário inválido: %d", newOwnerID),
			})
			return nil
		}

		err = app.ChannelService.UpdateOwnerChannel(ctx, channelID, channel.OwnerID, newOwnerID)
		if err != nil {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "❌ Erro ao transferir canal",
			})
			return nil
		}

		app.audit(ctx, update, "transfer_channel", fmt.Sprintf("channel:%d", channelID),
			map[string]any{"from_owner_id": channel.OwnerID, "to_owner_id": newOwnerID, "via": "telegram"})
		msg := fmt.Sprintf(
			"✅ <b>Transferência realizada com sucesso!</b>\n<b>Canal:</b> %s\n<b>ID:</b> %d\n<b>Novo Dono:</b> %s (%d)\n\n🔗 <a href=\"%s\">Abrir painel do canal</a>",
			html.EscapeString(channel.Title),
			channelID,
			html.EscapeString(tgUser.FirstName),
			newOwnerID,
			miniapp.GenerateMiniAppUrl(parts[1], parts[0]),
		)

		_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
			ChatID:    update.Message.Chat.ChatID(),
			Text:      msg,
			ParseMode: telego.ModeHTML,
		})
		return nil
	}
}
