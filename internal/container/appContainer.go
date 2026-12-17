package container

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/core/services"
	"github.com/leirbagxis/FreddyBot/internal/database"
	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
	"github.com/leirbagxis/FreddyBot/internal/utils"
	"github.com/leirbagxis/FreddyBot/pkg/config"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/mymmrac/telego"
	"gorm.io/gorm"
)

type BroadcastButton struct {
	Text  string `json:"text"`
	Type  string `json:"type"`
	Value string `json:"value"`
}

type BroadcastJob struct {
	// ID único do job: torna ack/claim não-ambíguos entre jobs
	// idênticos para o mesmo chat (auditoria Pacote 2). Jobs legados
	// na fila sem ID continuam processáveis (claim pela hash do raw).
	ID        string            `json:"id,omitempty"`
	ChatID    int64             `json:"chat_id"`
	Text      string            `json:"text"`
	ImageUrl  string            `json:"image_url,omitempty"`
	MediaType string            `json:"media_type,omitempty"`
	Buttons   []BroadcastButton `json:"buttons,omitempty"`
	// Attempts conta as tentativas de envio já feitas (retry da fila durável).
	Attempts int `json:"attempts,omitempty"`
	// RateLimitWaits conta esperas por flood control (429) já feitas.
	// Não queima Attempts; só existe como trava contra loop infinito.
	RateLimitWaits int `json:"rate_limit_waits,omitempty"`
	// EnqueuedAt é o instante do primeiro enqueue (preservado em
	// retry): marca a entrada na fila (idade na dead-letter) e
	// alimenta a idade do job mais antigo no /metrics. Jobs antigos
	// sem o campo reportam idade desconhecida (série ausente),
	// nunca zero.
	EnqueuedAt time.Time `json:"enqueued_at,omitempty"`
	// DeleteAfterMinutes > 0 (Painel Admin): após enviar, agenda a
	// exclusão da mensagem nesse chat (auto-delete durável).
	// BroadcastID/ActorID agrupam o lote p/ o evento agregado.
	DeleteAfterMinutes int    `json:"delete_after_minutes,omitempty"`
	BroadcastID        string `json:"broadcast_id,omitempty"`
	ActorID            int64  `json:"actor_id,omitempty"`
}

type AppContainer struct {
	DB        *gorm.DB
	TelegoBot *telego.Bot

	BroadcastQueue *BroadcastQueue

	// ## SERVICES ## \\
	UserService          *services.UserService
	ChannelService       *services.ChannelService
	ButtonService        *services.ButtonService
	CaptionService       *services.CaptionService
	PermissionsService   *services.PermissionsService
	CustomCaptionService *services.CustomCaptionService
	SeparatorService     *services.SeparatorService
	VoteService          *services.VoteService
	ServerService        *services.ServerService
	ChannelEventService  *services.ChannelEventService
	EmojiService         *services.EmojiService
	RetentionService     *services.RetentionService

	// ## SCHEDULER & AUTODELETE ## \\
	SchedulerService           *services.SchedulerService
	AutoDeleteService          *services.AutoDeleteService
	PostTemplateService        *services.UserPostTemplateService
	UserCaptionTemplateService *services.UserCaptionTemplateService

	// ## BACKUP ## \\
	BackupService *services.BackupService

	// ## PAINEL ADMIN ## \\
	AdminPanelService *services.AdminPanelService
	AdminAlertWatcher *services.AdminAlertWatcher

	// ## CACHE ## \\
	CacheService   *cache.Service
	SessionManager *cache.SessionManager

	startOnce sync.Once
}

func NewAppContainer(db *gorm.DB, telegoClient *telego.Bot) *AppContainer {
	cacheService := cache.NewService()

	// Repositories (Removed cache from repositories)
	userRepo := repositories.NewUserRepository(db)
	channelRepo := repositories.NewChannelRepository(db)
	buttonRepo := repositories.NewButtonRepository(db)
	separatorRepo := repositories.NewSeparatorRepository(db)
	voteRepo := repositories.NewVoteRepository(db)
	customCaptionRepo := repositories.NewCustomCaptionRepository(db)
	permissionsRepo := repositories.NewPermissionsRepository(db)
	serverRepo := repositories.NewServerConfigRepository(db)
	channelEventRepo := repositories.NewChannelEventRepository(db)
	emojiRepo := repositories.NewEmojiRepository(db)

	// Services
	userService := services.NewUserService(userRepo)
	channelService := services.NewChannelService(channelRepo, userRepo, separatorRepo, cacheService, telegoClient)
	buttonService := services.NewButtonService(buttonRepo, channelRepo, customCaptionRepo, cacheService)
	captionService := services.NewCaptionService(channelRepo, buttonRepo, cacheService)
	permissionsService := services.NewPermissionsService(permissionsRepo, channelRepo, cacheService)
	customCaptionService := services.NewCustomCaptionService(customCaptionRepo, channelRepo, cacheService)
	separatorService := services.NewSeparatorService(separatorRepo)
	voteService := services.NewVoteService(voteRepo)
	serverService := services.NewServerService(serverRepo)
	channelEventService := services.NewChannelEventService(channelEventRepo, serverService.IsLogsEnabled)

	// Emoji Service
	emojiService := services.NewEmojiService(emojiRepo, telegoClient)

	// AutoDelete Service
	autoDeleteRepo := repositories.NewAutoDeleteRepository(db)
	autoDeleteQueue := cache.NewRedisSchedulerQueueWithKey(cache.AutoDeleteQueueKey)
	autoDeleteService := services.NewAutoDeleteService(autoDeleteRepo, telegoClient, autoDeleteQueue)

	// Scheduler Service
	schedulerQueue := cache.NewRedisSchedulerQueue()
	scheduledPostRepo := repositories.NewScheduledPostRepository(db)
	schedulerService := services.NewSchedulerService(scheduledPostRepo, channelRepo, cacheService, telegoClient, schedulerQueue)
	schedulerService.SetAutoDeleteService(autoDeleteService)

	postTemplateRepo := repositories.NewUserPostTemplateRepository(db)
	postTemplateService := services.NewUserPostTemplateService(postTemplateRepo)

	// User Caption Template Service
	userCaptionTemplateRepo := repositories.NewUserCaptionTemplateRepository(db)
	userCaptionTemplateService := services.NewUserCaptionTemplateService(userCaptionTemplateRepo)

	// Backup Service
	urlExp, err := time.ParseDuration(config.BackupURLExpiration)
	if err != nil || urlExp <= 0 {
		urlExp = 15 * time.Minute
	}
	bTimeout, err := time.ParseDuration(config.BackupTimeout)
	if err != nil || bTimeout <= 0 {
		bTimeout = 5 * time.Minute
	}
	backupConfig := services.BackupConfig{
		DatabaseURL:         config.DatabaseURL,
		R2AccountID:         config.R2AccountID,
		R2AccessKeyID:       config.R2AccessKeyID,
		R2SecretAccessKey:   config.R2SecretAccessKey,
		R2BackupBucket:      config.R2BackupBucket,
		R2BackupPrefix:      config.R2BackupPrefix,
		BackupURLExpiration: urlExp,
		BackupTimeout:       bTimeout,
	}
	backupService, _ := services.NewBackupService(backupConfig)

	// Painel Admin: monitoramento/alertas/backup essencial. As
	// chaves da fila channelPost são lidas direto no Redis aqui
	// porque channelPost importa container (ciclo se importássemos
	// de volta); os nomes espelham channelpost.ChannelPost*Key.
	adminPanelRepo := repositories.NewAdminPanelRepository(db)
	broadcastQueue := NewBroadcastQueue()
	adminPanelService := services.NewAdminPanelService(adminPanelRepo,
		func(ctx context.Context) (int64, int64, int64, error) {
			depths, _, err := broadcastQueue.Snapshot(ctx)
			pending := depths["queue"] + depths["processing"] + depths["fallback"]
			deadBroadcast := depths["dead"]
			client := cache.GetRedisClient()
			if client == nil {
				return pending, deadBroadcast, 0, errors.New("redis indisponível")
			}
			var deadChannelPost int64
			for _, key := range []string{"channelpost:queue:v1", "channelpost:processing:v1"} {
				n, lerr := client.LLen(ctx, key).Result()
				if lerr != nil {
					return pending, deadBroadcast, deadChannelPost, lerr
				}
				pending += n
			}
			n, lerr := client.LLen(ctx, "channelpost:dead:v1").Result()
			if lerr != nil {
				return pending, deadBroadcast, deadChannelPost, lerr
			}
			deadChannelPost = n
			return pending, deadBroadcast, deadChannelPost, err
		},
		func(ctx context.Context) (map[string][]json.RawMessage, map[string]int64, error) {
			items := map[string][]json.RawMessage{}
			totals := map[string]int64{}
			raws, total, err := broadcastQueue.DeadLetters(ctx, 100)
			if err != nil {
				return items, totals, err
			}
			totals["broadcast"] = total
			for _, raw := range raws {
				items["broadcast"] = append(items["broadcast"], rawJSONOrQuoted(raw))
			}
			client := cache.GetRedisClient()
			if client == nil {
				return items, totals, errors.New("redis indisponível")
			}
			total, err = client.LLen(ctx, "channelpost:dead:v1").Result()
			if err != nil {
				return items, totals, err
			}
			totals["channelpost"] = total
			raws, err = client.LRange(ctx, "channelpost:dead:v1", -100, -1).Result()
			if err != nil {
				return items, totals, err
			}
			for _, raw := range raws {
				items["channelpost"] = append(items["channelpost"], rawJSONOrQuoted(raw))
			}
			return items, totals, nil
		})
	autoDeleteService.SetChannelEventService(channelEventService)
	var alertSender services.AlertSender
	if telegoClient != nil {
		alertSender = telegoClient
	}
	adminAlertWatcher := services.NewAdminAlertWatcher(adminPanelRepo, adminPanelService, alertSender, config.OwnerID, config.AppURL)

	container := &AppContainer{
		DB:        db,
		TelegoBot: telegoClient,

		BroadcastQueue: broadcastQueue,

		// Services
		UserService:          userService,
		ChannelService:       channelService,
		ButtonService:        buttonService,
		CaptionService:       captionService,
		PermissionsService:   permissionsService,
		CustomCaptionService: customCaptionService,
		SeparatorService:     separatorService,
		VoteService:          voteService,
		ServerService:        serverService,
		ChannelEventService:  channelEventService,
		RetentionService:     services.NewRetentionService(repositories.NewRetentionRepository(db)),

		// Emoji
		EmojiService: emojiService,

		// Scheduler & AutoDelete
		SchedulerService:           schedulerService,
		AutoDeleteService:          autoDeleteService,
		PostTemplateService:        postTemplateService,
		UserCaptionTemplateService: userCaptionTemplateService,

		// Backup
		BackupService: backupService,

		// Painel Admin
		AdminPanelService: adminPanelService,
		AdminAlertWatcher: adminAlertWatcher,

		CacheService:   cacheService,
		SessionManager: cache.NewSessionManager(cacheService),
	}

	return container
}

// StartBackground inicia os workers que devem existir uma unica vez por processo.
// O container e compartilhado pela API e pelo bot para que dois schedulers nao
// processem a mesma postagem.
func (c *AppContainer) StartBackground(ctx context.Context) {
	c.startOnce.Do(func() {
		c.syncFixedPostBuilderSession(ctx)
		go c.ChannelEventService.StartCleanupScheduler(ctx, c.ServerService.GetLogRetentionDays)
		go c.RetentionService.StartCleanupScheduler(ctx)
		c.startBroadcastWorkers(ctx, 5)

		// Reconstruir filas Redis no startup a partir dos registros pendentes no PostgreSQL
		if err := c.SchedulerService.RebuildQueue(ctx); err != nil {
			logger.ErrorCtx(ctx, "APP", "Erro ao reconstruir fila do scheduler: %v", err)
		}

		if err := c.AutoDeleteService.RebuildQueue(ctx); err != nil {
			logger.ErrorCtx(ctx, "APP", "Erro ao reconstruir fila do autodelete: %v", err)
		}

		go c.SchedulerService.Start(ctx)
		go c.AutoDeleteService.Start(ctx)
		go c.AdminAlertWatcher.Start(ctx)
	})
}

func (c *AppContainer) syncFixedPostBuilderSession(ctx context.Context) {
	config, err := c.ServerService.GetConfig(ctx)
	if err != nil {
		logger.ErrorCtx(ctx, "APP", "Erro ao carregar PostBuilder fixo: %v", err)
		return
	}

	if config.FixedPostBuilderKey == "" {
		return
	}

	if !config.FixedPostBuilderEnabled {
		_ = c.CacheService.DeletePostBuilderSession(ctx, config.FixedPostBuilderKey)
		return
	}

	var state cache.PostBuilderState
	if err := json.Unmarshal([]byte(config.FixedPostBuilderPayload), &state); err != nil {
		logger.WarnCtx(ctx, "APP", "Payload do PostBuilder fixo inválida, restaurando padrão: %v", err)
		config.FixedPostBuilderPayload = database.DefaultFixedPostBuilderPayload()
		config.FixedPostBuilderEnabled = true
		if err := c.ServerService.SaveConfig(ctx, config); err != nil {
			logger.ErrorCtx(ctx, "APP", "Erro ao salvar reparo do PostBuilder fixo: %v", err)
			return
		}
		if err := json.Unmarshal([]byte(config.FixedPostBuilderPayload), &state); err != nil {
			logger.ErrorCtx(ctx, "APP", "Payload padrão do PostBuilder fixo inválida: %v", err)
			return
		}
	}

	if err := c.CacheService.SetPostBuilderSession(ctx, config.FixedPostBuilderKey, state, 0); err != nil {
		logger.ErrorCtx(ctx, "APP", "Erro ao sincronizar PostBuilder fixo no Redis: %v", err)
	}
}

func (c *AppContainer) startBroadcastWorkers(ctx context.Context, workerCount int) {
	c.BroadcastQueue.Start(ctx, workerCount, c.sendBroadcast)
}

// sendBroadcast envia um job de broadcast pelo Telegram (texto ou mídia com botões).
func (c *AppContainer) sendBroadcast(ctx context.Context, job BroadcastJob) error {
	var keyboard [][]telego.InlineKeyboardButton
	var replyMarkup *telego.InlineKeyboardMarkup

	if len(job.Buttons) > 0 {
		for _, btn := range job.Buttons {
			// Só botão URL válido: callback de broadcast dispararia
			// ação no clique do usuário (jobs legados na fila também
			// são filtrados aqui).
			if btn.Type != "url" || btn.Text == "" || !utils.IsValidButtonURL(btn.Value) {
				continue
			}
			keyboard = append(keyboard, []telego.InlineKeyboardButton{{
				Text: btn.Text,
				URL:  btn.Value,
			}})
		}
		if len(keyboard) > 0 {
			replyMarkup = &telego.InlineKeyboardMarkup{
				InlineKeyboard: keyboard,
			}
		}
	}

	var msg *telego.Message
	var err error
	if job.ImageUrl != "" {
		media := telego.InputFile{FileID: job.ImageUrl}
		if strings.HasPrefix(job.ImageUrl, "http://") || strings.HasPrefix(job.ImageUrl, "https://") {
			media = telego.InputFile{URL: job.ImageUrl}
		}
		switch job.MediaType {
		case "video":
			params := &telego.SendVideoParams{ChatID: telego.ChatID{ID: job.ChatID}, Video: media, Caption: job.Text, ParseMode: telego.ModeHTML, ReplyMarkup: replyMarkup}
			msg, err = c.TelegoBot.SendVideo(ctx, params)
		case "animation":
			params := &telego.SendAnimationParams{ChatID: telego.ChatID{ID: job.ChatID}, Animation: media, Caption: job.Text, ParseMode: telego.ModeHTML, ReplyMarkup: replyMarkup}
			msg, err = c.TelegoBot.SendAnimation(ctx, params)
		case "document":
			params := &telego.SendDocumentParams{ChatID: telego.ChatID{ID: job.ChatID}, Document: media, Caption: job.Text, ParseMode: telego.ModeHTML, ReplyMarkup: replyMarkup}
			msg, err = c.TelegoBot.SendDocument(ctx, params)
		default:
			params := &telego.SendPhotoParams{ChatID: telego.ChatID{ID: job.ChatID}, Photo: media, Caption: job.Text, ParseMode: telego.ModeHTML, ReplyMarkup: replyMarkup}
			msg, err = c.TelegoBot.SendPhoto(ctx, params)
		}
	} else {
		params := &telego.SendMessageParams{
			ChatID:    telego.ChatID{ID: job.ChatID},
			Text:      job.Text,
			ParseMode: telego.ModeHTML,
		}
		if replyMarkup != nil {
			params.ReplyMarkup = replyMarkup
		}
		msg, err = c.TelegoBot.SendMessage(ctx, params)
	}
	if err != nil {
		return err
	}
	// Exclusão automática do broadcast (Painel Admin): guarda o
	// message_id deste destinatário no auto-delete durável. Falha
	// ao agendar não desfaz o envio (retry duplicaria a mensagem):
	// loga e segue — a mensagem fica, visível no log.
	if job.DeleteAfterMinutes > 0 && msg != nil && c.AutoDeleteService != nil {
		if serr := c.AutoDeleteService.ScheduleBroadcastAutoDelete(ctx, job.BroadcastID, job.ActorID, job.ChatID, msg.MessageID, job.DeleteAfterMinutes); serr != nil {
			logger.ErrorCtx(ctx, "APP", "Broadcast: falha ao agendar exclusão da mensagem %d no chat %d: %v", msg.MessageID, job.ChatID, serr)
		}
	}
	return nil
}

// rawJSONOrQuoted devolve o payload cru da dead-letter como JSON
// (ou string JSON se o payload não for JSON válido).
func rawJSONOrQuoted(raw string) json.RawMessage {
	if json.Valid([]byte(raw)) {
		return json.RawMessage(raw)
	}
	quoted, _ := json.Marshal(raw)
	return quoted
}
