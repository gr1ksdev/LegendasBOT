package channelpost

import (
	"sync"

	"github.com/leirbagxis/FreddyBot/internal/core/services"
	"github.com/leirbagxis/FreddyBot/internal/metrics"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
)

// BotLastSeparatorSent é coordenação local do pipeline (último separador
// enviado por canal); fica em memória de propósito (Camada 5). Com 2+
// instâncias, o separador enviado por uma instância pode gerar um
// channel_post tratado pela outra sem este registro — a proteção
// principal continua sendo o check de ViaBot/From do próprio bot no
// preflight; ver docs/ESCALA-HORIZONTAL.md.
var BotLastSeparatorSent = sync.Map{} // int64 (channelID) -> time.Time

// messageQueue é a fila global do pipeline. Os workers só sobem no
// Configure (chamado por HandlerTelego na montagem), quando deps e bot
// desta instância são conhecidos — antes, a fila em memória subia no
// init() porque o job carregava closures; o job durável (queue.go) é só
// dado e precisa das deps locais para executar.
var messageQueue = NewMessageQueue()

func HandlerTelego(c Deps) telegohandler.Handler {
	messageQueue.Configure(c)
	return func(ctx *telegohandler.Context, update telego.Update) error {
		if update.EditedChannelPost != nil {
			metrics.Inc("channelpost_posts_total", "Posts de canal processados pelo pipeline de execucao por resultado.", metrics.Labels{"result": "skip_edited"})
			logger.BotCtx(ctx.Context(), "⏭️ Edição de post de canal ignorada: %d", update.EditedChannelPost.MessageID)
			return nil
		}

		if update.ChannelPost != nil {
			logger.BotCtx(ctx.Context(), "🚀 [%d] Novo post recebido no canal %d (Telego)", update.ChannelPost.MessageID, update.ChannelPost.Chat.ID)
			c.ChannelEventService.Record(ctx, services.ChannelEventRecordInput{
				ChannelID:         update.ChannelPost.Chat.ID,
				ChannelTitle:      update.ChannelPost.Chat.Title,
				Source:            services.ChannelEventSourceChannelPost,
				EventType:         "post_received",
				Status:            services.ChannelEventStatusInfo,
				MessageType:       string(GetMessageTypeTelego(update.ChannelPost)),
				TelegramMessageID: update.ChannelPost.MessageID,
			})
		}

		// Discovery Pipeline. O pipeline de execução não é montado aqui:
		// o job enfileirado é só dado e a execução é reconstruída na
		// instância que consumir a fila (queue.go: executePipelineJob),
		// com os mesmos stages de antes (Transform, Decorate, Send,
		// NativeReactions).
		discoveryPipeline := NewNamedPipelineTelego(
			"Discovery",
			Named("preflight", StagePreflightTelego(c)),
			Named("special_flows", StageSpecialFlowsTelego(c)),
			Named("media_grouping", StageMediaGroupingTelego(c)),
			Named("queue", StageQueueTelego(c)),
		)

		pCtx := NewProcessingContextTelego(ctx, ctx.Bot(), update, discoveryPipeline)
		_ = discoveryPipeline.Execute(pCtx)
		return nil
	}
}
