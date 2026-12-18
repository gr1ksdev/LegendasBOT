package services

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
	"github.com/leirbagxis/FreddyBot/pkg/errors"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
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
	// events registra o fechamento do lote de broadcast
	// (admin_audit/broadcast_finished); nil = sem evento (testes).
	events *ChannelEventService
	// autoDeleteCloser fecha o evento agregado de exclusão de um
	// lote reconciliado (o container liga no AutoDeleteService;
	// services não importa o worker). nil = sem fechamento aqui.
	autoDeleteCloser func(ctx context.Context, broadcastID string, actorID int64)
	// backupRunning: guard de concorrência do pacote essencial
	// (dois POST simultâneos carregavam o banco inteiro 2x em
	// memória). O segundo recebe ErrBackupInProgress.
	backupRunning atomic.Bool
	// essentialLockFn é o guard entre instâncias (Redis); nil em
	// teste sem injeção = só guard local. Erro do Redis = fail-open.
	essentialLockFn func(ctx context.Context) (release func(), acquired bool, err error)
}

// ErrEssentialBackupTooLarge: pacote acima do teto de memória.
var ErrEssentialBackupTooLarge = fmt.Errorf("pacote essencial acima do teto de memória")

// maxEssentialBackupBytes é o teto do pacote essencial serializado.
// O pacote NÃO é streaming: tabelas carregadas + JSON em memória,
// pico estimado em ~3x o tamanho final. O teto (256MiB) + o guard
// de um-por-vez (local + Redis) limitam o pico a ~768MiB no pior
// caso; acima disso o backup falha com erro claro em vez de OOM —
// use o full (pg_dump em arquivo) para bases desse tamanho.
// Variável para teste poder baixar o teto.
var maxEssentialBackupBytes = 256 << 20

// QueueSnapshot é o retrato das filas para o monitoramento:
// pendentes separados por fila (broadcast e channelPost) e o
// tamanho das dead-letters de cada uma.
type QueueSnapshot struct {
	BroadcastPending   int64
	ChannelPostPending int64
	// DeadBroadcast/DeadChannelPost só valem com DeadKnown: Redis
	// fora, dead-letter é desconhecida (null na API), nunca zero.
	DeadBroadcast   int64
	DeadChannelPost int64
	DeadKnown       bool
	// Available=false: retrato parcial (Redis fora) — pendentes
	// contam só o fallback em memória conhecido, não o total.
	Available bool
}

// Pending é o total legado (queuePending do summary).
func (s QueueSnapshot) Pending() int64 { return s.BroadcastPending + s.ChannelPostPending }

// QueueSnapshotFn devolve o retrato das filas (o container conhece
// as chaves Redis; services não importa container nem channelPost).
type QueueSnapshotFn func(ctx context.Context) (QueueSnapshot, error)

// DeadLetterSnapshotFn devolve um retrato das dead-letters para o
// backup essencial (payloads crus, já com teto de itens).
type DeadLetterSnapshotFn func(ctx context.Context) (items map[string][]json.RawMessage, totals map[string]int64, err error)

func NewAdminPanelService(repo *repositories.AdminPanelRepository, queues QueueSnapshotFn, deadLetters DeadLetterSnapshotFn) *AdminPanelService {
	return &AdminPanelService{repo: repo, queues: queues, deadLetters: deadLetters, nowFn: time.Now, essentialLockFn: acquireEssentialBackupLock}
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
	PostsToday          int64
	ErrorsToday         int64
	ActiveChannelsToday int64
	// QueuePending é o total legado (broadcast + channelPost);
	// os dois campos seguintes separam por fila.
	QueuePending            int64
	QueueBroadcastPending   int64
	QueueChannelPostPending int64
	// DeadLetters* nil = desconhecido (Redis fora), não zero.
	DeadLettersBroadcast   *int64
	DeadLettersChannelPost *int64
	// QueuesAvailable=false: pendentes são parciais (só fallback
	// em memória); o total real é desconhecido com o Redis fora.
	QueuesAvailable bool
}

// MonitoringSummary agrega channel_events do dia (America/Sao_Paulo)
// com as filas Redis. Redis fora NÃO vira zero falso: pendentes
// contam só a parte conhecida (fallback em memória) com
// QueuesAvailable=false e dead-letters vêm nil (desconhecido).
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
		snap, qerr := s.queues(ctx)
		out.QueuePending = snap.Pending()
		out.QueueBroadcastPending = snap.BroadcastPending
		out.QueueChannelPostPending = snap.ChannelPostPending
		out.QueuesAvailable = qerr == nil && snap.Available
		if snap.DeadKnown {
			deadBroadcast, deadChannelPost := snap.DeadBroadcast, snap.DeadChannelPost
			out.DeadLettersBroadcast = &deadBroadcast
			out.DeadLettersChannelPost = &deadChannelPost
		}
		if qerr != nil {
			logger.WarnCtx(ctx, "APP", "Monitoramento: filas parcialmente indisponíveis: %v", qerr)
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
	// Limiar próprio do alerta de broadcast (falhas finais):
	// absoluto + percentual sobre os concluídos.
	LimiarBroadcastFalhas     int
	LimiarBroadcastPercentual int
	LimiarMinutos             int
	SilencioMinutos           int
	ResumoDiario              bool
	ResumoHorario             string
}

func alertConfigFromModel(m *models.AdminAlertConfig) AlertConfig {
	cfg := AlertConfig{
		EnabledErrosSeguidos:      m.EnabledErrosSeguidos,
		EnabledBotRemovido:        m.EnabledBotRemovido,
		EnabledDeadLetter:         m.EnabledDeadLetter,
		EnabledCanalParado:        m.EnabledCanalParado,
		EnabledBroadcastFalhas:    m.EnabledBroadcastFalhas,
		LimiarErros:               m.LimiarErros,
		LimiarBroadcastFalhas:     m.LimiarBroadcastFalhas,
		LimiarBroadcastPercentual: m.LimiarBroadcastPercentual,
		LimiarMinutos:             m.LimiarMinutos,
		SilencioMinutos:           m.SilencioMinutos,
		ResumoDiario:              m.ResumoDiario,
		ResumoHorario:             m.ResumoHorario,
	}
	cfg.normalizeBroadcastThresholds()
	return cfg
}

func (c AlertConfig) toModel() *models.AdminAlertConfig {
	return &models.AdminAlertConfig{
		ID:                        1,
		EnabledErrosSeguidos:      c.EnabledErrosSeguidos,
		EnabledBotRemovido:        c.EnabledBotRemovido,
		EnabledDeadLetter:         c.EnabledDeadLetter,
		EnabledCanalParado:        c.EnabledCanalParado,
		EnabledBroadcastFalhas:    c.EnabledBroadcastFalhas,
		LimiarErros:               c.LimiarErros,
		LimiarBroadcastFalhas:     c.LimiarBroadcastFalhas,
		LimiarBroadcastPercentual: c.LimiarBroadcastPercentual,
		LimiarMinutos:             c.LimiarMinutos,
		SilencioMinutos:           c.SilencioMinutos,
		ResumoDiario:              c.ResumoDiario,
		ResumoHorario:             c.ResumoHorario,
	}
}

// Defaults do limiar próprio do alerta de broadcast (migration
// 0020). Zero na config = cliente antigo que não manda os campos:
// normaliza para o default em vez de rejeitar o PUT inteiro.
const (
	DefaultLimiarBroadcastFalhas     = 10
	DefaultLimiarBroadcastPercentual = 20
)

func (c *AlertConfig) normalizeBroadcastThresholds() {
	if c.LimiarBroadcastFalhas == 0 {
		c.LimiarBroadcastFalhas = DefaultLimiarBroadcastFalhas
	}
	if c.LimiarBroadcastPercentual == 0 {
		c.LimiarBroadcastPercentual = DefaultLimiarBroadcastPercentual
	}
}

// ValidateAlertConfig confere os limites antes de gravar (400).
func ValidateAlertConfig(c AlertConfig) string {
	c.normalizeBroadcastThresholds()
	switch {
	case c.LimiarErros < 1 || c.LimiarErros > 1000:
		return "limiarErros deve estar entre 1 e 1000"
	case c.LimiarBroadcastFalhas < 1 || c.LimiarBroadcastFalhas > 100000:
		return "limiarBroadcastFalhas deve estar entre 1 e 100000"
	case c.LimiarBroadcastPercentual < 1 || c.LimiarBroadcastPercentual > 100:
		return "limiarBroadcastPercentual deve estar entre 1 e 100"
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
	c.normalizeBroadcastThresholds()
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
	Kind      string    `json:"kind"`
	Version   int       `json:"version"`
	CreatedAt time.Time `json:"createdAt"`
	// SHA256 do pacote com este campo vazio (JSON canônico do
	// struct): restore confere integridade antes de importar.
	SHA256                 string                             `json:"sha256"`
	Users                  []models.User                      `json:"users"`
	Channels               []models.Channel                   `json:"channels"`
	Buttons                []models.Button                    `json:"buttons"`
	DefaultCaptions        []models.DefaultCaption            `json:"defaultCaptions"`
	Separators             []models.Separator                 `json:"separators"`
	CustomCaptions         []models.CustomCaption             `json:"customCaptions"`
	CustomCaptionButtons   []models.CustomCaptionButton       `json:"customCaptionButtons"`
	MessagePermissions     []models.MessagePermission         `json:"messagePermissions"`
	ButtonsPermissions     []models.ButtonsPermission         `json:"buttonsPermissions"`
	ScheduledPosts         []models.ScheduledPost             `json:"scheduledPosts"`
	AutoDeletePosts        []models.AutoDeletePost            `json:"autoDeletePosts"`
	Votes                  []models.Vote                      `json:"votes"`
	BroadcastBatches       []models.BroadcastBatch            `json:"broadcastBatches"`
	UserEmojiAccess        []models.UserEmojiAccess           `json:"userEmojiAccess"`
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
// (filename, conteúdo, release). Não grava registro nem sobe para
// o R2: quem chama decide o destino, registra com RecordBackup e
// chama release() ao terminar (upload/download) — o guard cobre
// build+upload, não só a montagem. Concorrência: um por vez na
// instância (atomic) e entre instâncias (lock Redis, fail-open se
// o Redis cair); o segundo recebe ErrBackupInProgress.
func (s *AdminPanelService) BuildEssentialBackup(ctx context.Context) (string, []byte, func(), error) {
	if !s.backupRunning.CompareAndSwap(false, true) {
		return "", nil, nil, ErrBackupInProgress
	}
	releaseLocal := func() { s.backupRunning.Store(false) }
	release := releaseLocal
	if s.essentialLockFn != nil {
		distRelease, acquired, lerr := s.essentialLockFn(ctx)
		switch {
		case lerr != nil:
			logger.WarnCtx(ctx, "BACKUP", "Lock distribuído do backup essencial indisponível (%v), seguindo com guard local (fail-open)", lerr)
		case !acquired:
			releaseLocal()
			return "", nil, nil, ErrBackupInProgress
		default:
			release = func() {
				distRelease()
				releaseLocal()
			}
		}
	}
	fail := func(err error) (string, []byte, func(), error) {
		release()
		return "", nil, nil, err
	}

	now := s.nowFn().UTC()
	data, err := s.repo.LoadEssentialBackupData(ctx, now.AddDate(0, 0, -90))
	if err != nil {
		return fail(err)
	}
	daily := make([]dailySummaryEntry, 0, len(data.DailySummaries))
	for _, row := range data.DailySummaries {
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
		Version:                2,
		CreatedAt:              now,
		Users:                  data.Users,
		Channels:               data.Channels,
		Buttons:                data.Buttons,
		DefaultCaptions:        data.DefaultCaptions,
		Separators:             data.Separators,
		CustomCaptions:         data.CustomCaptions,
		CustomCaptionButtons:   data.CustomCaptionButtons,
		MessagePermissions:     data.MessagePermissions,
		ButtonsPermissions:     data.ButtonsPermissions,
		PostTemplates:          data.PostTemplates,
		CaptionTemplates:       data.CaptionTemplates,
		CaptionTemplateButtons: data.CaptionTemplateButtons,
		ScheduledPosts:         data.ScheduledPosts,
		AutoDeletePosts:        data.AutoDeletePosts,
		Votes:                  data.Votes,
		BroadcastBatches:       data.BroadcastBatches,
		UserEmojiAccess:        data.UserEmojiAccess,
		ServerConfig:           data.ServerConfig,
		AlertConfig:            data.AlertConfig,
		AuditEvents:            data.AuditEvents,
		DailySummary:           daily,
		DeadLetters:            snapshot,
	}
	// Marshal único compacto (sem indent: metade do tamanho/memória):
	// checksum sobre o JSON com sha256 vazio e o hash entra por
	// substituição, sem serializar o pacote duas vezes.
	raw, err := json.Marshal(pkg)
	if err != nil {
		return fail(err)
	}
	if len(raw) > maxEssentialBackupBytes {
		return fail(fmt.Errorf("%w: %d bytes (teto %d); use o backup full", ErrEssentialBackupTooLarge, len(raw), maxEssentialBackupBytes))
	}
	sum := sha256.Sum256(raw)
	content := bytes.Replace(raw, []byte(`"sha256":""`),
		[]byte(`"sha256":"`+hex.EncodeToString(sum[:])+`"`), 1)
	filename := fmt.Sprintf("legendasbot-essencial-%s.json", now.Format("2006-01-02_15-04-05"))
	return filename, content, release, nil
}

func essentialBackupChecksum(pkg *essentialBackupPackage) (string, error) {
	clone := *pkg
	clone.SHA256 = ""
	raw, err := json.Marshal(clone)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// VerifyEssentialBackup confere kind/versão e o checksum do pacote
// (ensaio de restore e importador usam antes de tocar no banco).
// Pacote v1 (sem checksum) é aceito com aviso via versão retornada.
func VerifyEssentialBackup(content []byte) (version int, err error) {
	var pkg essentialBackupPackage
	if err := json.Unmarshal(content, &pkg); err != nil {
		return 0, fmt.Errorf("pacote ilegível: %w", err)
	}
	if pkg.Kind != "legendasbot-backup-essencial" {
		return 0, fmt.Errorf("kind inesperado: %q", pkg.Kind)
	}
	if pkg.Version < 1 || pkg.Version > 2 {
		return pkg.Version, fmt.Errorf("versão de pacote não suportada: %d", pkg.Version)
	}
	if pkg.SHA256 != "" {
		want, cerr := essentialBackupChecksum(&pkg)
		if cerr != nil {
			return pkg.Version, cerr
		}
		if want != pkg.SHA256 {
			return pkg.Version, fmt.Errorf("checksum não confere (pacote corrompido ou adulterado)")
		}
	}
	return pkg.Version, nil
}

// SetChannelEventService liga o registro do evento de fechamento
// do lote de broadcast (admin_audit/broadcast_finished).
func (s *AdminPanelService) SetChannelEventService(events *ChannelEventService) {
	s.events = events
}

// StartBroadcastBatch cria o lote (sempre, com ou sem exclusão
// automática) em estado dispatching (enqueued=-1).
func (s *AdminPanelService) StartBroadcastBatch(ctx context.Context, batch *models.BroadcastBatch) error {
	if batch.Status == "" {
		batch.Status = "dispatching"
	}
	batch.Enqueued = -1
	return s.repo.CreateBroadcastBatch(ctx, batch)
}

// GetBroadcastBatch devolve o lote (nil, nil se não existe) — o
// dispatch confere o fingerprint do retry com a mesma chave.
func (s *AdminPanelService) GetBroadcastBatch(ctx context.Context, id string) (*models.BroadcastBatch, error) {
	return s.repo.GetBroadcastBatch(ctx, id)
}

// CompleteBroadcastDispatch grava total/enqueued/descartados do
// dispatch (com retentativas: erro ignorado deixava o lote em
// dispatching para sempre) e fecha o lote na hora se os jobs já
// terminaram (ou se nada foi enfileirado). Só deve ser chamado
// com o dispatch COMPLETO: dispatch parcial/erro não grava conta
// final nem fecha lote/auto-delete — o retry com a mesma chave
// completa depois.
func (s *AdminPanelService) CompleteBroadcastDispatch(ctx context.Context, broadcastID string, actorID int64, total, enqueued, dispatchDiscarded int) error {
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt) * 200 * time.Millisecond):
			}
		}
		if err = s.repo.SetBroadcastBatchDispatch(ctx, broadcastID, total, enqueued, dispatchDiscarded); err == nil {
			s.FinishBroadcastBatchIfDone(ctx, broadcastID, actorID)
			return nil
		}
		logger.WarnCtx(ctx, "APP", "Broadcast: erro ao gravar dispatch do lote %s (tentativa %d): %v", broadcastID, attempt+1, err)
	}
	return err
}

// RecordBroadcastJobOutcome registra o desfecho FINAL de um job de
// forma idempotente por jobID (claim na tabela de desfechos +
// contador na mesma transação, com retentativas): ack falho e
// reprocessamento devolvem claimed=false e não contam/marcam de
// novo — quem chama só dispara efeitos colaterais (auto-delete)
// com claimed=true. Erro permanente marca usuário OU canal
// inalcançável; entrega só limpa a marca em envio DIRETO
// (direct=true: target=single ou /send) — entrega em massa não
// reativa quem bloqueou, e canal só reativa direto ou voltando a
// ser admin. Job sem lote (legado/replay) só mexe na marca.
func (s *AdminPanelService) RecordBroadcastJobOutcome(ctx context.Context, jobID, broadcastID string, actorID, chatID int64, outcome repositories.BroadcastOutcome, direct bool) bool {
	claimed := true
	if jobID != "" || broadcastID != "" {
		var err error
		claimed = false
		for attempt := 0; attempt < 3; attempt++ {
			if attempt > 0 {
				select {
				case <-ctx.Done():
					return false
				case <-time.After(time.Duration(attempt) * 200 * time.Millisecond):
				}
			}
			claimed, err = s.repo.RecordBroadcastJobOutcome(ctx, jobID, broadcastID, chatID, outcome, s.nowFn())
			if err == nil {
				break
			}
			logger.WarnCtx(ctx, "APP", "Broadcast: erro ao contar desfecho %s do job %s/lote %s (tentativa %d): %v",
				outcome, jobID, broadcastID, attempt+1, err)
		}
		if err != nil {
			// A reconciliação periódica fecha o lote depois; sem
			// claim confirmado, nenhum efeito colateral dispara.
			return false
		}
	}
	if !claimed {
		return false
	}
	switch {
	case outcome == repositories.BroadcastOutcomeUnreachable && chatID > 0:
		if err := s.repo.MarkUserBroadcastUnreachable(ctx, chatID, s.nowFn()); err != nil {
			logger.WarnCtx(ctx, "APP", "Broadcast: erro ao marcar usuário %d inalcançável: %v", chatID, err)
		}
	case outcome == repositories.BroadcastOutcomeUnreachable && chatID < 0:
		if err := s.repo.MarkChannelBroadcastUnreachable(ctx, chatID, s.nowFn()); err != nil {
			logger.WarnCtx(ctx, "APP", "Broadcast: erro ao marcar canal %d inalcançável: %v", chatID, err)
		}
	case outcome == repositories.BroadcastOutcomeSent && direct && chatID > 0:
		if err := s.repo.ClearUserBroadcastUnreachable(ctx, chatID); err != nil {
			logger.WarnCtx(ctx, "APP", "Broadcast: erro ao limpar marca de inalcançável do usuário %d: %v", chatID, err)
		}
	case outcome == repositories.BroadcastOutcomeSent && direct && chatID < 0:
		if err := s.repo.ClearChannelBroadcastUnreachable(ctx, chatID); err != nil {
			logger.WarnCtx(ctx, "APP", "Broadcast: erro ao limpar marca de inalcançável do canal %d: %v", chatID, err)
		}
	}
	if broadcastID != "" {
		s.FinishBroadcastBatchIfDone(ctx, broadcastID, actorID)
	}
	return true
}

// RecordDirectSendOutcome registra um envio direto fora da fila
// (/send do Telegram): permanente marca inalcançável, entrega
// limpa a marca. Sem lote nem job — só a marca.
func (s *AdminPanelService) RecordDirectSendOutcome(ctx context.Context, chatID int64, delivered bool, permanent bool) {
	switch {
	case delivered:
		s.RecordBroadcastJobOutcome(ctx, "", "", 0, chatID, repositories.BroadcastOutcomeSent, true)
	case permanent:
		s.RecordBroadcastJobOutcome(ctx, "", "", 0, chatID, repositories.BroadcastOutcomeUnreachable, true)
	}
}

// ClearUserBroadcastUnreachable limpa a marca por interação
// privada do usuário com o bot (middleware: mensagem/callback em
// chat privado). Login na dashboard e eventos de canal não chamam.
func (s *AdminPanelService) ClearUserBroadcastUnreachable(ctx context.Context, userID int64) {
	if err := s.repo.ClearUserBroadcastUnreachable(ctx, userID); err != nil {
		logger.WarnCtx(ctx, "APP", "Broadcast: erro ao limpar marca de inalcançável do usuário %d: %v", userID, err)
	}
}

// ClearChannelBroadcastUnreachable limpa a marca do canal (bot
// voltou a ser admin — bot_restored).
func (s *AdminPanelService) ClearChannelBroadcastUnreachable(ctx context.Context, channelID int64) {
	if err := s.repo.ClearChannelBroadcastUnreachable(ctx, channelID); err != nil {
		logger.WarnCtx(ctx, "APP", "Broadcast: erro ao limpar marca de inalcançável do canal %d: %v", channelID, err)
	}
}

// FinishBroadcastBatchIfDone fecha o lote se todos os jobs já têm
// desfecho final e registra UM evento admin_audit/
// broadcast_finished (claim atômico no repositório: só quem
// fechar registra, mesmo entre instâncias). Retenta erro de
// banco; a reconciliação periódica é a rede de segurança final.
func (s *AdminPanelService) FinishBroadcastBatchIfDone(ctx context.Context, broadcastID string, actorID int64) {
	if broadcastID == "" {
		return
	}
	var batch *models.BroadcastBatch
	var claimed bool
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Duration(attempt) * 200 * time.Millisecond):
			}
		}
		batch, claimed, err = s.repo.TryFinishBroadcastBatch(ctx, broadcastID, s.nowFn())
		if err == nil {
			break
		}
		logger.WarnCtx(ctx, "APP", "Broadcast: erro ao fechar lote %s (tentativa %d): %v", broadcastID, attempt+1, err)
	}
	if err != nil || !claimed || batch == nil || s.events == nil {
		return
	}
	actor := actorID
	if actor == 0 {
		actor = batch.ActorID
	}
	s.events.RecordAdminAudit(ctx, actor, "broadcast_finished", "broadcast:"+broadcastID, map[string]any{
		"title":                "Broadcast concluído",
		"broadcast_id":         broadcastID,
		"target":               batch.Target,
		"total":                batch.Total,
		"enqueued":             batch.Enqueued,
		"sent":                 batch.Sent,
		"failed":               batch.Failed,
		"unreachable":          batch.Unreachable,
		"discarded":            batch.Discarded + batch.DispatchDiscarded,
		"delete_after_minutes": batch.DeleteAfterMinutes,
	})
}

// SetBroadcastAutoDeleteCloser liga o fechamento do evento de
// exclusão automática para lotes reconciliados.
func (s *AdminPanelService) SetBroadcastAutoDeleteCloser(fn func(ctx context.Context, broadcastID string, actorID int64)) {
	s.autoDeleteCloser = fn
}

// staleBroadcastBatchAge é quando um lote aberto e sem atualização
// é considerado abandonado (dispatch sem retry, job só-em-memória
// perdido num crash): a fila drena em minutos mesmo no teto, e a
// Idempotency-Key/seen já expiraram muito antes disso.
const staleBroadcastBatchAge = 7 * 24 * time.Hour

// ReconcileBroadcastBatches é a passada periódica (vigia de
// alertas, 1min): recomputa contadores de lotes rastreados a
// partir dos claims por job, fecha lote completo que o hook não
// fechou, fecha lote abandonado há 7 dias e pede o fechamento do
// auto-delete de lote finished cuja exclusão já venceu sem evento.
func (s *AdminPanelService) ReconcileBroadcastBatches(ctx context.Context) {
	now := s.nowFn()
	batches, err := s.repo.UnfinishedBroadcastBatches(ctx, 100)
	if err != nil {
		logger.WarnCtx(ctx, "APP", "Broadcast: reconciliação de lotes: %v", err)
		return
	}
	for _, batch := range batches {
		if _, err := s.repo.ReconcileBroadcastBatchCounters(ctx, batch.ID); err != nil {
			logger.WarnCtx(ctx, "APP", "Broadcast: reconciliar contadores do lote %s: %v", batch.ID, err)
		}
		s.FinishBroadcastBatchIfDone(ctx, batch.ID, batch.ActorID)
		if batch.UpdatedAt.Before(now.Add(-staleBroadcastBatchAge)) {
			closed, err := s.repo.CloseStaleBroadcastBatch(ctx, batch.ID, now.Add(-staleBroadcastBatchAge), now)
			if err != nil {
				logger.WarnCtx(ctx, "APP", "Broadcast: fechar lote abandonado %s: %v", batch.ID, err)
			} else if closed {
				logger.WarnCtx(ctx, "APP", "Broadcast: lote %s abandonado há mais de %s fechado pela reconciliação", batch.ID, staleBroadcastBatchAge)
				s.closeBroadcastAutoDelete(ctx, batch.ID, batch.ActorID)
			}
		}
	}
	if s.autoDeleteCloser == nil {
		return
	}
	recent, err := s.repo.ListBroadcastBatches(ctx, 100)
	if err != nil {
		return
	}
	for _, batch := range recent {
		if batch.Status != "finished" || batch.DeleteAfterMinutes <= 0 ||
			batch.AutoDeleteRecordedAt != nil || batch.FinishedAt == nil {
			continue
		}
		// Só depois que a exclusão já deveria ter acontecido
		// (finished + deleteAfter + 1h de margem): antes disso o
		// caminho normal do worker fecha o evento.
		due := batch.FinishedAt.Add(time.Duration(batch.DeleteAfterMinutes)*time.Minute + time.Hour)
		if now.After(due) {
			s.closeBroadcastAutoDelete(ctx, batch.ID, batch.ActorID)
		}
	}
}

func (s *AdminPanelService) closeBroadcastAutoDelete(ctx context.Context, broadcastID string, actorID int64) {
	if s.autoDeleteCloser != nil {
		s.autoDeleteCloser(ctx, broadcastID, actorID)
	}
}

// ListBroadcastBatches devolve os lotes recentes (GET
// /api/admin/broadcasts).
func (s *AdminPanelService) ListBroadcastBatches(ctx context.Context, limit int) ([]models.BroadcastBatch, error) {
	return s.repo.ListBroadcastBatches(ctx, limit)
}

// RecordBackup grava o registro que alimenta o status.
func (s *AdminPanelService) RecordBackup(ctx context.Context, filename string, sizeBytes int64) error {
	return s.repo.CreateBackupRecord(ctx, &models.AdminBackupRecord{
		Filename: filename, SizeBytes: sizeBytes,
	})
}
