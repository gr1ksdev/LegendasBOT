package repositories

import (
	"context"
	"errors"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// AdminPanelRepository concentra as consultas do Painel Admin
// (monitoramento, alertas, backup essencial, lotes de broadcast).
// Só leitura/agregação sobre channel_events — o /metrics Prometheus
// continua sendo a fonte de séries, aqui é o retrato do dia.
type AdminPanelRepository struct {
	db *gorm.DB
}

func NewAdminPanelRepository(db *gorm.DB) *AdminPanelRepository {
	return &AdminPanelRepository{db: db}
}

// DayAggregates é o retrato de um dia em channel_events.
type DayAggregates struct {
	Posts          int64
	Errors         int64
	ActiveChannels int64
}

// DayAggregates conta, em [from, to): posts processados com sucesso
// (post_processed/postbuilder_sent_to_channel), eventos de erro e
// canais distintos com atividade. Auditoria admin fica fora: não é
// post nem erro operacional do pipeline.
func (r *AdminPanelRepository) DayAggregates(ctx context.Context, from, to time.Time) (DayAggregates, error) {
	var out DayAggregates
	base := func() *gorm.DB {
		return r.db.WithContext(ctx).Model(&models.ChannelEvent{}).
			Where("created_at >= ? AND created_at < ?", from, to).
			Where("source <> ?", "admin_audit")
	}
	if err := base().
		Where("status = ? AND event_type IN ?", "success", []string{"post_processed", "postbuilder_sent_to_channel"}).
		Count(&out.Posts).Error; err != nil {
		return out, err
	}
	if err := base().Where("status = ?", "error").Count(&out.Errors).Error; err != nil {
		return out, err
	}
	if err := base().Where("channel_id <> 0").
		Distinct("channel_id").Count(&out.ActiveChannels).Error; err != nil {
		return out, err
	}
	return out, nil
}

// ChannelErrorCount é a contagem de erros recentes de um canal.
type ChannelErrorCount struct {
	ChannelID    int64
	ChannelTitle string
	Errors       int64
	LastError    string
}

// RecentChannelErrors agrupa eventos de erro desde `since` por
// canal, só os com pelo menos minErrors (alerta de erros seguidos).
func (r *AdminPanelRepository) RecentChannelErrors(ctx context.Context, since time.Time, minErrors int) ([]ChannelErrorCount, error) {
	var rows []ChannelErrorCount
	err := r.db.WithContext(ctx).Model(&models.ChannelEvent{}).
		Select("channel_id, MAX(channel_title) AS channel_title, COUNT(*) AS errors, MAX(error_message) AS last_error").
		Where("created_at >= ? AND status = ? AND channel_id <> 0 AND source <> ?", since, "error", "admin_audit").
		Group("channel_id").
		Having("COUNT(*) >= ?", minErrors).
		Order("errors DESC").
		Limit(50).
		Scan(&rows).Error
	return rows, err
}

// PermissionErrorChannels lista canais com erro de permissão
// repetido (bot perdeu admin / sem direitos) desde `since`.
func (r *AdminPanelRepository) PermissionErrorChannels(ctx context.Context, since time.Time, minErrors int) ([]ChannelErrorCount, error) {
	var rows []ChannelErrorCount
	err := r.db.WithContext(ctx).Model(&models.ChannelEvent{}).
		Select("channel_id, MAX(channel_title) AS channel_title, COUNT(*) AS errors, MAX(error_message) AS last_error").
		Where("created_at >= ? AND channel_id <> 0", since).
		Where("event_type = ? OR LOWER(error_message) LIKE ? OR LOWER(error_message) LIKE ? OR LOWER(error_message) LIKE ?",
			"permission_missing", "%not enough rights%", "%chat_admin_required%", "%bot was kicked%").
		Group("channel_id").
		Having("COUNT(*) >= ?", minErrors).
		Order("errors DESC").
		Limit(50).
		Scan(&rows).Error
	return rows, err
}

// RecentBotMembershipEvents devolve eventos de bot removido/perdeu
// admin gravados pelo middleware de MyChatMember desde `since`.
func (r *AdminPanelRepository) RecentBotMembershipEvents(ctx context.Context, since time.Time) ([]models.ChannelEvent, error) {
	var events []models.ChannelEvent
	err := r.db.WithContext(ctx).
		Where("created_at >= ? AND event_type IN ?", since, []string{"bot_removed", "bot_lost_admin"}).
		Order("created_at DESC").
		Limit(50).
		Find(&events).Error
	return events, err
}

// StaleChannel é um canal que postava e parou.
type StaleChannel struct {
	ChannelID    int64
	ChannelTitle string
	LastPostAt   time.Time
}

// StaleChannels lista canais cujo último post com sucesso é
// anterior a `staleBefore`, mas que postaram depois de
// `postedAfter` (ou seja: postavam antes, pararam agora — canal
// morto há meses não alerta para sempre).
func (r *AdminPanelRepository) StaleChannels(ctx context.Context, postedAfter, staleBefore time.Time) ([]StaleChannel, error) {
	var rows []StaleChannel
	err := r.db.WithContext(ctx).Model(&models.ChannelEvent{}).
		Select("channel_id, MAX(channel_title) AS channel_title, MAX(created_at) AS last_post_at").
		Where("status = ? AND event_type IN ? AND channel_id <> 0",
			"success", []string{"post_processed", "postbuilder_sent_to_channel"}).
		Group("channel_id").
		Having("MAX(created_at) >= ? AND MAX(created_at) < ?", postedAfter, staleBefore).
		Order("last_post_at ASC").
		Limit(50).
		Scan(&rows).Error
	return rows, err
}

// RecentBroadcastAutoDeleteFailures soma falhas dos eventos
// broadcast_auto_delete desde `since` (metadata JSON com "failed").
// O parse fica no service; aqui devolvemos os eventos crus (poucos).
func (r *AdminPanelRepository) RecentBroadcastAutoDeleteEvents(ctx context.Context, since time.Time) ([]models.ChannelEvent, error) {
	var events []models.ChannelEvent
	err := r.db.WithContext(ctx).
		Where("created_at >= ? AND source = ? AND event_type = ?", since, "admin_audit", "broadcast_auto_delete").
		Order("created_at DESC").
		Limit(100).
		Find(&events).Error
	return events, err
}

// NewChannelsBetween conta canais criados em [from, to) (resumo diário).
func (r *AdminPanelRepository) NewChannelsBetween(ctx context.Context, from, to time.Time) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&models.Channel{}).
		Where("created_at >= ? AND created_at < ?", from, to).Count(&n).Error
	return n, err
}

// --- Alertas: config singleton + cooldown ---

// GetAlertConfig devolve a config (ID=1), criando com defaults na
// primeira leitura.
func (r *AdminPanelRepository) GetAlertConfig(ctx context.Context) (*models.AdminAlertConfig, error) {
	var cfg models.AdminAlertConfig
	err := r.db.WithContext(ctx).First(&cfg, 1).Error
	if err == nil {
		return &cfg, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	cfg = DefaultAlertConfig()
	if err := r.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&cfg).Error; err != nil {
		return nil, err
	}
	if err := r.db.WithContext(ctx).First(&cfg, 1).Error; err != nil {
		return nil, err
	}
	return &cfg, nil
}

// DefaultAlertConfig são os defaults exibidos no mock aprovado.
func DefaultAlertConfig() models.AdminAlertConfig {
	return models.AdminAlertConfig{
		ID:                     1,
		EnabledErrosSeguidos:   true,
		EnabledBotRemovido:     true,
		EnabledDeadLetter:      true,
		EnabledCanalParado:     true,
		EnabledBroadcastFalhas: true,
		LimiarErros:            5,
		LimiarMinutos:          30,
		SilencioMinutos:        360,
		ResumoDiario:           true,
		ResumoHorario:          "08:00",
	}
}

// SaveAlertConfig grava a config singleton (ID=1). Updates com mapa
// explícito: upsert UpdateAll do GORM ignora zero-values e um
// toggle desligado (false) nunca gravaria.
func (r *AdminPanelRepository) SaveAlertConfig(ctx context.Context, cfg *models.AdminAlertConfig) error {
	if _, err := r.GetAlertConfig(ctx); err != nil {
		return err
	}
	cfg.ID = 1
	return r.db.WithContext(ctx).Model(&models.AdminAlertConfig{}).
		Where("id = ?", 1).
		Updates(map[string]any{
			"enabled_erros_seguidos":   cfg.EnabledErrosSeguidos,
			"enabled_bot_removido":     cfg.EnabledBotRemovido,
			"enabled_dead_letter":      cfg.EnabledDeadLetter,
			"enabled_canal_parado":     cfg.EnabledCanalParado,
			"enabled_broadcast_falhas": cfg.EnabledBroadcastFalhas,
			"limiar_erros":             cfg.LimiarErros,
			"limiar_minutos":           cfg.LimiarMinutos,
			"silencio_minutos":         cfg.SilencioMinutos,
			"resumo_diario":            cfg.ResumoDiario,
			"resumo_horario":           cfg.ResumoHorario,
			"updated_at":               time.Now().UTC(),
		}).Error
}

// ClaimAlert tenta reivindicar o envio de um alerta: só vence quem
// gravar last_sent_at=now quando a linha não existe ou o último
// envio é anterior a `notBefore` (cooldown vencido). É o dedup
// persistente entre restarts/instâncias — UPDATE condicional, sem
// janela de corrida entre SELECT e INSERT.
func (r *AdminPanelRepository) ClaimAlert(ctx context.Context, key string, now, notBefore time.Time) (bool, error) {
	// Linha nova: insert vence; conflito cai para o update condicional.
	res := r.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).
		Create(&models.AdminAlertState{Key: key, LastSentAt: now})
	if res.Error != nil {
		return false, res.Error
	}
	if res.RowsAffected == 1 {
		return true, nil
	}
	res = r.db.WithContext(ctx).Model(&models.AdminAlertState{}).
		Where("key = ? AND last_sent_at <= ?", key, notBefore).
		Updates(map[string]any{"last_sent_at": now, "updated_at": now})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

// --- Broadcast batches ---

func (r *AdminPanelRepository) CreateBroadcastBatch(ctx context.Context, batch *models.BroadcastBatch) error {
	return r.db.WithContext(ctx).Create(batch).Error
}

func (r *AdminPanelRepository) SetBroadcastBatchEnqueued(ctx context.Context, id string, enqueued int) error {
	return r.db.WithContext(ctx).Model(&models.BroadcastBatch{}).
		Where("id = ?", id).Update("enqueued", enqueued).Error
}

// --- Backup essencial ---

func (r *AdminPanelRepository) CreateBackupRecord(ctx context.Context, rec *models.AdminBackupRecord) error {
	return r.db.WithContext(ctx).Create(rec).Error
}

// LastBackupRecord devolve o backup essencial mais recente (nil, nil
// se nunca houve).
func (r *AdminPanelRepository) LastBackupRecord(ctx context.Context) (*models.AdminBackupRecord, error) {
	var rec models.AdminBackupRecord
	err := r.db.WithContext(ctx).Order("created_at DESC, id DESC").First(&rec).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

// EssentialBackupData é tudo que entra no pacote essencial. Note o
// que NÃO está aqui: channel_events brutos (só a auditoria
// admin_audit) e métricas vivas do Prometheus.
type EssentialBackupData struct {
	Users                  []models.User
	Channels               []models.Channel
	Buttons                []models.Button
	DefaultCaptions        []models.DefaultCaption
	Separators             []models.Separator
	CustomCaptions         []models.CustomCaption
	CustomCaptionButtons   []models.CustomCaptionButton
	PostTemplates          []models.UserPostTemplate
	CaptionTemplates       []models.UserCaptionTemplate
	CaptionTemplateButtons []models.UserCaptionTemplateButton
	ServerConfig           []models.ServerConfig
	AlertConfig            []models.AdminAlertConfig
	AuditEvents            []models.ChannelEvent
}

// LoadEssentialBackupData carrega as tabelas essenciais. Relações
// (Channels dentro de User etc.) não são preloadadas: cada tabela
// vai plana, como num dump.
func (r *AdminPanelRepository) LoadEssentialBackupData(ctx context.Context) (*EssentialBackupData, error) {
	data := &EssentialBackupData{}
	loads := []struct {
		dest  any
		where string
		args  []any
	}{
		{&data.Users, "", nil},
		{&data.Channels, "", nil},
		{&data.Buttons, "", nil},
		{&data.DefaultCaptions, "", nil},
		{&data.Separators, "", nil},
		{&data.CustomCaptions, "", nil},
		{&data.CustomCaptionButtons, "", nil},
		{&data.PostTemplates, "", nil},
		{&data.CaptionTemplates, "", nil},
		{&data.CaptionTemplateButtons, "", nil},
		{&data.ServerConfig, "", nil},
		{&data.AlertConfig, "", nil},
		{&data.AuditEvents, "source = ?", []any{"admin_audit"}},
	}
	for _, load := range loads {
		q := r.db.WithContext(ctx)
		if load.where != "" {
			q = q.Where(load.where, load.args...)
		}
		if err := q.Find(load.dest).Error; err != nil {
			return nil, err
		}
	}
	return data, nil
}

// DailySummaryRow é uma linha do resumo diário agregado do backup.
type DailySummaryRow struct {
	Day            string
	Posts          int64
	Errors         int64
	ActiveChannels int64
}

// DailySummaries agrega channel_events por dia nos últimos `days`
// dias (resumo, não os eventos brutos). DATE(created_at) funciona
// em Postgres e SQLite; o fuso é o do banco (UTC em produção).
func (r *AdminPanelRepository) DailySummaries(ctx context.Context, since time.Time) ([]DailySummaryRow, error) {
	var rows []DailySummaryRow
	err := r.db.WithContext(ctx).Model(&models.ChannelEvent{}).
		Select(`DATE(created_at) AS day,
			SUM(CASE WHEN status = 'success' AND event_type IN ('post_processed','postbuilder_sent_to_channel') THEN 1 ELSE 0 END) AS posts,
			SUM(CASE WHEN status = 'error' THEN 1 ELSE 0 END) AS errors,
			COUNT(DISTINCT CASE WHEN channel_id <> 0 THEN channel_id END) AS active_channels`).
		Where("created_at >= ? AND source <> ?", since, "admin_audit").
		Group("DATE(created_at)").
		Order("day ASC").
		Scan(&rows).Error
	return rows, err
}
