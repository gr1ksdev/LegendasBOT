package channelpost

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/botidentity"
	"github.com/leirbagxis/FreddyBot/internal/core/services"
	"github.com/leirbagxis/FreddyBot/internal/utils"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
)

func StagePreflightTelego(c Deps) StageTelego {
	return func(pCtx *ProcessingContextTelego) error {
		post := pCtx.Update.ChannelPost
		if post == nil {
			pCtx.StopPipeline = true
			return nil
		}

		// 1. Basic Filters. Identidade do bot é imutável por token:
		// vem do cache (botidentity), sem ida de rede por post.
		botInfo, err := botidentity.Get(pCtx.Ctx, pCtx.Bot)
		if err != nil || botInfo == nil {
			// Transitório (rede/Telegram fora): erro para a fila
			// tentar de novo, não descarte definitivo do post.
			logger.ErrorCtx(pCtx.Ctx, "PIPELINE", "❌ Falha ao obter dados do Bot em GetMe: %v", err)
			recordChannelPostEvent(c, pCtx, "post_skipped", services.ChannelEventStatusError, map[string]any{"reason": "get_me_failed"}, err)
			if err != nil {
				return err
			}
			return fmt.Errorf("identidade do bot indisponível")
		}

		if post.ViaBot != nil && post.ViaBot.ID == botInfo.ID {
			logger.BotCtx(pCtx.Ctx, "⏭️ Ignoring inline message.")
			recordChannelPostEvent(c, pCtx, "post_skipped", services.ChannelEventStatusSkipped, map[string]any{"reason": "via_bot"}, nil)
			pCtx.StopPipeline = true
			return nil
		}

		// Evita loop infinito: ignora mensagens enviadas pelo proprio bot
		// (ex: separador sticker/emoji enviado pelo bot ao canal)
		if post.From != nil && post.From.ID == botInfo.ID {
			logger.BotCtx(pCtx.Ctx, "⏭️ Ignorando mensagem do proprio bot (ID: %d)", post.MessageID)
			recordChannelPostEvent(c, pCtx, "post_skipped", services.ChannelEventStatusSkipped, map[string]any{"reason": "bot_own_message"}, nil)
			pCtx.StopPipeline = true
			return nil
		}
		// Anti-loop do separador: só ignora o post que É o separador
		// enviado pelo bot (ID rastreado). Post legítimo logo após o
		// separador NÃO é mais descartado pela janela de tempo.
		if isBotSeparatorPost(post, nil, time.Now()) {
			logger.BotCtx(pCtx.Ctx, "⏭️ Ignorando ChannelPost do proprio separador (canal %d)", post.Chat.ID)
			recordChannelPostEvent(c, pCtx, "post_skipped", services.ChannelEventStatusSkipped, map[string]any{"reason": "bot_separator_message"}, nil)
			pCtx.StopPipeline = true
			return nil
		}

		maintenance, merr := c.ServerService.GetMaintenance(pCtx.Ctx)
		if merr != nil {
			// Sem saber se está em manutenção, não processa nem
			// descarta: retry da fila.
			return merr
		}
		if maintenance {
			recordChannelPostEvent(c, pCtx, "post_skipped", services.ChannelEventStatusSkipped, map[string]any{"reason": "maintenance"}, nil)
			pCtx.StopPipeline = true
			return nil
		}

		// 2. Load Channel
		channel, err := c.ChannelService.GetChannelWithRelations(pCtx.Ctx, post.Chat.ID)
		if err != nil {
			if !services.IsNotFound(err) {
				// Banco fora não é canal desconectado: retry.
				logger.ErrorCtx(pCtx.Ctx, "PIPELINE", "❌ Erro ao carregar canal %d: %v", post.Chat.ID, err)
				return err
			}
			logger.ErrorCtx(pCtx.Ctx, "PIPELINE", "❌ Canal %d não encontrado no banco: %v", post.Chat.ID, err)
			recordChannelPostEvent(c, pCtx, "post_skipped", services.ChannelEventStatusSkipped, map[string]any{"reason": "channel_not_found"}, err)
			pCtx.StopPipeline = true
			return nil
		}
		pCtx.Channel = channel
		logger.BotCtx(pCtx.Ctx, "📁 Canal carregado: %s (%d)", channel.Title, channel.ID)

		// Separador de outra instância (sem ID rastreado aqui):
		// conteúdo idêntico ao separador dentro da janela também é
		// o próprio separador, não post legítimo.
		if isBotSeparatorPost(post, channel, time.Now()) {
			logger.BotCtx(pCtx.Ctx, "⏭️ Ignorando ChannelPost do proprio separador (canal %d, conteúdo)", post.Chat.ID)
			recordChannelPostEvent(c, pCtx, "post_skipped", services.ChannelEventStatusSkipped, map[string]any{"reason": "bot_separator_message"}, nil)
			pCtx.StopPipeline = true
			return nil
		}

		// 3. Blacklist Check
		if channel.Owner != nil && channel.Owner.IsBlacklisted {
			logger.BotCtx(pCtx.Ctx, "🚫 Canal %d ignorado: Proprietário está na Blacklist", channel.ID)
			recordChannelPostEvent(c, pCtx, "post_skipped", services.ChannelEventStatusSkipped, map[string]any{"reason": "owner_blacklisted", "owner_id": channel.OwnerID}, nil)
			pCtx.StopPipeline = true
			return nil
		}

		// 4. Metadata Sync
		syncMetadataTelego(pCtx, c)

		// 5. Detect Message Type
		pCtx.MessageType = GetMessageTypeTelego(post)
		if pCtx.MessageType == "" {
			logger.BotCtx(pCtx.Ctx, "⏭️ Tipo de mensagem não suportado ignorado")
			recordChannelPostEvent(c, pCtx, "post_skipped", services.ChannelEventStatusSkipped, map[string]any{"reason": "unsupported_message_type"}, nil)
			pCtx.StopPipeline = true
			return nil
		}
		logger.BotCtx(pCtx.Ctx, "📝 Tipo detectado: %s", pCtx.MessageType)

		// 6. Check Permissions
		pm := GetPermissionManager()
		pCtx.Permissions = pm.CheckPermissions(channel, pCtx.MessageType)
		if !pCtx.Permissions.CanEdit && !pCtx.Permissions.CanAddButtons {
			logger.ErrorCtx(pCtx.Ctx, "PIPELINE", "❌ Sem permissões de Edição ou Botões para o canal %d (Tipo: %s)", channel.ID, pCtx.MessageType)
			recordChannelPostEvent(c, pCtx, "permission_missing", services.ChannelEventStatusSkipped, map[string]any{"can_edit": false, "can_add_buttons": false}, nil)
			pCtx.StopPipeline = true
			return nil
		}
		logger.BotCtx(pCtx.Ctx, "⚖️ Permissões: Edit=%v, Buttons=%v", pCtx.Permissions.CanEdit, pCtx.Permissions.CanAddButtons)

		return nil
	}
}

func syncMetadataTelego(pCtx *ProcessingContextTelego, c Deps) {
	post := pCtx.Update.ChannelPost
	channel := pCtx.Channel

	titleChanged := post.Chat.Title != "" && utils.RemoveHTMLTags(post.Chat.Title) != channel.Title
	usernameURL := utils.NormalizeTelegramURL("@" + post.Chat.Username)
	channelURL := utils.NormalizeTelegramURL(channel.InviteURL)
	usernameChanged := post.Chat.Username != "" && usernameURL != channelURL && !strings.HasPrefix(channelURL, "https://t.me/+")

	shouldUpdateNow := titleChanged || usernameChanged

	if !shouldUpdateNow && !c.CacheService.ShouldUpdateChannel(pCtx.Ctx, post.Chat.ID) {
		return
	}

	go func() {
		updateCtx, cancel := context.WithTimeout(context.WithoutCancel(pCtx.Ctx), 20*time.Second) // goroutine: sobrevive ao handler
		defer cancel()

		var chatObj interface{}
		if shouldUpdateNow {
			chatObj = &post.Chat
		}

		updatedChannel, hasChanges := UpdateChannelBasicInfoTelego(updateCtx, pCtx.Bot, post.Chat.ID, channel, chatObj)
		_ = c.CacheService.SetLastChannelUpdate(updateCtx, post.Chat.ID)

		if hasChanges {
			if err := c.ChannelService.UpdateChannelBasicInfoAndFirstButton(updateCtx, updatedChannel); err != nil {
				logger.ErrorCtx(pCtx.Ctx, "PIPELINE", "❌ Error saving metadata for %d: %v", post.Chat.ID, err)
				recordChannelPostEvent(c, pCtx, "metadata_updated", services.ChannelEventStatusError, map[string]any{"title_changed": titleChanged, "username_changed": usernameChanged}, err)
			} else {
				recordChannelPostEvent(c, pCtx, "metadata_updated", services.ChannelEventStatusInfo, map[string]any{"title_changed": titleChanged, "username_changed": usernameChanged}, nil)
			}
		}
	}()
}
