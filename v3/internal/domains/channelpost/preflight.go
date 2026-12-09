package channelpost

import (
	"context"
	"time"
)

// ChannelProvider carrega a configuração do canal.
type ChannelProvider interface {
	GetChannel(ctx context.Context, channelID int64) (*Channel, error)
}

// SettingsProvider expõe flags globais do servidor.
type SettingsProvider interface {
	Maintenance(ctx context.Context) bool
}

// SeparatorGuard informa se o bot acabou de enviar um separador no canal
// (para não reprocessar a própria mensagem).
type SeparatorGuard interface {
	RecentlySent(channelID int64, within time.Duration) bool
}

// PreflightDeps são as dependências do estágio de validação.
type PreflightDeps struct {
	BotID      int64
	Channels   ChannelProvider
	Settings   SettingsProvider
	Separators SeparatorGuard
}

// PreflightStage valida o post antes do processamento: mensagem do próprio
// bot, manutenção, canal cadastrado, blacklist, tipo suportado e permissões.
func PreflightStage(deps PreflightDeps) Stage {
	return func(ctx *Context) error {
		post := ctx.Post

		if deps.BotID != 0 && (post.SenderID == deps.BotID || post.ViaBotID == deps.BotID) {
			ctx.Stop = true
			ctx.StopReason = "bot_message"
			return nil
		}
		if deps.Separators != nil && deps.Separators.RecentlySent(post.ChatID, 3*time.Second) {
			ctx.Stop = true
			ctx.StopReason = "bot_separator"
			return nil
		}
		if deps.Settings != nil && deps.Settings.Maintenance(ctx.context()) {
			ctx.Stop = true
			ctx.StopReason = "maintenance"
			return nil
		}
		if deps.Channels == nil {
			return nil
		}

		channel, err := deps.Channels.GetChannel(ctx.context(), post.ChatID)
		if err != nil || channel == nil {
			ctx.Stop = true
			ctx.StopReason = "channel_not_found"
			return nil
		}
		if channel.OwnerBlacklisted {
			ctx.Stop = true
			ctx.StopReason = "owner_blacklisted"
			return nil
		}

		ctx.Channel = channel

		if post.Type == "" {
			ctx.Stop = true
			ctx.StopReason = "unsupported_message_type"
			return nil
		}

		ctx.Permissions = ComputePermissions(channel, post.Type)
		if !ctx.Permissions.CanEdit && !ctx.Permissions.CanAddButtons {
			ctx.Stop = true
			ctx.StopReason = "permission_missing"
			return nil
		}
		return nil
	}
}
