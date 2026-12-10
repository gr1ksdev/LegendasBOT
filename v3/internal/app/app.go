// Package app monta e executa a aplicação v3 (bot + API + workers).
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"

	"github.com/leirbagxis/FreddyBot/v3/internal/domains/accounts"
	"github.com/leirbagxis/FreddyBot/v3/internal/domains/accounts/mtproto"
	"github.com/leirbagxis/FreddyBot/v3/internal/domains/admin"
	"github.com/leirbagxis/FreddyBot/v3/internal/domains/broadcast"
	"github.com/leirbagxis/FreddyBot/v3/internal/domains/channelpost"
	"github.com/leirbagxis/FreddyBot/v3/internal/domains/channels"
	"github.com/leirbagxis/FreddyBot/v3/internal/domains/events"
	"github.com/leirbagxis/FreddyBot/v3/internal/domains/postbuilder"
	"github.com/leirbagxis/FreddyBot/v3/internal/domains/scheduling"
	"github.com/leirbagxis/FreddyBot/v3/internal/domains/settings"
	"github.com/leirbagxis/FreddyBot/v3/internal/domains/subscriptions"
	"github.com/leirbagxis/FreddyBot/v3/internal/domains/users"
	"github.com/leirbagxis/FreddyBot/v3/internal/platform/cache"
	"github.com/leirbagxis/FreddyBot/v3/internal/platform/config"
	"github.com/leirbagxis/FreddyBot/v3/internal/platform/crypto"
	"github.com/leirbagxis/FreddyBot/v3/internal/platform/database"
	"github.com/leirbagxis/FreddyBot/v3/internal/platform/health"
	"github.com/leirbagxis/FreddyBot/v3/internal/platform/logger"
	"github.com/leirbagxis/FreddyBot/v3/internal/platform/queue"
	"github.com/leirbagxis/FreddyBot/v3/internal/platform/telemetry"
	"github.com/leirbagxis/FreddyBot/v3/internal/transport/httpapi"
	"github.com/leirbagxis/FreddyBot/v3/internal/transport/httpapi/auth"
	tgtransport "github.com/leirbagxis/FreddyBot/v3/internal/transport/telegram"
)

const (
	streamKey   = "pipeline:updates"
	streamGroup = "workers"
	workerCount = 8
	jobTimeout  = 30 * time.Second
)

type app struct {
	cfg config.Config
	log *zap.Logger

	bot        *gotgbot.Bot
	pool       *pgxpool.Pool
	rdb        *cache.Client
	tel        *telemetry.Telemetry
	stream     *queue.Stream
	idem       *queue.Idempotency
	recorder   *events.Recorder
	collector  *channelpost.MediaGroupCollector
	handlers   *tgtransport.Handlers
	pipeline   *channelpost.Pipeline
	httpServer *http.Server
	workers    sync.WaitGroup

	// channelLocks serializa o processamento por canal (posts do mesmo canal
	// nunca rodam em paralelo), como na v2.
	channelLocks sync.Map // int64 -> *sync.Mutex
}

// Run sobe a v3 e bloqueia até o contexto ser cancelado.
func Run(ctx context.Context, cfg config.Config) error {
	log, err := logger.New(cfg.AppEnv)
	if err != nil {
		return err
	}
	defer func() { _ = log.Sync() }()

	if err := database.Migrate(cfg.DatabaseURL); err != nil {
		return err
	}
	log.Info("migrações aplicadas")

	pool, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	rdb, err := cache.Open(ctx, cfg.RedisURL)
	if err != nil {
		return err
	}
	defer func() { _ = rdb.Close() }()

	tel, err := telemetry.New(telemetry.Config{Addr: cfg.MetricsAddr, AppEnv: cfg.AppEnv, SentryDSN: cfg.SentryDSN})
	if err != nil {
		return err
	}
	defer func() {
		flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tel.Shutdown(flushCtx)
	}()
	telErr := tel.Start()

	botOpts := &gotgbot.BotOpts{}
	if cfg.TelegramAPIURL != "" {
		botOpts.BotClient = &gotgbot.BaseBotClient{
			Client:             http.Client{},
			DefaultRequestOpts: &gotgbot.RequestOpts{APIURL: cfg.TelegramAPIURL},
		}
	}
	bot, err := gotgbot.NewBot(cfg.TelegramBotToken, botOpts)
	if err != nil {
		return fmt.Errorf("iniciar bot: %w", err)
	}
	log.Info("bot conectado", zap.String("username", bot.User.Username))

	sender := tgtransport.NewBotAPISender(bot)
	channelRepo := channels.New(pool)
	settingsRepo := settings.New(pool)
	eventsRepo := events.New(pool)
	recorder := events.NewRecorder(eventsRepo, log, 1024)

	messages, err := tgtransport.LoadMessages()
	if err != nil {
		return err
	}
	sessions := tgtransport.NewSessions(rdb.Client, 10*time.Minute)
	channelService := channels.NewService(pool)
	usersRepo := users.New(pool)
	postBuilderService := postbuilder.NewService(
		postbuilder.NewRedisStore(rdb.Client, 2*time.Hour),
		postbuilder.NewTemplateRepository(pool),
	)

	autoDeleteRepo := scheduling.NewAutoDeleteRepository(pool)
	autoDeleteService := scheduling.NewService(
		autoDeleteRepo,
		scheduling.NewRedisQueue(rdb.Client, "sched:autodelete"),
		scheduling.NewDeleteSender(sender),
	)
	autoDeleteService.SetErrorHandler(func(err error) { log.Error("autodelete", zap.Error(err)) })

	scheduledRepo := scheduling.NewScheduledRepository(pool)
	scheduledQueue := scheduling.NewRedisQueue(rdb.Client, "sched:posts")

	subscriptionsService := subscriptions.NewService(subscriptions.NewRepository(pool))
	adminService := admin.NewService(admin.NewRepository(pool), cfg.OwnerID)

	cipherSvc, err := crypto.New(cfg.JWTSecret)
	if err != nil {
		return err
	}
	accountsRepo, err := accounts.NewRepository(pool, cipherSvc)
	if err != nil {
		return err
	}
	mtprotoState := mtproto.NewRedisStateStore(rdb.Client, 5*time.Minute)
	mtprotoService := mtproto.NewService(mtprotoState, cfg.MTProtoAppID, cfg.MTProtoAppHash, accountsRepo, log)

	var mtExecutor *mtproto.Executor
	if cfg.MTProtoAppID > 0 && cfg.MTProtoAppHash != "" {
		mtExecutor = mtproto.NewExecutor(cfg.MTProtoAppID, cfg.MTProtoAppHash, accountsRepo, nil, log)
	}
	routedSender := tgtransport.NewRoutedSender(sender, mtExecutor, channelRepo, accountsRepo, accountsRepo,
		func(ctx context.Context, userID int64) bool {
			st, err := subscriptionsService.GetStatus(ctx, userID)
			return err == nil && st != nil && st.HasSubscription
		})

	scheduledService := scheduling.NewService(scheduledRepo, scheduledQueue, scheduledSender{
		executor:   routedSender,
		builder:    postBuilderService,
		autoDelete: autoDeleteRepo,
		log:        log,
	})
	scheduledService.SetErrorHandler(func(err error) { log.Error("scheduler", zap.Error(err)) })

	broadcastService := broadcast.NewService(broadcast.NewRepository(pool), tgtransport.NewBroadcastSender(bot))
	broadcastService.SetOnDone(func(job broadcast.Job) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		text := fmt.Sprintf("📨 Broadcast concluído\nJob: <code>%s</code>\nEnviados: %d · Falhas: %d · Ignorados: %d (total %d)",
			job.ID, job.Sent, job.Failed, job.Skipped, job.Total)
		if _, err := bot.SendMessageWithContext(ctx, job.ActorID, text, &gotgbot.SendMessageOpts{ParseMode: "HTML"}); err != nil {
			log.Warn("avisar conclusão do broadcast", zap.Error(err))
		}
	})
	globalDefault, globalNewPack := settingsRepo.GlobalCaptions(ctx)
	handlers := &tgtransport.Handlers{
		Bot:                  bot,
		Messages:             messages,
		Channels:             channelService,
		ChannelRead:          channelRepo,
		Users:                usersRepo,
		PostBuilder:          postBuilderService,
		Executor:             routedSender,
		Scheduler:            scheduledRepo,
		ScheduleQueue:        scheduledQueue,
		Subscriptions:        subscriptionsService,
		BasePrice:            settingsRepo.BasePrice,
		Broadcast:            broadcastService,
		AdminGate:            adminService,
		Sessions:             sessions,
		Log:                  log,
		BotID:                bot.User.Id,
		BotUsername:          bot.User.Username,
		MiniAppURL:           cfg.WebAppURL,
		GlobalDefaultCaption: globalDefault,
		GlobalNewPackCaption: globalNewPack,
	}

	newPackState := channelpost.NewNewPackState()
	pipeline := channelpost.NewPipeline("execution",
		channelpost.PreflightStage(channelpost.PreflightDeps{
			BotID:      bot.User.Id,
			Channels:   channelRepo,
			Settings:   settingsRepo,
			Separators: routedSender,
		}),
		channelpost.SpecialFlowsStage(routedSender, newPackState),
		channelpost.TransformStage(channelpost.TransformDeps{Accounts: accountsRepo}),
		channelpost.DecorateStage(),
		channelpost.SendStage(routedSender),
		channelpost.NativeReactionStage(routedSender, nil),
		channelpost.SeparatorStage(routedSender),
	)

	consumer := consumerName()
	stream := queue.NewStream(rdb.Client, streamKey, streamGroup, consumer, 10000)
	if err := stream.EnsureGroup(ctx); err != nil {
		return err
	}
	idem := queue.NewIdempotency(rdb.Client, "tg:update:", time.Hour)

	a := &app{
		cfg:      cfg,
		log:      log,
		bot:      bot,
		pool:     pool,
		rdb:      rdb,
		tel:      tel,
		stream:   stream,
		idem:     idem,
		recorder: recorder,
		handlers: handlers,
		pipeline: pipeline,
	}
	a.collector = channelpost.NewMediaGroupCollector(nil, func(album *channelpost.Context) {
		pubCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := a.stream.Publish(pubCtx, mustJSON(album.Post)); err != nil {
			a.log.Error("publicar álbum na fila", zap.Error(err))
		}
	})

	issuer, err := auth.NewIssuer(cfg.JWTSecret, cfg.JWTIssuer, 12*time.Hour)
	if err != nil {
		return err
	}
	router := httpapi.NewRouter(httpapi.Deps{
		Config: cfg,
		Logger: log,
		Issuer: issuer,
		Ready: []health.Check{
			{Name: "postgres", Pinger: pool},
			{Name: "redis", Pinger: rdb},
		},
		Admin:        adminService,
		AccountStore: accountsRepo,
		MTProtoAuth:  mtprotoService,
		Users:        usersRepo,
		Channels:     channelService,
		Broadcast:    broadcastService,
	})
	a.httpServer = &http.Server{
		Addr:              cfg.Addr(),
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
	}

	runCtx, cancelRun := context.WithCancel(ctx)
	defer func() {
		cancelRun()
		a.workers.Wait()
		a.recorder.Close()
	}()

	if err := autoDeleteService.Rebuild(runCtx); err != nil {
		log.Warn("reconstruir fila do autodelete", zap.Error(err))
	}
	go autoDeleteService.Run(runCtx)

	if err := scheduledService.Rebuild(runCtx); err != nil {
		log.Warn("reconstruir fila do scheduler", zap.Error(err))
	}
	go scheduledService.Run(runCtx)
	go broadcastService.Run(runCtx)

	// Expira assinaturas vencidas a cada hora.
	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			if _, err := subscriptionsService.ExpireDue(runCtx); err != nil && runCtx.Err() == nil {
				log.Warn("expirar assinaturas", zap.Error(err))
			}
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
			}
		}
	}()

	// Retenção dos logs de canal: limpa no boot e a cada 6h.
	go func() {
		purge := func() {
			cutoff := time.Now().AddDate(0, 0, -settingsRepo.LogRetentionDays(runCtx))
			if err := eventsRepo.PurgeOlderThan(runCtx, cutoff); err != nil && runCtx.Err() == nil {
				log.Warn("limpar logs antigos", zap.Error(err))
			}
		}
		purge()
		ticker := time.NewTicker(6 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				purge()
			}
		}
	}()

	apiErr := make(chan error, 1)
	go func() {
		log.Info("api iniciada", zap.String("addr", cfg.Addr()), zap.String("env", cfg.AppEnv))
		if err := a.httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			apiErr <- err
		}
	}()

	// Recupera jobs pendentes de execuções anteriores antes de abrir os workers.
	if _, err := stream.ClaimPending(runCtx, 2*time.Minute, 100, a.processPayload); err != nil {
		log.Warn("recuperar jobs pendentes", zap.Error(err))
	}
	for i := 0; i < workerCount; i++ {
		a.workers.Add(1)
		go func() {
			defer a.workers.Done()
			a.worker(runCtx)
		}()
	}

	go a.pollUpdates(runCtx)
	log.Info("v3 iniciada", zap.String("consumer", consumer))

	select {
	case <-ctx.Done():
	case err := <-apiErr:
		return err
	case err := <-telErr:
		return err
	}

	log.Info("encerrando com shutdown gracioso")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return a.httpServer.Shutdown(shutdownCtx)
}

// pollUpdates consome updates da Bot API e publica na fila durável.
func (a *app) pollUpdates(ctx context.Context) {
	var offset int64
	for ctx.Err() == nil {
		updates, err := a.bot.GetUpdates(&gotgbot.GetUpdatesOpts{
			Offset:         offset,
			Timeout:        10,
			AllowedUpdates: []string{"channel_post", "message", "my_chat_member", "callback_query", "inline_query", "pre_checkout_query"},
		})
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			a.log.Error("getUpdates falhou", zap.Error(err))
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
			continue
		}

		for i := range updates {
			offset = updates[i].UpdateId + 1
			a.handleUpdate(ctx, &updates[i])
		}
	}
}

func (a *app) handleUpdate(ctx context.Context, u *gotgbot.Update) {
	key := fmt.Sprintf("%d", u.UpdateId)

	first, err := a.idem.Acquire(ctx, key)
	if err != nil {
		a.log.Warn("idempotência indisponível", zap.Error(err))
	} else if !first {
		return
	}

	switch {
	case u.ChannelPost != nil:
		a.handleChannelPost(ctx, u)
	case u.MyChatMember != nil:
		if err := a.handlers.MyChatMember(ctx, u.MyChatMember); err != nil {
			a.log.Error("my_chat_member", zap.Error(err))
		}
	case u.CallbackQuery != nil:
		if err := a.handlers.Callback(ctx, u.CallbackQuery); err != nil {
			a.log.Error("callback", zap.Error(err))
		}
	case u.InlineQuery != nil:
		if err := a.handlers.InlineQuery(ctx, u.InlineQuery); err != nil {
			a.log.Error("inline_query", zap.Error(err))
		}
	case u.PreCheckoutQuery != nil:
		if err := a.handlers.PreCheckout(ctx, u.PreCheckoutQuery); err != nil {
			a.log.Error("pre_checkout", zap.Error(err))
		}
	case u.Message != nil:
		switch {
		case u.Message.SuccessfulPayment != nil:
			if err := a.handlers.SuccessfulPayment(ctx, u.Message); err != nil {
				a.log.Error("successful_payment", zap.Error(err))
			}
		case strings.HasPrefix(u.Message.Text, "/premium"):
			if err := a.handlers.PremiumCommand(ctx, u.Message); err != nil {
				a.log.Error("premium", zap.Error(err))
			}
		case strings.HasPrefix(u.Message.Text, "/notice"):
			if err := a.handlers.NoticeUsers(ctx, u.Message); err != nil {
				a.log.Error("notice", zap.Error(err))
			}
		case strings.HasPrefix(u.Message.Text, "/publi"):
			if err := a.handlers.NoticeChannels(ctx, u.Message); err != nil {
				a.log.Error("publi", zap.Error(err))
			}
		case strings.HasPrefix(u.Message.Text, "/allusers"):
			if err := a.handlers.ReplyBroadcast(ctx, u.Message, broadcast.AudienceUsers); err != nil {
				a.log.Error("allusers", zap.Error(err))
			}
		case strings.HasPrefix(u.Message.Text, "/allchannels"):
			if err := a.handlers.ReplyBroadcast(ctx, u.Message, broadcast.AudienceChannels); err != nil {
				a.log.Error("allchannels", zap.Error(err))
			}
		case strings.HasPrefix(u.Message.Text, "/send"):
			if err := a.handlers.SendToID(ctx, u.Message); err != nil {
				a.log.Error("send", zap.Error(err))
			}
		case strings.HasPrefix(u.Message.Text, "/start"):
			if err := a.handlers.StartCommand(ctx, u.Message); err != nil {
				a.log.Error("start", zap.Error(err))
			}
		case strings.HasPrefix(u.Message.Text, "/pb"):
			if err := a.handlers.StartPostBuilder(ctx, u.Message); err != nil {
				a.log.Error("postbuilder", zap.Error(err))
			}
		case u.Message.Chat.Type == "private" && !strings.HasPrefix(u.Message.Text, "/"):
			if err := a.handlers.PrivateMessage(ctx, u.Message); err != nil {
				a.log.Error("private_message", zap.Error(err))
			}
		}
	}
}

func (a *app) handleChannelPost(ctx context.Context, u *gotgbot.Update) {
	post, ok := tgtransport.PostFromUpdate(u)
	if !ok {
		return
	}

	if a.collector.Add(&channelpost.Context{Ctx: ctx, Post: *post}) {
		return
	}

	if _, err := a.stream.Publish(ctx, mustJSON(*post)); err != nil {
		a.log.Error("publicar update na fila", zap.Error(err))
		_ = a.idem.Release(ctx, fmt.Sprintf("%d", u.UpdateId))
	}
}

func (a *app) worker(ctx context.Context) {
	for ctx.Err() == nil {
		if _, err := a.stream.Consume(ctx, 10, 2*time.Second, a.processPayload); err != nil && ctx.Err() == nil {
			a.log.Error("consumir fila", zap.Error(err))
			time.Sleep(time.Second)
		}
	}
}

func (a *app) processPayload(_ string, payload []byte) error {
	var post channelpost.Post
	if err := json.Unmarshal(payload, &post); err != nil {
		a.log.Warn("job inválido descartado", zap.Error(err))
		return nil
	}

	lockAny, _ := a.channelLocks.LoadOrStore(post.ChatID, &sync.Mutex{})
	lock := lockAny.(*sync.Mutex)
	lock.Lock()
	defer lock.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), jobTimeout)
	defer cancel()

	start := time.Now()
	pCtx := &channelpost.Context{Ctx: ctx, Post: post}
	err := a.pipeline.Execute(pCtx)

	var ownerID int64
	title := post.ChatTitle
	if pCtx.Channel != nil {
		ownerID = pCtx.Channel.OwnerID
		title = pCtx.Channel.Title
	}
	durationMs := time.Since(start).Milliseconds()

	switch {
	case err != nil:
		a.recordEvent(ctx, post, ownerID, title, "post_failed", "error", err.Error(), durationMs)
		a.log.Error("pipeline falhou",
			zap.Int64("channel_id", post.ChatID),
			zap.Int("message_id", post.MessageID),
			zap.Error(err),
		)
		a.tel.CaptureError(err)
		return err
	case pCtx.Stop:
		a.recordEvent(ctx, post, ownerID, title, "post_skipped", "skipped", pCtx.StopReason, durationMs)
	default:
		a.recordEvent(ctx, post, ownerID, title, "post_processed", "success", "", durationMs)
	}
	return nil
}

func (a *app) recordEvent(ctx context.Context, post channelpost.Post, ownerID int64, title, eventType, status, detail string, durationMs int64) {
	metadata := map[string]any{"duration_ms": durationMs}
	if eventType == "post_skipped" && detail != "" {
		metadata["reason"] = detail
	}

	a.recorder.Record(ctx, events.Event{
		ChannelID:         post.ChatID,
		ChannelTitle:      title,
		OwnerID:           ownerID,
		Source:            "channel_post",
		Type:              eventType,
		Status:            status,
		MessageType:       string(post.Type),
		TelegramMessageID: post.MessageID,
		Error:             detailOrEmpty(eventType, detail),
		Metadata:          metadata,
	})
}

func detailOrEmpty(eventType, detail string) string {
	if eventType == "post_failed" {
		return detail
	}
	return ""
}

func mustJSON(v any) []byte {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return raw
}

func consumerName() string {
	host, err := os.Hostname()
	if err != nil {
		host = "bot"
	}
	return fmt.Sprintf("%s-%d", host, os.Getpid())
}
