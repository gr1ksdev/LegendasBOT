package channelpost

import (
	"context"
	"fmt"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/core/services"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/leirbagxis/FreddyBot/pkg/tgerr"
)

func StageSendTelego(c Deps) StageTelego {
	return func(pCtx *ProcessingContextTelego) error {
		logger.BotCtx(pCtx.Ctx, "📤 Iniciando envio final Telego (Tipo: %s, Album: %v)", pCtx.MessageType, pCtx.IsMediaGroup)

		err := processWithRetryTelego(pCtx.Ctx, func() error {
			logger.BotCtx(pCtx.Ctx, "📤 StageSendTelego: isMediaGroup=%v, type=%s, hasBot=%v",
				pCtx.IsMediaGroup, pCtx.MessageType, pCtx.Bot != nil)

			if pCtx.IsMediaGroup {
				logger.BotCtx(pCtx.Ctx, "📤 StageSendTelego: routing to ProcessMediaGroupDispatchTelego")
				return ProcessMediaGroupDispatchTelego(pCtx)
			}

			switch pCtx.MessageType {
			case MessageTypeText:
				logger.BotCtx(pCtx.Ctx, "📤 StageSendTelego: routing to ProcessTextDispatchTelego")
				return ProcessTextDispatchTelego(pCtx)
			case MessageTypeAudio, MessageTypePhoto, MessageTypeVideo, MessageTypeAnimation, MessageTypeDocument:
				logger.BotCtx(pCtx.Ctx, "📤 StageSendTelego: routing to ProcessMediaDispatchTelego (type=%s)", pCtx.MessageType)
				return ProcessMediaDispatchTelego(pCtx)
			case MessageTypeSticker:
				logger.BotCtx(pCtx.Ctx, "📤 StageSendTelego: routing to ProcessStickerDispatchTelego")
				return ProcessStickerDispatchTelego(pCtx)
			}
			return nil
		})

		if err != nil {
			logger.ErrorCtx(pCtx.Ctx, "BOT", "❌ Falha final no envio Telego: %v", err)
			recordChannelPostEvent(c, pCtx, "post_failed", services.ChannelEventStatusError, map[string]any{"album": pCtx.IsMediaGroup}, err)
			return err
		}

		recordChannelPostEvent(c, pCtx, "post_processed", services.ChannelEventStatusSuccess, map[string]any{"album": pCtx.IsMediaGroup, "buttons": len(pCtx.FinalButtons), "has_caption": pCtx.FormattedText != ""}, nil)
		logger.BotCtx(pCtx.Ctx, "✅ Postagem Telego concluída com sucesso no canal %d", pCtx.Channel.ID)
		return nil
	}
}

// waitRetry é a espera entre tentativas (injetável para teste sem sleep).
var waitRetry = tgerr.Wait

// processWithRetryTelego repete o envio em flood control (429),
// esperando o retry_after do Telegram (fallback: backoff curto quando
// o erro não traz o valor). Erro que não é 429 retorna na hora.
func processWithRetryTelego(ctx context.Context, fn func() error) error {
	maxRetries := 3
	for attempt := 0; attempt < maxRetries; attempt++ {
		err := fn()
		if err == nil {
			return nil
		}
		if !tgerr.IsRateLimit(err) {
			return err
		}
		if attempt == maxRetries-1 {
			return err
		}
		wait, ok := tgerr.RetryAfter(err)
		if !ok {
			wait = time.Duration(attempt+1) * 2 * time.Second
		}
		logger.BotCtx(ctx, "⏳ Rate limit Telego, aguardando %v...", wait)
		if !waitRetry(ctx, wait) {
			return ctx.Err()
		}
	}
	return fmt.Errorf("failed after %d attempts", maxRetries)
}
