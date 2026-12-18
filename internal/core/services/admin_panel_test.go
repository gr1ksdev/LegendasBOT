package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
	"github.com/mymmrac/telego"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func setupAdminPanelTest(t *testing.T) (*gorm.DB, *repositories.AdminPanelRepository, *AdminPanelService) {
	t.Helper()
	dsn := fmt.Sprintf("file:admin-panel-test-%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("sqlite: %v", err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	err = db.AutoMigrate(
		&models.User{}, &models.Channel{}, &models.ChannelEvent{}, &models.Button{},
		&models.DefaultCaption{}, &models.MessagePermission{}, &models.ButtonsPermission{},
		&models.Separator{}, &models.CustomCaption{}, &models.CustomCaptionButton{},
		&models.UserPostTemplate{}, &models.UserCaptionTemplate{}, &models.UserCaptionTemplateButton{},
		&models.ServerConfig{}, &models.AdminAlertConfig{}, &models.AdminAlertState{},
		&models.AdminBackupRecord{}, &models.BroadcastBatch{}, &models.BroadcastJobOutcomeRecord{}, &models.AutoDeletePost{},
		&models.ScheduledPost{}, &models.Vote{}, &models.UserEmojiAccess{}, &models.CustomEmoji{},
		&models.ChannelEventDailySummary{},
	)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	repo := repositories.NewAdminPanelRepository(db)
	svc := NewAdminPanelService(repo,
		func(ctx context.Context) (QueueSnapshot, error) {
			return QueueSnapshot{BroadcastPending: 4, ChannelPostPending: 3, DeadBroadcast: 2, DeadChannelPost: 3, DeadKnown: true, Available: true}, nil
		},
		func(ctx context.Context) (map[string][]json.RawMessage, map[string]int64, error) {
			return map[string][]json.RawMessage{"broadcast": {json.RawMessage(`{"chat_id":1}`)}},
				map[string]int64{"broadcast": 2, "channelpost": 3}, nil
		})
	return db, repo, svc
}

func seedEvent(t *testing.T, db *gorm.DB, id string, channelID int64, source, eventType, status string, at time.Time) {
	t.Helper()
	ev := models.ChannelEvent{
		ID: id, ChannelID: channelID, ChannelTitle: "Canal", Source: source,
		EventType: eventType, Status: status, CreatedAt: at,
	}
	if err := db.Create(&ev).Error; err != nil {
		t.Fatalf("seed event %s: %v", id, err)
	}
	// autoCreateTime sobrescreve no Create; força o horário do teste.
	if err := db.Model(&models.ChannelEvent{}).Where("id = ?", id).Update("created_at", at).Error; err != nil {
		t.Fatalf("seed event time %s: %v", id, err)
	}
}

func TestMonitoringSummaryAggregates(t *testing.T) {
	db, _, svc := setupAdminPanelTest(t)
	loc := adminPanelLocation()
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, loc)
	svc.nowFn = func() time.Time { return now }
	today := now.Add(-time.Hour)
	yesterday := now.AddDate(0, 0, -1)

	seedEvent(t, db, "p1", -1001, "channel_post", "post_processed", "success", today)
	seedEvent(t, db, "p2", -1002, "channel_post", "post_processed", "success", today)
	seedEvent(t, db, "p3", -1001, "post_builder", "postbuilder_sent_to_channel", "success", today)
	seedEvent(t, db, "e1", -1001, "channel_post", "post_failed", "error", today)
	seedEvent(t, db, "e2", -1003, "channel_post", "post_failed", "error", today)
	seedEvent(t, db, "old", -1009, "channel_post", "post_processed", "success", yesterday)
	// Auditoria não conta como post/erro/canal ativo.
	seedEvent(t, db, "audit", -1007, "admin_audit", "broadcast_notice", "info", today)

	summary, err := svc.MonitoringSummary(context.Background())
	if err != nil {
		t.Fatalf("summary: %v", err)
	}
	if summary.PostsToday != 3 || summary.ErrorsToday != 2 || summary.ActiveChannelsToday != 3 ||
		summary.QueuePending != 7 || summary.QueueBroadcastPending != 4 ||
		summary.QueueChannelPostPending != 3 || !summary.QueuesAvailable ||
		summary.DeadLettersBroadcast == nil || *summary.DeadLettersBroadcast != 2 ||
		summary.DeadLettersChannelPost == nil || *summary.DeadLettersChannelPost != 3 {
		t.Fatalf("summary = %+v", summary)
	}
}

func TestEssentialBackupExcludesRawEvents(t *testing.T) {
	db, _, svc := setupAdminPanelTest(t)
	ctx := context.Background()
	if err := db.Create(&models.User{UserId: 42, FirstName: "Gabriel"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.Channel{ID: -1001, Title: "Canal", OwnerID: 42}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.UserPostTemplate{ID: "tpl1", OwnerID: 42, Name: "T", TemplateData: "{}"}).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	seedEvent(t, db, "raw1", -1001, "channel_post", "post_processed", "success", now)
	seedEvent(t, db, "raw2", -1001, "channel_post", "post_failed", "error", now)
	seedEvent(t, db, "audit1", 0, "admin_audit", "broadcast_notice", "info", now)

	filename, content, releaseBackup, err := svc.BuildEssentialBackup(ctx)
	if err != nil {
		t.Fatalf("backup: %v", err)
	}
	defer releaseBackup()
	if !strings.HasPrefix(filename, "legendasbot-essencial-") || !strings.HasSuffix(filename, ".json") {
		t.Fatalf("filename = %s", filename)
	}
	var pkg struct {
		Users       []map[string]any `json:"users"`
		Channels    []map[string]any `json:"channels"`
		Templates   []map[string]any `json:"postTemplates"`
		AuditEvents []struct {
			ID     string
			Source string
		} `json:"auditEvents"`
		DailySummary []dailySummaryEntry `json:"dailySummary"`
		DeadLetters  deadLetterSnapshot  `json:"deadLetters"`
	}
	if err := json.Unmarshal(content, &pkg); err != nil {
		t.Fatalf("json do pacote: %v", err)
	}
	if len(pkg.Users) != 1 || len(pkg.Channels) != 1 || len(pkg.Templates) != 1 {
		t.Fatalf("pacote incompleto: users=%d channels=%d templates=%d",
			len(pkg.Users), len(pkg.Channels), len(pkg.Templates))
	}
	// Só auditoria entra; evento bruto de post fica fora.
	if len(pkg.AuditEvents) != 1 || pkg.AuditEvents[0].ID != "audit1" || pkg.AuditEvents[0].Source != "admin_audit" {
		t.Fatalf("auditEvents = %+v", pkg.AuditEvents)
	}
	if strings.Contains(string(content), `"raw1"`) || strings.Contains(string(content), `"raw2"`) {
		t.Fatal("pacote contém evento bruto de channel_events")
	}
	if len(pkg.DailySummary) == 0 || pkg.DailySummary[0].Posts != 1 || pkg.DailySummary[0].Errors != 1 {
		t.Fatalf("dailySummary = %+v", pkg.DailySummary)
	}
	if pkg.DeadLetters.Totals["broadcast"] != 2 {
		t.Fatalf("deadLetters = %+v", pkg.DeadLetters)
	}

	// Status reflete o registro.
	if err := svc.RecordBackup(ctx, filename, int64(len(content))); err != nil {
		t.Fatal(err)
	}
	status, err := svc.BackupStatus(ctx)
	if err != nil || status.LastBackupAt == nil || status.LastSizeBytes != int64(len(content)) {
		t.Fatalf("status = %+v err=%v", status, err)
	}
}

type fakeAlertSender struct {
	sent []*telego.SendMessageParams
}

func (f *fakeAlertSender) SendMessage(ctx context.Context, params *telego.SendMessageParams) (*telego.Message, error) {
	f.sent = append(f.sent, params)
	return &telego.Message{}, nil
}

func TestAdminAlertsCooldownAndDedup(t *testing.T) {
	db, repo, svc := setupAdminPanelTest(t)
	ctx := context.Background()
	loc := adminPanelLocation()
	// 07:00 local: antes do resumo (08:00), só anomalias.
	now := time.Date(2026, 12, 17, 7, 0, 0, 0, loc)

	// 5 erros recentes no canal -1001 (limiar default) + bot removido.
	for i := 0; i < 5; i++ {
		seedEvent(t, db, fmt.Sprintf("err%d", i), -1001, "channel_post", "post_failed", "error", now.Add(-10*time.Minute))
	}
	seedEvent(t, db, "removed", -1002, "channel_post", "bot_removed", "error", now.Add(-time.Hour))

	sender := &fakeAlertSender{}
	watcher := NewAdminAlertWatcher(repo, svc, sender, 999, "https://example.com")
	watcher.EvaluateOnce(ctx, now)
	// erros_seguidos + bot_removido + dead_letter (2+3 no fake de filas).
	if len(sender.sent) != 3 {
		t.Fatalf("alertas enviados = %d, quer 3", len(sender.sent))
	}
	for _, msg := range sender.sent {
		if msg.ChatID.ID != 999 {
			t.Fatalf("alerta para chat errado: %d", msg.ChatID.ID)
		}
		markup, ok := msg.ReplyMarkup.(*telego.InlineKeyboardMarkup)
		if !ok || len(markup.InlineKeyboard) == 0 || markup.InlineKeyboard[0][0].WebApp == nil ||
			!strings.Contains(markup.InlineKeyboard[0][0].WebApp.URL, "/admin/dash?tab=monitoramento") {
			t.Fatalf("alerta sem botão web_app Ver logs: %+v", msg.ReplyMarkup)
		}
	}

	// Segunda rodada imediata: cooldown segura tudo (sem spam).
	watcher.EvaluateOnce(ctx, now.Add(time.Minute))
	if len(sender.sent) != 3 {
		t.Fatalf("cooldown falhou: %d alertas", len(sender.sent))
	}

	// Depois do silêncio (6h default), volta a alertar.
	watcher.EvaluateOnce(ctx, now.Add(6*time.Hour+time.Minute))
	if len(sender.sent) <= 3 {
		t.Fatal("após o silêncio deveria alertar de novo")
	}
}

func TestAdminAlertsDailySummaryOnce(t *testing.T) {
	db, repo, svc := setupAdminPanelTest(t)
	ctx := context.Background()
	loc := adminPanelLocation()
	yesterday := time.Date(2026, 12, 16, 10, 0, 0, 0, loc)
	seedEvent(t, db, "yp", -1001, "channel_post", "post_processed", "success", yesterday)
	if err := db.Create(&models.Channel{ID: -1005, Title: "Novo", OwnerID: 1}).Error; err != nil {
		t.Fatal(err)
	}
	db.Model(&models.Channel{}).Where("id = ?", -1005).Update("created_at", yesterday)

	// Desliga anomalias p/ isolar o resumo.
	cfg, err := svc.GetAlertConfig(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cfg.EnabledErrosSeguidos = false
	cfg.EnabledBotRemovido = false
	cfg.EnabledDeadLetter = false
	cfg.EnabledCanalParado = false
	cfg.EnabledBroadcastFalhas = false
	if _, err := svc.SaveAlertConfig(ctx, cfg); err != nil {
		t.Fatal(err)
	}

	sender := &fakeAlertSender{}
	watcher := NewAdminAlertWatcher(repo, svc, sender, 999, "https://example.com")
	// Antes das 08:00: nada. Depois: um resumo. Repetir: dedup por data.
	watcher.EvaluateOnce(ctx, time.Date(2026, 12, 17, 7, 59, 0, 0, loc))
	if len(sender.sent) != 0 {
		t.Fatalf("resumo antes do horário: %d (%s)", len(sender.sent), sender.sent[0].Text)
	}
	watcher.EvaluateOnce(ctx, time.Date(2026, 12, 17, 8, 1, 0, 0, loc))
	watcher.EvaluateOnce(ctx, time.Date(2026, 12, 17, 9, 0, 0, 0, loc))
	if len(sender.sent) != 1 {
		t.Fatalf("resumos = %d, quer 1", len(sender.sent))
	}
	if !strings.Contains(sender.sent[0].Text, "Resumo de ontem") || !strings.Contains(sender.sent[0].Text, "Posts: <b>1</b>") {
		t.Fatalf("resumo inesperado: %s", sender.sent[0].Text)
	}

	// Mudar o horário rearme o resumo do dia: novo horário ainda
	// hoje envia de novo quando chegar, sem duplicar depois.
	cfg.ResumoHorario = "09:30"
	if _, err := svc.SaveAlertConfig(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	watcher.EvaluateOnce(ctx, time.Date(2026, 12, 17, 9, 29, 0, 0, loc))
	if len(sender.sent) != 1 {
		t.Fatalf("resumo antes do novo horário: %d", len(sender.sent))
	}
	watcher.EvaluateOnce(ctx, time.Date(2026, 12, 17, 9, 31, 0, 0, loc))
	watcher.EvaluateOnce(ctx, time.Date(2026, 12, 17, 10, 0, 0, 0, loc))
	if len(sender.sent) != 2 {
		t.Fatalf("resumos após mudar horário = %d, quer 2", len(sender.sent))
	}
}

func TestValidateAlertConfig(t *testing.T) {
	good := alertConfigFromModel(&models.AdminAlertConfig{
		LimiarErros: 5, LimiarMinutos: 30, SilencioMinutos: 360, ResumoHorario: "08:00",
	})
	if msg := ValidateAlertConfig(good); msg != "" {
		t.Fatalf("config boa recusada: %s", msg)
	}
	for _, mutate := range []func(*AlertConfig){
		func(c *AlertConfig) { c.LimiarErros = 0 },
		func(c *AlertConfig) { c.LimiarMinutos = 0 },
		func(c *AlertConfig) { c.SilencioMinutos = -1 },
		func(c *AlertConfig) { c.ResumoHorario = "25:99" },
		func(c *AlertConfig) { c.ResumoHorario = "" },
	} {
		cfg := good
		mutate(&cfg)
		if msg := ValidateAlertConfig(cfg); msg == "" {
			t.Fatalf("config inválida aceita: %+v", cfg)
		}
	}
}

type fakeDeleter struct {
	deleted []int
	failFor map[int]bool
}

func (f *fakeDeleter) DeleteMessage(ctx context.Context, params *telego.DeleteMessageParams) error {
	if f.failFor[params.MessageID] {
		return errors.New("message can't be deleted")
	}
	f.deleted = append(f.deleted, params.MessageID)
	return nil
}

// Job de exclusão do broadcast: agenda por destinatário, apaga com
// fake sender e registra UM evento agregado ao fechar o lote.
func TestBroadcastAutoDeleteJob(t *testing.T) {
	db, _, _ := setupAdminPanelTest(t)
	ctx := context.Background()
	repo := repositories.NewAutoDeleteRepository(db)
	events := NewChannelEventService(repositories.NewChannelEventRepository(db))
	svc := NewAutoDeleteService(repo, nil, nil)
	deleter := &fakeDeleter{failFor: map[int]bool{103: true}}
	svc.SetMessageDeleter(deleter)
	svc.SetChannelEventService(events)

	if err := db.Create(&models.BroadcastBatch{
		ID: "batch-1", ActorID: 999, Target: "channels", DeleteAfterMinutes: 60, Enqueued: 3,
	}).Error; err != nil {
		t.Fatal(err)
	}
	for _, msgID := range []int{101, 102, 103} {
		if err := svc.ScheduleBroadcastAutoDelete(ctx, "batch-1", 999, -1001, msgID, 60); err != nil {
			t.Fatalf("schedule %d: %v", msgID, err)
		}
	}
	var items []models.AutoDeletePost
	if err := db.Order("message_id ASC").Find(&items).Error; err != nil || len(items) != 3 {
		t.Fatalf("items = %d err=%v", len(items), err)
	}
	for i := range items {
		svc.deleteSinglePost(ctx, &items[i])
	}
	if len(deleter.deleted) != 2 {
		t.Fatalf("apagadas = %v, quer 2", deleter.deleted)
	}
	var audit []models.ChannelEvent
	if err := db.Where("source = ? AND event_type = ?", "admin_audit", "broadcast_auto_delete").Find(&audit).Error; err != nil {
		t.Fatal(err)
	}
	if len(audit) != 1 {
		t.Fatalf("eventos broadcast_auto_delete = %d, quer 1", len(audit))
	}
	var md struct {
		Deleted int64 `json:"deleted"`
		Failed  int64 `json:"failed"`
	}
	if err := json.Unmarshal([]byte(audit[0].Metadata), &md); err != nil || md.Deleted != 2 || md.Failed != 1 {
		t.Fatalf("metadata = %s (deleted=%d failed=%d)", audit[0].Metadata, md.Deleted, md.Failed)
	}
	if audit[0].ActorID != 999 {
		t.Fatalf("actor = %d", audit[0].ActorID)
	}
	// Fechar de novo não duplica o evento (claim do lote).
	svc.maybeRecordBroadcastAutoDelete(ctx, &items[0])
	var count int64
	db.Model(&models.ChannelEvent{}).Where("event_type = ?", "broadcast_auto_delete").Count(&count)
	if count != 1 {
		t.Fatalf("evento duplicado: %d", count)
	}
}

// Guard entre instâncias: lock ocupado em outra instância recusa
// com ErrBackupInProgress; teto de memória recusa pacote gigante.
func TestEssentialBackupGuardETeto(t *testing.T) {
	_, _, svc := setupAdminPanelTest(t)
	ctx := context.Background()
	svc.essentialLockFn = func(ctx context.Context) (func(), bool, error) {
		return nil, false, nil // outra instância é dona
	}
	if _, _, _, err := svc.BuildEssentialBackup(ctx); err != ErrBackupInProgress {
		t.Fatalf("lock de outra instância: err=%v, quer ErrBackupInProgress", err)
	}
	// Guard local foi liberado na recusa: com lock livre, monta.
	released := false
	svc.essentialLockFn = func(ctx context.Context) (func(), bool, error) {
		return func() { released = true }, true, nil
	}
	_, content, release, err := svc.BuildEssentialBackup(ctx)
	if err != nil {
		t.Fatalf("build com lock livre: %v", err)
	}
	if len(content) == 0 || release == nil {
		t.Fatal("pacote vazio ou sem release")
	}
	release()
	if !released {
		t.Fatal("release não liberou o lock distribuído")
	}
	// Teto de memória.
	oldMax := maxEssentialBackupBytes
	maxEssentialBackupBytes = 10
	defer func() { maxEssentialBackupBytes = oldMax }()
	if _, _, _, err := svc.BuildEssentialBackup(ctx); err == nil ||
		!errors.Is(err, ErrEssentialBackupTooLarge) {
		t.Fatalf("acima do teto: err=%v, quer ErrEssentialBackupTooLarge", err)
	}
}
