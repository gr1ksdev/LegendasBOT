package channelpost

import (
	"github.com/leirbagxis/FreddyBot/internal/core/services"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
)

func StageDecorateTelego(c Deps) StageTelego {
	return func(pCtx *ProcessingContextTelego) error {
		// Botões já resolvidos no transform (canal/template/custom/
		// dinâmicos). Antes o decorate re-extraía a #hashtag do texto
		// original e os botões da custom caption sobrescreviam tudo,
		// inclusive template !codigo e botões dinâmicos.
		opts := KeyboardOptions{DisableReactions: pCtx.DisableReactions}
		if pCtx.TemplateReactions != "" {
			reactions := pCtx.TemplateReactions
			opts.ReactionsOverride = &reactions
			// Tira do template embaixo dos botões dele.
			pos := 1 << 30
			opts.ReactionPositionOverride = &pos
		}
		pCtx.FinalKeyboard = CreateInlineKeyboardWithOptions(pCtx.FinalButtons, nil, pCtx.Channel, pCtx.MessageType, opts)

		if pCtx.FinalKeyboard != nil {
			logger.BotCtx(pCtx.Ctx, "🎹 Teclado construído com %d linhas", len(pCtx.FinalKeyboard.InlineKeyboard))
			recordChannelPostEvent(c, pCtx, "buttons_applied", services.ChannelEventStatusInfo, map[string]any{"rows": len(pCtx.FinalKeyboard.InlineKeyboard), "buttons": len(pCtx.FinalButtons)}, nil)
		} else {
			logger.BotCtx(pCtx.Ctx, "⏭️ Nenhum teclado necessário")
		}

		return nil
	}
}
