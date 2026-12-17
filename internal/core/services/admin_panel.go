package services

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
	"github.com/leirbagxis/FreddyBot/pkg/errors"
)

// AdminPanelService serve o Painel Admin: retrato de monitoramento,
// configuração de alertas e backup essencial. As filas Redis entram
// por função injetada (o container conhece as chaves; services não
// importa container nem channelPost).
type AdminPanelService struct {
	repo        *repositories.AdminPanelRepository
	queues      QueueSnapshotFn
	deadLetters DeadLetterSnapshotFn
	nowFn       func() time.Time
}

// QueueSnapshotFn devolve jobs pendentes (broadcast + channelPost,
// fila + processamento + fallback) e o tamanho das dead-letters.
type QueueSnapshotFn func(ctx context.Context) (pending, deadBroadcast, deadChannelPost int64, err error)

// DeadLetterSnapshotFn devolve um retrato das dead-letters para o
// backup essencial (payloads crus, já com teto de itens).
type DeadLetterSnapshotFn func(ctx context.Context) (items map[string][]json.RawMessage, totals map[string]int64, err error)

func NewAdminPanelService(repo *repositories.AdminPanelRepository, queues QueueSnapshotFn, deadLetters DeadLetterSnapshotFn) *AdminPanelService {
	return &AdminPanelService{repo: repo, queues: queues, deadLetters: deadLetters, nowFn: time.Now}
}

// adminPanelLocation é o fuso do "hoje" do painel e do resumo
// diário: o owner opera no Brasil; o servidor roda em UTC.
func adminPanelLocation() *time.Location {
	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		return time.UTC
	}
	return loc
}

// MonitoringSummary é o data de GET /api/admin/monitoring/summary.
type MonitoringSummary struct {
	PostsToday             int64
	ErrorsToday            int64
	ActiveChannelsToday    int64
	QueuePending           int64
	DeadLettersBroadcast   int64
	DeadLettersChannelPost int64
}

// MonitoringSummary agrega channel_events do dia (America/Sao_Paulo)
// com as filas Redis. Redis fora não zera o retrato do banco: as
// contagens de fila vêm 0 e o erro é logado pelo chamador via err
// parcial — aqui devolvemos o que deu para ler.
func (s *AdminPanelService) MonitoringSummary(ctx context.Context) (MonitoringSummary, error) {
	now := s.nowFn().In(adminPanelLocation())
	from := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	agg, err := s.repo.DayAggregates(ctx, from, from.AddDate(0, 0, 1))
	if err != nil {
		return MonitoringSummary{}, err
	}
	out := MonitoringSummary{
		PostsToday:          agg.Posts,
		ErrorsToday:         agg.Errors,
		ActiveChannelsToday: agg.ActiveChannels,
	}
	if s.queues != nil {
		pending, deadBroadcast, deadChannelPost, qerr := s.queues(ctx)
		if qerr == nil {
			out.QueuePending = pending
			out.DeadLettersBroadcast = deadBroadcast
			out.DeadLettersChannelPost = deadChannelPost
		}
	}
	return out, nil
}

// AlertConfig é a configuração de alertas no formato da API
// (GET/PUT /api/admin/alerts).
type AlertConfig struct {
	EnabledErrosSeguidos   bool
	EnabledBotRemovido     bool
	EnabledDeadLetter      bool
	EnabledCanalParado     bool
	EnabledBroadcastFalhas bool
	LimiarErros            int
	LimiarMinutos          int
	SilencioMinutos        int
	ResumoDiario           bool
	ResumoHorario          string
}

func alertConfigFromModel(m *models.AdminAlertConfig) AlertConfig {
	return AlertConfig{
		EnabledErrosSeguidos:   m.EnabledErrosSeguidos,
		EnabledBotRemovido:     m.EnabledBotRemovido,
		EnabledDeadLetter:      m.EnabledDeadLetter,
		EnabledCanalParado:     m.EnabledCanalParado,
		EnabledBroadcastFalhas: m.EnabledBroadcastFalhas,
		LimiarErros:            m.LimiarErros,
		LimiarMinutos:          m.LimiarMinutos,
		SilencioMinutos:        m.SilencioMinutos,
		ResumoDiario:           m.ResumoDiario,
		ResumoHorario:          m.ResumoHorario,
	}
}

func (c AlertConfig) toModel() *models.AdminAlertConfig {
	return &models.AdminAlertConfig{
		ID:                     1,
		EnabledErrosSeguidos:   c.EnabledErrosSeguidos,
		EnabledBotRemovido:     c.EnabledBotRemovido,
		EnabledDeadLetter:      c.EnabledDeadLetter,
		EnabledCanalParado:     c.EnabledCanalParado,
		EnabledBroadcastFalhas: c.EnabledBroadcastFalhas,
		LimiarErros:            c.LimiarErros,
		LimiarMinutos:          c.LimiarMinutos,
		SilencioMinutos:        c.SilencioMinutos,
		ResumoDiario:           c.ResumoDiario,
		ResumoHorario:          c.ResumoHorario,
	}
}

// ValidateAlertConfig confere os limites antes de gravar (400).
func ValidateAlertConfig(c AlertConfig) string {
	switch {
	case c.LimiarErros < 1 || c.LimiarErros > 1000:
		return "limiarErros deve estar entre 1 e 1000"
	case c.LimiarMinutos < 1 || c.LimiarMinutos > 10080:
		return "limiarMinutos deve estar entre 1 e 10080"
	case c.SilencioMinutos < 0 || c.SilencioMinutos > 43200:
		return "silencioMinutos deve estar entre 0 e 43200"
	}
	if _, err := time.Parse("15:04", strings.TrimSpace(c.ResumoHorario)); err != nil {
		return "resumoHorario deve estar no formato HH:MM"
	}
	return ""
}

func (s *AdminPanelService) GetAlertConfig(ctx context.Context) (AlertConfig, error) {
	cfg, err := s.repo.GetAlertConfig(ctx)
	if err != nil {
		return AlertConfig{}, err
	}
	return alertConfigFromModel(cfg), nil
}

func (s *AdminPanelService) SaveAlertConfig(ctx context.Context, c AlertConfig) (AlertConfig, error) {
	c.ResumoHorario = strings.TrimSpace(c.ResumoHorario)
	if msg := ValidateAlertConfig(c); msg != "" {
		return AlertConfig{}, errors.BadRequest(msg)
	}
	if err := s.repo.SaveAlertConfig(ctx, c.toModel()); err != nil {
		return AlertConfig{}, err
	}
	return c, nil
}

// BackupStatus é o data de GET /api/admin/backup/status.
type BackupStatus struct {
	LastBackupAt  *time.Time
	LastSizeBytes int64
}

func (s *AdminPanelService) BackupStatus(ctx context.Context) (BackupStatus, error) {
	rec, err := s.repo.LastBackupRecord(ctx)
	if err != nil {
		return BackupStatus{}, err
	}
	if rec == nil {
		return BackupStatus{}, nil
	}
	at := rec.CreatedAt
	return BackupStatus{LastBackupAt: &at, LastSizeBytes: rec.SizeBytes}, nil
}

// essentialBackupPackage é o pacote leve do backup do painel:
// usuários, canais (com botões/legendas/separadores), templates,
// config, auditoria, resumo diário agregado e retrato das
// dead-letters. Eventos brutos de channel_events NÃO entram (é o
// que estourava a importação no Aiven) e métricas vivas do
// Prometheus seguem fora, no /metrics intacto.
type essentialBackupPackage struct {
	Kind                   string                             `json:"kind"`
	Version                int                                `json:"version"`
	CreatedAt              time.Time                          `json:"createdAt"`
	Users                  []models.User                      `json:"users"`
	Channels               []models.Channel                   `json:"channels"`
	Buttons                []models.Button                    `json:"buttons"`
	DefaultCaptions        []models.DefaultCaption            `json:"defaultCaptions"`
	Separators             []models.Separator                 `json:"separators"`
	CustomCaptions         []models.CustomCaption             `json:"customCaptions"`
	CustomCaptionButtons   []models.CustomCaptionButton       `json:"customCaptionButtons"`
	PostTemplates          []models.UserPostTemplate          `json:"postTemplates"`
	CaptionTemplates       []models.UserCaptionTemplate       `json:"captionTemplates"`
	CaptionTemplateButtons []models.UserCaptionTemplateButton `json:"captionTemplateButtons"`
	ServerConfig           []models.ServerConfig              `json:"serverConfig"`
	AlertConfig            []models.AdminAlertConfig          `json:"alertConfig"`
	AuditEvents            []models.ChannelEvent              `json:"auditEvents"`
	DailySummary           []dailySummaryEntry                `json:"dailySummary"`
	DeadLetters            deadLetterSnapshot                 `json:"deadLetters"`
}

type dailySummaryEntry struct {
	Day            string `json:"day"`
	Posts          int64  `json:"posts"`
	Errors         int64  `json:"errors"`
	ActiveChannels int64  `json:"activeChannels"`
}

type deadLetterSnapshot struct {
	Totals map[string]int64             `json:"totals"`
	Items  map[string][]json.RawMessage `json:"items,omitempty"`
	Error  string                       `json:"error,omitempty"`
}

// BuildEssentialBackup monta o pacote JSON e devolve
// (filename, conteúdo). Não grava registro nem sobe para o R2:
// quem chama decide o destino e registra com RecordBackup.
func (s *AdminPanelService) BuildEssentialBackup(ctx context.Context) (string, []byte, error) {
	data, err := s.repo.LoadEssentialBackupData(ctx)
	if err != nil {
		return "", nil, err
	}
	now := s.nowFn().UTC()
	summaries, err := s.repo.DailySummaries(ctx, now.AddDate(0, 0, -90))
	if err != nil {
		return "", nil, err
	}
	daily := make([]dailySummaryEntry, 0, len(summaries))
	for _, row := range summaries {
		daily = append(daily, dailySummaryEntry{
			Day: row.Day, Posts: row.Posts, Errors: row.Errors, ActiveChannels: row.ActiveChannels,
		})
	}

	snapshot := deadLetterSnapshot{Totals: map[string]int64{}}
	if s.deadLetters != nil {
		items, totals, derr := s.deadLetters(ctx)
		if derr != nil {
			// Retrato indisponível não invalida o pacote essencial.
			snapshot.Error = derr.Error()
		} else {
			snapshot.Items = items
			snapshot.Totals = totals
		}
	}

	pkg := essentialBackupPackage{
		Kind:                   "legendasbot-backup-essencial",
		Version:                1,
		CreatedAt:              now,
		Users:                  data.Users,
		Channels:               data.Channels,
		Buttons:                data.Buttons,
		DefaultCaptions:        data.DefaultCaptions,
		Separators:             data.Separators,
		CustomCaptions:         data.CustomCaptions,
		CustomCaptionButtons:   data.CustomCaptionButtons,
		PostTemplates:          data.PostTemplates,
		CaptionTemplates:       data.CaptionTemplates,
		CaptionTemplateButtons: data.CaptionTemplateButtons,
		ServerConfig:           data.ServerConfig,
		AlertConfig:            data.AlertConfig,
		AuditEvents:            data.AuditEvents,
		DailySummary:           daily,
		DeadLetters:            snapshot,
	}
	content, err := json.MarshalIndent(pkg, "", "  ")
	if err != nil {
		return "", nil, err
	}
	filename := fmt.Sprintf("legendasbot-essencial-%s.json", now.Format("2006-01-02_15-04-05"))
	return filename, content, nil
}

// RecordBackup grava o registro que alimenta o status.
func (s *AdminPanelService) RecordBackup(ctx context.Context, filename string, sizeBytes int64) error {
	return s.repo.CreateBackupRecord(ctx, &models.AdminBackupRecord{
		Filename: filename, SizeBytes: sizeBytes,
	})
}
