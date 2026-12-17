package telegram

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/botidentity"
	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/container"
	coretypes "github.com/leirbagxis/FreddyBot/internal/core/types"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/metrics"
	channelpost "github.com/leirbagxis/FreddyBot/internal/telegram/events/channelPost"
	"github.com/leirbagxis/FreddyBot/pkg/config"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

const maxWebhookBodyBytes int64 = 1 << 20

func StartBot(ctx context.Context, db *gorm.DB) (http.Handler, *telego.Bot, *container.AppContainer, func(), error) {
	cache.GetRedisClient()

	// Inicializar telego
	tb, err := telego.NewBot(config.TelegramBotToken, telego.WithAPICaller(newMetricsCaller()))
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("create Telegram bot: %w", err)
	}

	app := container.NewAppContainer(db, tb)

	// Snapshot agendado da janela do "+" publica pela mesma
	// montagem da publicação direta, com legenda/botões do canal
	// lidos na hora do envio. Ligado aqui (composition root)
	// porque services/container não importam channelPost (ciclo).
	app.SchedulerService.SetDashboardPostSender(func(ctx context.Context, post *models.ScheduledPost, snap coretypes.DashboardPostSnapshot) (int, error) {
		// Revalidação na execução: canal transferido depois do
		// agendamento não recebe post do dono antigo, e dono
		// blacklistado não publica via agendamento.
		ownerID, err := app.ChannelService.GetChannelOwnerID(ctx, post.ChannelID)
		if err != nil {
			return 0, err
		}
		if ownerID != post.OwnerID {
			return 0, fmt.Errorf("agendamento cancelado na execução: canal %d mudou de dono", post.ChannelID)
		}
		if owner, uerr := app.UserService.GetUserByID(ctx, post.OwnerID); uerr == nil && owner.IsBlacklisted {
			return 0, fmt.Errorf("agendamento cancelado na execução: dono %d na blacklist", post.OwnerID)
		}
		channel, err := app.ChannelService.GetChannelWithRelations(ctx, post.ChannelID)
		if err != nil {
			return 0, err
		}
		return channelpost.PublishDashboardSnapshot(ctx, tb, channel, snap)
	})

	logger.BotCtx(ctx, "🔌 Conectando na API do Telegram (GetMe)...")
	getMeCtx, cancelGetMe := context.WithTimeout(ctx, 15*time.Second)
	botInfo, err := tb.GetMe(getMeCtx)
	cancelGetMe()
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("get Telegram bot info (verifique rede/token; timeout de 15s): %w", err)
	}
	// Pré-carrega o cache de identidade: nenhum handler/post paga
	// GetMe na rede depois disto.
	botidentity.Seed(tb, botInfo)
	logger.BotCtx(ctx, "🤖 Bot iniciado (Telego): %s", botInfo.Username)

	// Updates channel
	updates := make(chan telego.Update, 1000)
	bh, err := telegohandler.NewBotHandler(tb, updates)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("create Telegram handler: %w", err)
	}

	// Custom HTTP Handler for Webhook
	webhookHandler := newWebhookHandler(config.TelegramWebhookSecret, updates, cache.GetRedisClient, botInfo.ID)

	// Polling: dedup como middleware mais externo, claim DEPOIS
	// do handler (ver pollingDedupMiddleware). Webhook mantém o
	// claim antes do aceite no handler HTTP.
	if config.Mode != config.ModeWebhook {
		bh.Use(pollingDedupMiddleware(cache.GetRedisClient, botInfo.ID))
	}

	// Load Handlers
	LoadHandlersTelegoWithBH(bh, app)

	cleanupFunc := func() {
		logger.BotCtx(ctx, "🧹 Encerrando bot handler do Telegram...")
		bh.Stop()
		channelpost.StopMediaGroupCleanup()
	}

	webhookUrl := config.WebhookURL // derivada de APP_URL + "/webhook" quando MODE=webhook
	if config.Mode == config.ModeWebhook {
		if config.TelegramWebhookSecret == "" {
			return nil, nil, nil, nil, fmt.Errorf("TELEGRAM_WEBHOOK_SECRET vazio no modo webhook (gere um manualmente ou verifique a geracao automatica)")
		}
		logger.BotCtx(ctx, "🔗 Bot configurado para modo webhook: %s", webhookUrl)

		setWebhookCtx, cancelSetWebhook := context.WithTimeout(ctx, 15*time.Second)
		err := tb.SetWebhook(setWebhookCtx, &telego.SetWebhookParams{
			URL:            webhookUrl,
			SecretToken:    config.TelegramWebhookSecret,
			AllowedUpdates: []string{"message", "edited_message", "callback_query", "inline_query", "chosen_inline_result", "my_chat_member", "channel_post", "edited_channel_post", "pre_checkout_query", "successful_payment"},
		})
		cancelSetWebhook()
		if err != nil {
			return nil, nil, nil, nil, fmt.Errorf("set webhook: %w", err)
		}

		logger.BotCtx(ctx, "✅ Webhook configurado com sucesso")

		webhookInfoCtx, cancelWebhookInfo := context.WithTimeout(ctx, 15*time.Second)
		webhookInfo, err := tb.GetWebhookInfo(webhookInfoCtx)
		cancelWebhookInfo()
		if err == nil {
			logger.BotCtx(ctx, "📊 Webhook Info - URL: %s, Pending: %d",
				webhookInfo.URL, webhookInfo.PendingUpdateCount)
		}

		logger.BotCtx(ctx, "🚀 Iniciando processamento de updates...")
		go bh.Start()

	} else {
		logger.BotCtx(ctx, "🔄 Bot iniciado em modo polling")
		deleteWebhookCtx, cancelDeleteWebhook := context.WithTimeout(ctx, 15*time.Second)
		err := tb.DeleteWebhook(deleteWebhookCtx, &telego.DeleteWebhookParams{})
		cancelDeleteWebhook()
		if err != nil {
			return nil, nil, nil, nil, fmt.Errorf("delete webhook for polling: %w", err)
		}

		pollingUpdates, err := tb.UpdatesViaLongPolling(ctx, &telego.GetUpdatesParams{
			Timeout: 8,
			AllowedUpdates: []string{"message", "edited_message", "callback_query", "inline_query",
				"chosen_inline_result", "my_chat_member", "channel_post", "edited_channel_post",
				"pre_checkout_query", "successful_payment"},
		})
		if err != nil {
			return nil, nil, nil, nil, fmt.Errorf("start long polling: %w", err)
		}
		go func() {
			for {
				select {
				case <-ctx.Done():
					logger.BotCtx(ctx, "⚠️ LongPolling cancelado via contexto!")
					return
				case u, ok := <-pollingUpdates:
					if !ok {
						logger.BotCtx(ctx, "⚠️ LongPolling channel fechou!")
						return
					}
					if u.ChannelPost != nil {
						logger.BotCtx(ctx, "📥 LongPolling recebeu ChannelPost #%d do canal %d",
							u.ChannelPost.MessageID, u.ChannelPost.Chat.ID)
					}
					// Dedup do polling é no middleware (claim após
					// o handler): claim aqui, antes de processar,
					// perdia o update em crash/panic do handler.
					select {
					case updates <- u:
					case <-ctx.Done():
						return
					}
				}
			}
		}()

		go bh.Start()
	}

	return webhookHandler, tb, app, cleanupFunc, nil
}

// newWebhookHandler valida o secret, deduplica por update_id no Redis
// (retry do Telegram não processa 2x) e enfileira o update. Dedup é
// fail-open: sem Redis ou com erro, processa normalmente.
func newWebhookHandler(secret string, updates chan<- telego.Update, redisFn func() *redis.Client, botID int64) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if secret == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get(telego.WebhookSecretTokenHeader)), []byte(secret)) != 1 {
			metrics.Inc("webhook_updates_total", "Updates de webhook recebidos por resultado.", metrics.Labels{"result": "rejected_secret"})
			metrics.RecordAuthFailure("webhook", "bad_secret")
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, maxWebhookBodyBytes)
		defer r.Body.Close()
		var update telego.Update
		decoder := json.NewDecoder(r.Body)
		if err := decoder.Decode(&update); err != nil {
			logger.Error("BOT", "❌ Erro ao ler body: %v", err)
			status := http.StatusBadRequest
			reason := "bad_body"
			if _, ok := err.(*http.MaxBytesError); ok {
				status = http.StatusRequestEntityTooLarge
				reason = "too_large"
			}
			metrics.Inc("webhook_updates_total", "Updates de webhook recebidos por resultado.", metrics.Labels{"result": "rejected_" + reason})
			metrics.RecordAuthFailure("webhook", reason)
			http.Error(w, "Bad Request", status)
			return
		}
		if err := decoder.Decode(&struct{}{}); err != io.EOF {
			metrics.Inc("webhook_updates_total", "Updates de webhook recebidos por resultado.", metrics.Labels{"result": "rejected_bad_body"})
			metrics.RecordAuthFailure("webhook", "bad_body")
			logger.Error("BOT", "❌ Erro ao deserealizar update: %v", err)
			http.Error(w, "Bad Request", http.StatusBadRequest)
			return
		}
		metrics.Inc("webhook_updates_total", "Updates de webhook recebidos por resultado.", metrics.Labels{"result": "received"})
		updCtx := logger.WithUpdateID(r.Context(), int64(update.UpdateID))

		duplicate, release := claimUpdate(r.Context(), redisFn, botID, update.UpdateID)
		if duplicate {
			// Retry do Telegram de update já aceito: confirma sem reprocessar.
			metrics.Inc("webhook_updates_total", "Updates de webhook recebidos por resultado.", metrics.Labels{"result": "duplicate"})
			logger.WarnCtx(updCtx, "BOT", "Update duplicado descartado (dedup)")
			w.WriteHeader(http.StatusOK)
			return
		}

		select {
		case updates <- update:
			w.WriteHeader(http.StatusOK)
		default:
			// Não aceitamos o update: libera o dedup pro retry do Telegram valer.
			release()
			metrics.Inc("webhook_updates_total", "Updates de webhook recebidos por resultado.", metrics.Labels{"result": "rejected_full"})
			metrics.RecordAuthFailure("webhook", "queue_full")
			logger.WarnCtx(updCtx, "BOT", "Webhook recusado: fila de updates cheia")
			http.Error(w, "Service Unavailable", http.StatusServiceUnavailable)
			return
		}
		logger.BotCtx(updCtx, "✅ Webhook processado com sucesso")
	})
}

// claimUpdate deduplica update por (bot, update_id) no Redis
// (SET NX, TTL 24h) — webhook e polling usam a mesma chave, então
// trocar de modo ou rodar dois bots no mesmo Redis não mistura
// updates. Fail-open sem Redis/erro. O release libera a chave
// quando o update NÃO foi aceito (fila cheia/shutdown), para a
// reentrega valer. Crash após o aceite continua at-most-once para
// handlers genéricos (o canal posta pela fila durável própria).
func claimUpdate(ctx context.Context, redisFn func() *redis.Client, botID int64, updateID int) (duplicate bool, release func()) {
	release = func() {}
	if redisFn == nil || updateID == 0 {
		return false, release
	}
	client := redisFn()
	if client == nil {
		return false, release
	}
	key := fmt.Sprintf("update:seen:%d:%d", botID, updateID)
	ok, err := client.SetNX(ctx, key, "1", 24*time.Hour).Result()
	if err != nil {
		metrics.Inc("webhook_dedup_errors_total", "Erros do dedup de update (fail-open).", nil)
		logger.Warn("BOT", "Dedup de update indisponível (fail-open): %v", err)
		return false, release
	}
	if !ok {
		return true, release
	}
	release = func() {
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = client.Del(rctx, key).Err()
	}
	return false, release
}

// pollingDedupMiddleware deduplica update do polling com claim
// DEPOIS do handler: confere a chave antes (update já processado
// é pulado) e só grava o claim quando o handler termina sem erro.
// Crash/panic no handler não queima o update — na reentrega
// (offset não confirmado) ele processa de novo, at-least-once.
// O claim-antes antigo perdia o update nesses casos. Panic vira
// erro no RecoverMiddleware (interno a este), então err != nil
// cobre panic também. Fail-open sem Redis/erro, como o webhook.
func pollingDedupMiddleware(redisFn func() *redis.Client, botID int64) telegohandler.Handler {
	return func(ctx *telegohandler.Context, update telego.Update) error {
		if redisFn == nil || update.UpdateID == 0 {
			return ctx.Next(update)
		}
		client := redisFn()
		if client == nil {
			return ctx.Next(update)
		}
		key := fmt.Sprintf("update:seen:%d:%d", botID, update.UpdateID)
		seen, err := client.Exists(ctx.Context(), key).Result()
		if err != nil {
			metrics.Inc("webhook_dedup_errors_total", "Erros do dedup de update (fail-open).", nil)
			logger.Warn("BOT", "Dedup de update indisponível (fail-open): %v", err)
			return ctx.Next(update)
		}
		if seen > 0 {
			logger.WarnCtx(logger.WithUpdateID(ctx.Context(), int64(update.UpdateID)), "BOT", "Update duplicado descartado no polling (dedup)")
			return nil
		}
		if err := ctx.Next(update); err != nil {
			return err
		}
		claimCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx.Context()), 5*time.Second)
		defer cancel()
		if err := client.SetNX(claimCtx, key, "1", 24*time.Hour).Err(); err != nil {
			metrics.Inc("webhook_dedup_errors_total", "Erros do dedup de update (fail-open).", nil)
			logger.Warn("BOT", "Falha ao gravar claim do update %d (pode reprocessar em reentrega): %v", update.UpdateID, err)
		}
		return nil
	}
}
