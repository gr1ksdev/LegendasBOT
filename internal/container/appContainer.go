package container

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	// LastError é o último erro de envio (gravado a cada falha,
	// inclusive antes do retry); FailedAt é quando o job teve
	// desfecho final de falha (dead-letter ou inalcançável). O
	// payload da dead-letter expõe os dois na inspeção admin.
	LastError string     `json:"last_error,omitempty"`
	FailedAt  *time.Time `json:"failed_at,omitempty"`
	// Direct: envio direto a um destinatário (target=single do
	// painel). Só entrega direta limpa a marca de inalcançável;
	// entrega em massa não reativa quem bloqueou o bot.
	Direct bool `json:"direct,omitempty"`
	// InvalidRaw guarda o payload cru truncado de um job ilegível
	// movido para a dead-letter (replay descarta em vez de
	// reenviar job vazio).
	InvalidRaw string `json:"invalid_raw,omitempty"`
}

// channelPostFallbackCounter é registrado pelo pacote channelPost
// (que importa container — ciclo se importássemos de volta) para o
// snapshot de monitoramento incluir o fallback em memória da fila
// de posts, que não aparece nas listas do Redis.
var channelPostFallbackCounter func() int64

// RegisterChannelPostFallbackCounter liga o contador do fallback.
func RegisterChannelPostFallbackCounter(fn func() int64) {
	channelPostFallbackCounter = fn
}

func channelPostFallbackPending() int64 {
	if channelPostFallbackCounter == nil {
		return 0
	}
	return channelPostFallbackCounter()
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
	// bgWg rastreia os workers de fundo p/ o shutdown esperar
	// (A14) antes de fechar Redis/DB.
	bgWg sync.WaitGroup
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
	schedulerService.SetOwnerValidator(func(ctx context.Context, ownerID int64) error {
		if owner, err := userService.GetUserByID(ctx, ownerID); err == nil && owner.IsBlacklisted {
			return fmt.Errorf("agendamento cancelado na execução: dono %d na blacklist", ownerID)
		}
		return nil
	})

	postTemplateRepo := repositories.NewUserPostTemplateRepository(db)
	postTemplateService := services.NewUserPostTemplateService(postTemplateRepo)

	// User Caption Template Service
	userCaptionTemplateRepo := repositories.NewUserCaptionTemplateRepository(db)
	userCaptionTemplateService := services.NewUserCaptionTemplateService(userCaptionTemplateRepo)

	// Backup Service
	urlExp := config.BackupURLExpirationDuration()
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
		func(ctx context.Context) (services.QueueSnapshot, error) {
			// Retrato parcial honesto: Redis fora, pendentes contam
			// só o fallback em memória (Available=false) e
			// dead-letter é desconhecida (DeadKnown=false -> null
			// na API), nunca zero falso. channelPost inclui o
			// fallback registrado pelo pacote da fila.
			depths, _, berr := broadcastQueue.Snapshot(ctx)
			snap := services.QueueSnapshot{
				BroadcastPending:   depths["queue"] + depths["processing"] + depths["fallback"],
				ChannelPostPending: channelPostFallbackPending(),
				Available:          berr == nil,
			}
			if dead, ok := depths["dead"]; ok {
				snap.DeadBroadcast = dead
				snap.DeadKnown = true
			}
			client := cache.GetRedisClient()
			if client == nil {
				snap.Available = false
				snap.DeadKnown = false
				return snap, errors.New("redis indisponível")
			}
			for _, key := range []string{"channelpost:queue:v1", "channelpost:processing:v1"} {
				n, lerr := client.LLen(ctx, key).Result()
				if lerr != nil {
					snap.Available = false
					snap.DeadKnown = false
					return snap, lerr
				}
				snap.ChannelPostPending += n
			}
			n, lerr := client.LLen(ctx, "channelpost:dead:v1").Result()
			if lerr != nil {
				snap.Available = false
				snap.DeadKnown = false
				return snap, lerr
			}
			snap.DeadChannelPost = n
			if berr != nil {
				snap.Available = false
				snap.DeadKnown = false
				return snap, berr
			}
			snap.DeadKnown = true
			return snap, nil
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
	adminPanelService.SetChannelEventService(channelEventService)
	// Desfecho final de cada job: conta no lote (sent/failed/
	// unreachable/discarded), marca usuário inalcançável, fecha o
	// lote com evento e — com exclusão automática — entra como
	// failed na conta do auto-delete quando a mensagem nunca foi
	// enviada (sem isso deleted+failed nunca alcança enqueued e o
	// evento agregado nunca fecha, A5).
	broadcastQueue.SetOutcomeHook(func(job BroadcastJob, outcome BroadcastJobOutcome, outcomeErr error) {
		// Prazos SEPARADOS por parte: compartilhar um ctx de 5s
		// fazia a segunda parte (auto-delete) morrer quando a
		// primeira consumia o prazo. E o auto-delete só dispara
		// com o claim do desfecho ganho (claimed): reprocessamento
		// não duplica linha nem conta.
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		claimed := adminPanelService.RecordBroadcastJobOutcome(ctx, job.ID, job.BroadcastID, job.ActorID, job.ChatID,
			repositories.BroadcastOutcome(outcome), job.Direct)
		cancel()
		if !claimed || outcome == BroadcastOutcomeSent || job.DeleteAfterMinutes <= 0 || job.BroadcastID == "" {
			return
		}
		reason := "envio falhou definitivamente (dead-letter)"
		switch outcome {
		case BroadcastOutcomeUnreachable:
			reason = "destinatário inalcançável (erro permanente)"
		case BroadcastOutcomeDiscarded:
			reason = "descartado na revalidação do envio"
			if outcomeErr != nil {
				reason = outcomeErr.Error()
			}
		case BroadcastOutcomeFailed:
			if job.InvalidRaw != "" && outcomeErr != nil {
				reason = "job inválido na fila: " + outcomeErr.Error()
			}
		}
		adCtx, adCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer adCancel()
		if err := autoDeleteService.RecordBroadcastAutoDeleteFailure(adCtx, job.BroadcastID, job.ActorID, job.ChatID, 0, reason); err != nil {
			logger.ErrorCtx(adCtx, "APP", "Broadcast: falha ao registrar exclusão perdida do lote %s: %v", job.BroadcastID, err)
		}
	})
	adminPanelService.SetBroadcastAutoDeleteCloser(func(ctx context.Context, broadcastID string, actorID int64) {
		adCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		autoDeleteService.ReconcileBroadcastAutoDelete(adCtx, broadcastID, actorID)
	})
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
// processem a mesma postagem. Todos os workers entram no bgWg: o
// shutdown (WaitBackground) espera o job em andamento terminar
// antes de fechar Redis/DB (A14).
func (c *AppContainer) StartBackground(ctx context.Context) {
	c.startOnce.Do(func() {
		c.syncFixedPostBuilderSession(ctx)
		c.spawn(ctx, func() { c.ChannelEventService.StartCleanupScheduler(ctx, c.ServerService.GetLogRetentionDays) })
		c.spawn(ctx, func() { c.RetentionService.StartCleanupScheduler(ctx) })
		c.startBroadcastWorkers(ctx, 5)

		// Reconstruir filas Redis no startup a partir dos registros pendentes no PostgreSQL
		if err := c.SchedulerService.RebuildQueue(ctx); err != nil {
			logger.ErrorCtx(ctx, "APP", "Erro ao reconstruir fila do scheduler: %v", err)
		}

		if err := c.AutoDeleteService.RebuildQueue(ctx); err != nil {
			logger.ErrorCtx(ctx, "APP", "Erro ao reconstruir fila do autodelete: %v", err)
		}

		c.spawn(ctx, func() { c.SchedulerService.Start(ctx) })
		c.spawn(ctx, func() { c.AutoDeleteService.Start(ctx) })
		c.spawn(ctx, func() { c.AdminAlertWatcher.Start(ctx) })
		c.spawn(ctx, func() { c.startDailyBackup(ctx) })
	})
}

func (c *AppContainer) spawn(ctx context.Context, fn func()) {
	c.bgWg.Add(1)
	go func() {
		defer c.bgWg.Done()
		fn()
	}()
}

// WaitBackground espera os workers de fundo encerrarem (o ctx de
// shutdown já foi cancelado) até o prazo. Retorna false se estourou
// — job em andamento segue pelo claim expirado no próximo boot
// (at-least-once), mas Redis/DB não fecham embaixo dele no caminho
// normal.
func (c *AppContainer) WaitBackground(timeout time.Duration) bool {
	done := make(chan struct{})
	go func() {
		c.bgWg.Wait()
		if c.BroadcastQueue != nil {
			c.BroadcastQueue.Wait()
		}
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-time.After(timeout):
		return false
	}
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

// validateBroadcastJob revalida na execução (não só no enqueue):
// usuário/canal pode ter sido blacklistado, desconectado ou o ator
// rebaixado entre o enqueue e o envio — inclusive em replay de
// dead-letter. Retorna (false, nil) para descartar o job sem retry
// SOMENTE em fato definitivo (não existe, blacklist, sem tier,
// imageUrl inválida); erro transitório (banco/DNS fora) volta como
// erro para a fila tentar de novo — antes qualquer erro de banco
// descartava o job definitivamente.
// validateBroadcastJob devolve (motivoDescarte, erroTransitório):
// motivo não-vazio = descarte definitivo com o motivo preservado.
func (c *AppContainer) validateBroadcastJob(ctx context.Context, job BroadcastJob) (string, error) {
	if job.ActorID != 0 && job.ActorID != config.OwnerID {
		actor, err := c.UserService.GetUserByID(ctx, job.ActorID)
		if err != nil {
			if services.IsNotFound(err) {
				return "ator não existe mais", nil
			}
			return "", err
		}
		if actor.IsBlacklisted || !actor.IsAdmin {
			logger.WarnCtx(ctx, "APP", "Broadcast descartado: ator %d sem tier admin/blacklistado", job.ActorID)
			return "ator sem tier admin ou na blacklist", nil
		}
	}
	// imageUrl é revalidada na execução (job legado/replay pode ter
	// URL que nunca passou pela validação do enqueue, e o DNS pode
	// ter mudado para IP interno desde então).
	if strings.HasPrefix(job.ImageUrl, "http://") || strings.HasPrefix(job.ImageUrl, "https://") {
		if err := utils.ValidatePublicHTTPSImageURL(ctx, job.ImageUrl); err != nil {
			if errors.Is(err, utils.ErrImageURLInvalid) {
				logger.WarnCtx(ctx, "APP", "Broadcast descartado: imageUrl inválida/interna")
				return "imageUrl inválida ou interna", nil
			}
			return "", err // DNS transitório: retry
		}
	}
	if job.ChatID > 0 {
		user, err := c.UserService.GetUserByID(ctx, job.ChatID)
		if err != nil {
			if services.IsNotFound(err) {
				logger.WarnCtx(ctx, "APP", "Broadcast descartado: usuário %d não registrado", job.ChatID)
				return "usuário não registrado", nil
			}
			return "", err
		}
		if user.IsBlacklisted {
			logger.WarnCtx(ctx, "APP", "Broadcast descartado: usuário %d na blacklist", job.ChatID)
			return "usuário na blacklist", nil
		}
		return "", nil
	}
	ownerID, err := c.ChannelService.GetChannelOwnerID(ctx, job.ChatID)
	if err != nil {
		if services.IsNotFound(err) {
			logger.WarnCtx(ctx, "APP", "Broadcast descartado: canal %d não registrado/desconectado", job.ChatID)
			return "canal não registrado ou desconectado", nil
		}
		return "", err
	}
	owner, err := c.UserService.GetUserByID(ctx, ownerID)
	if err != nil && !services.IsNotFound(err) {
		return "", err
	}
	if err == nil && owner.IsBlacklisted {
		logger.WarnCtx(ctx, "APP", "Broadcast descartado: dono do canal %d na blacklist", job.ChatID)
		return "dono do canal na blacklist", nil
	}
	return "", nil
}

// sendBroadcast envia um job de broadcast pelo Telegram (texto ou mídia com botões).
func (c *AppContainer) sendBroadcast(ctx context.Context, job BroadcastJob) error {
	if reason, err := c.validateBroadcastJob(ctx, job); err != nil {
		return err
	} else if reason != "" {
		// Descartado na revalidação: desfecho final discarded com
		// o motivo preservado (fila dá ack sem retry/dead-letter;
		// o hook conta no lote e fecha a conta do auto-delete).
		return DiscardBroadcastJob(reason)
	}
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
		// Prazo próprio desacoplado do envio: o ctx do send pode
		// estar no fim e matar o agendamento/registro.
		schedCtx, schedCancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		serr := c.AutoDeleteService.ScheduleBroadcastAutoDelete(schedCtx, job.BroadcastID, job.ActorID, job.ChatID, msg.MessageID, job.DeleteAfterMinutes)
		schedCancel()
		if serr != nil {
			logger.ErrorCtx(ctx, "APP", "Broadcast: falha ao agendar exclusão da mensagem %d no chat %d: %v", msg.MessageID, job.ChatID, serr)
			// Entra na conta do lote como failed (A5): a mensagem
			// fica, mas o evento agregado fecha com a falha visível.
			recCtx, recCancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			rerr := c.AutoDeleteService.RecordBroadcastAutoDeleteFailure(recCtx, job.BroadcastID, job.ActorID, job.ChatID, msg.MessageID, "falha ao agendar exclusão: "+serr.Error())
			recCancel()
			if rerr != nil {
				logger.ErrorCtx(ctx, "APP", "Broadcast: falha ao registrar exclusão perdida do lote %s: %v", job.BroadcastID, rerr)
			}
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
