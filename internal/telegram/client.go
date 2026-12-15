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
	webhookHandler := newWebhookHandler(config.TelegramWebhookSecret, updates, cache.GetRedisClient)

	// Load Handlers
	LoadHandlersTelegoWithBH(bh, app)

	cleanupFunc := func() {
		logger.BotCtx(ctx, "🧹 Encerrando bot handler do Telegram...")
		bh.Stop()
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
func newWebhookHandler(secret string, updates chan<- telego.Update, redisFn func() *redis.Client) http.Handler {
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

		// Dedup: SET NX com TTL de 24h por update_id.
		var dedupClient *redis.Client
		var dedupKey string
		if redisFn != nil && update.UpdateID != 0 {
			if client := redisFn(); client != nil {
				key := fmt.Sprintf("webhook:seen:%d", update.UpdateID)
				ok, err := client.SetNX(r.Context(), key, "1", 24*time.Hour).Result()
				switch {
				case err != nil:
					metrics.Inc("webhook_dedup_errors_total", "Erros do dedup de webhook (fail-open).", nil)
					logger.Warn("BOT", "Dedup de webhook indisponível (fail-open): %v", err)
				case !ok:
					// Retry do Telegram de update já aceito: confirma sem reprocessar.
					metrics.Inc("webhook_updates_total", "Updates de webhook recebidos por resultado.", metrics.Labels{"result": "duplicate"})
					logger.WarnCtx(updCtx, "BOT", "Update duplicado descartado (dedup)")
					w.WriteHeader(http.StatusOK)
					return
				default:
					dedupClient, dedupKey = client, key
				}
			}
		}

		select {
		case updates <- update:
			w.WriteHeader(http.StatusOK)
		default:
			// Não aceitamos o update: libera o dedup pro retry do Telegram valer.
			if dedupClient != nil {
				_ = dedupClient.Del(context.WithoutCancel(r.Context()), dedupKey).Err()
			}
			metrics.Inc("webhook_updates_total", "Updates de webhook recebidos por resultado.", metrics.Labels{"result": "rejected_full"})
			metrics.RecordAuthFailure("webhook", "queue_full")
			logger.WarnCtx(updCtx, "BOT", "Webhook recusado: fila de updates cheia")
			http.Error(w, "Service Unavailable", http.StatusServiceUnavailable)
			return
		}
		logger.BotCtx(updCtx, "✅ Webhook processado com sucesso")
	})
}
