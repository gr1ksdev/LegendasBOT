package services

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
	"github.com/leirbagxis/FreddyBot/internal/metrics"
	"github.com/leirbagxis/FreddyBot/pkg/config"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
)

const (
	ChannelEventSourceChannelPost = "channel_post"
	ChannelEventSourcePostBuilder = "post_builder"
	// ChannelEventSourceAdminAudit registra ações administrativas
	// (auditoria S1): quem fez, o quê e sobre qual alvo. Não passa
	// pelo toggle LogsEnabled — auditoria não pode ser desligada
	// pela própria superfície que ela vigia.
	ChannelEventSourceAdminAudit = "admin_audit"

	ChannelEventStatusSuccess = "success"
	ChannelEventStatusError   = "error"
	ChannelEventStatusSkipped = "skipped"
	ChannelEventStatusInfo    = "info"

	ChannelEventRetentionDays  = 90
	maxChannelEventMetadataLen = 12000

	// channelEventQueueSize é o buffer da fila assíncrona do Record.
	// Evento é log operacional (não é dado de negócio): com o banco
	// lento/caído, é melhor descartar evento (com métrica) do que
	// segurar o job do pipeline esperando INSERT.
	channelEventQueueSize = 512
)

type ChannelEventRecordInput struct {
	ChannelID         int64
	ChannelTitle      string
	OwnerID           int64
	ActorID           int64
	Source            string
	EventType         string
	Status            string
	MessageType       string
	TelegramMessageID int
	SessionID         string
	Error             error
	ErrorMessage      string
	Metadata          map[string]any
}

type ChannelEventListFilters = repositories.ChannelEventFilters

type ChannelEventListResult struct {
	Events []models.ChannelEvent `json:"events"`
	Total  int64                 `json:"total"`
	Limit  int                   `json:"limit"`
	Offset int                   `json:"offset"`
}

type queuedChannelEvent struct {
	ctx   context.Context // desacoplado (WithoutCancel): preserva correlação, não o prazo do job
	input ChannelEventRecordInput
}

type ChannelEventService struct {
	repo          *repositories.ChannelEventRepository
	isLogsEnabled func(ctx context.Context) bool

	// Fila assíncrona do Record (worker único, iniciado lazy).
	// mu protege closed/pending e serializa o envio não-bloqueante
	// contra o Shutdown (nunca enviar em canal fechado).
	mu         sync.Mutex
	cond       *sync.Cond
	queue      chan queuedChannelEvent
	workerOnce sync.Once
	workerDone chan struct{}
	closed     bool
	pending    int // enfileirados ainda não gravados (Flush/Shutdown)
}

func NewChannelEventService(repo *repositories.ChannelEventRepository, isLogsEnabled ...func(ctx context.Context) bool) *ChannelEventService {
	var enabledFn func(ctx context.Context) bool
	if len(isLogsEnabled) > 0 {
		enabledFn = isLogsEnabled[0]
	}
	svc := &ChannelEventService{
		repo:          repo,
		isLogsEnabled: enabledFn,
		queue:         make(chan queuedChannelEvent, channelEventQueueSize),
		workerDone:    make(chan struct{}),
	}
	svc.cond = sync.NewCond(&svc.mu)
	return svc
}

func (s *ChannelEventService) SetLogsEnabledFunc(fn func(ctx context.Context) bool) {
	s.isLogsEnabled = fn
}

// Record enfileira o evento para gravação assíncrona e retorna na
// hora: o job do pipeline nunca espera INSERT de log. Fila cheia (ou
// serviço já encerrado) descarta o evento com métrica + log — evento
// operacional pode perder, post não pode atrasar por causa dele.
//
// Risco residual: crash/kill -9 do processo perde o que ainda estiver
// na fila (até channelEventQueueSize eventos). Shutdown normal drena
// a fila antes de fechar o banco (ver Shutdown e main.go). Auditoria
// administrativa NÃO passa por aqui: RecordAdminAudit é síncrono.
func (s *ChannelEventService) Record(ctx context.Context, input ChannelEventRecordInput) {
	if s == nil || s.repo == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	s.startWorker()

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		s.dropEvent(ctx, input, "shutdown")
		return
	}
	select {
	case s.queue <- queuedChannelEvent{ctx: context.WithoutCancel(ctx), input: input}:
		s.pending++
		s.mu.Unlock()
	default:
		s.mu.Unlock()
		s.dropEvent(ctx, input, "queue_full")
	}
}

func (s *ChannelEventService) dropEvent(ctx context.Context, input ChannelEventRecordInput, reason string) {
	metrics.Inc("channel_events_dropped_total",
		"Eventos de canal descartados sem gravar (fila cheia ou shutdown).",
		metrics.Labels{"reason": reason})
	logger.WarnCtx(ctx, "CHANNEL_EVENTS", "Evento %s/%s descartado (%s)", input.Source, input.EventType, reason)
}

func (s *ChannelEventService) startWorker() {
	s.workerOnce.Do(func() {
		go s.eventWorker()
	})
}

// eventWorker grava os eventos enfileirados, um a um (ordem de
// chegada preservada). Cada gravação tem timeout próprio dentro do
// record (3s) sobre o contexto desacoplado do job.
func (s *ChannelEventService) eventWorker() {
	defer close(s.workerDone)
	for ev := range s.queue {
		func() {
			defer func() {
				if r := recover(); r != nil {
					logger.ErrorCtx(ev.ctx, "CHANNEL_EVENTS", "Panic ao gravar evento %s/%s: %v", ev.input.Source, ev.input.EventType, r)
				}
			}()
			s.record(ev.ctx, ev.input, false)
		}()
		s.mu.Lock()
		s.pending--
		if s.pending == 0 {
			s.cond.Broadcast()
		}
		s.mu.Unlock()
	}
}

// Flush espera a fila esvaziar (tudo que foi enfileirado até aqui
// gravado ou descartado). Para shutdown e testes — não usar no
// caminho quente, é justamente o bloqueio que o Record evita.
func (s *ChannelEventService) Flush() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for s.pending > 0 {
		s.cond.Wait()
	}
}

// Shutdown fecha a fila e espera o worker drenar o que restou, até o
// prazo do ctx. Depois dele, Record descarta com métrica. Chamar
// antes de fechar o banco no encerramento gracioso.
func (s *ChannelEventService) Shutdown(ctx context.Context) {
	if s == nil || s.repo == nil {
		return
	}
	s.startWorker() // garante workerDone fechável mesmo sem nenhum Record
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.mu.Unlock()
	close(s.queue)

	select {
	case <-s.workerDone:
	case <-ctx.Done():
		logger.WarnCtx(ctx, "CHANNEL_EVENTS", "Shutdown com eventos ainda na fila (prazo esgotado)")
	}
}

// RecordAdminAudit registra uma ação administrativa (S1) no log
// estruturado e, se o serviço estiver disponível, na tabela de
// eventos com source=admin_audit. target descreve o alvo (ex.:
// "user:123", "channel:-100...", "config"); metadata leva detalhes
// não sensíveis (nunca segredos, links de backup ou conteúdo de
// broadcast). Falha ao gravar não bloqueia a ação, mas fica logada.
// SÍNCRONO de propósito: auditoria não pode perder em fila/crash —
// não passa pela fila assíncrona do Record.
func (s *ChannelEventService) RecordAdminAudit(ctx context.Context, actorID int64, action, target string, metadata map[string]any) {
	logger.WarnCtx(ctx, "AUDIT", "actor=%d action=%s target=%s", actorID, action, target)
	if s == nil {
		return
	}
	md := map[string]any{"target": target}
	for k, v := range metadata {
		md[k] = v
	}
	s.record(ctx, ChannelEventRecordInput{
		ActorID:   actorID,
		Source:    ChannelEventSourceAdminAudit,
		EventType: action,
		Status:    ChannelEventStatusInfo,
		Metadata:  md,
	}, true)
}

func (s *ChannelEventService) record(ctx context.Context, input ChannelEventRecordInput, force bool) {
	if ctx == nil {
		ctx = context.Background() // defensivo: chamador sem ctx
	}
	if s == nil || s.repo == nil {
		return
	}
	if !force && s.isLogsEnabled != nil && !s.isLogsEnabled(ctx) {
		return
	}
	if strings.TrimSpace(input.Source) == "" || strings.TrimSpace(input.EventType) == "" {
		return
	}
	if input.Status == "" {
		input.Status = ChannelEventStatusInfo
	}

	// Negócio: eventos por fonte/status (listas fechadas) e posts do
	// PostBuilder (o channel_post conta no pipeline, o scheduler no
	// executor — aqui só o que nasce como evento).
	source := input.Source
	if source != ChannelEventSourceChannelPost && source != ChannelEventSourcePostBuilder {
		source = "other"
	}
	status := input.Status
	switch status {
	case ChannelEventStatusSuccess, ChannelEventStatusError, ChannelEventStatusSkipped, ChannelEventStatusInfo:
	default:
		status = "other"
	}
	metrics.Inc("business_channel_events_total", "Eventos de canal por fonte e status.",
		metrics.Labels{"source": source, "status": status})
	if input.EventType == "postbuilder_sent_to_channel" {
		metrics.RecordPost("post_builder", "sent")
	} else if input.EventType == "postbuilder_failed" {
		metrics.RecordPost("post_builder", "failed")
	}

	metadata := ""
	if len(input.Metadata) > 0 {
		payload, err := json.Marshal(input.Metadata)
		if err != nil {
			payload, _ = json.Marshal(map[string]any{"metadata_error": err.Error()})
		}
		metadata = truncateMetadataJSON(string(payload), maxChannelEventMetadataLen)
	}

	errorMessage := input.ErrorMessage
	if input.Error != nil {
		errorMessage = input.Error.Error()
	}
	errorMessage = truncateUTF8(errorMessage, 4000)

	event := &models.ChannelEvent{
		ID:                uuid.NewString(),
		ChannelID:         input.ChannelID,
		ChannelTitle:      input.ChannelTitle,
		OwnerID:           input.OwnerID,
		ActorID:           input.ActorID,
		Source:            input.Source,
		EventType:         input.EventType,
		Status:            input.Status,
		MessageType:       input.MessageType,
		TelegramMessageID: input.TelegramMessageID,
		SessionID:         input.SessionID,
		ErrorMessage:      errorMessage,
		Metadata:          metadata,
	}

	baseCtx := ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	logCtx, cancel := context.WithTimeout(baseCtx, 3*time.Second)
	defer cancel()
	if err := s.repo.Create(logCtx, event); err != nil {
		logger.WarnCtx(ctx, "CHANNEL_EVENTS", "Falha ao registrar evento %s/%s: %v", input.Source, input.EventType, err)
	}
}

// truncateMetadataJSON garante JSON válido dentro do teto: cortar
// a string no meio gerava metadata ilegível (e a coluna jsonb do
// Postgres rejeitava o INSERT, perdendo o evento inteiro). Acima
// do teto, vira {"truncated":true,"original_bytes":N,"preview":...}
// com o preview dimensionado para o total caber no limite.
func truncateMetadataJSON(metadata string, maxLen int) string {
	if len(metadata) <= maxLen {
		return metadata
	}
	preview := metadata
	for {
		payload, err := json.Marshal(map[string]any{
			"truncated":      true,
			"original_bytes": len(metadata),
			"preview":        preview,
		})
		if err != nil {
			return `{"truncated":true}`
		}
		if len(payload) <= maxLen {
			return string(payload)
		}
		// Encolhe o preview pelo excesso (escape do JSON pode
		// inflar; o loop converge em poucas voltas).
		excess := len(payload) - maxLen
		if excess >= len(preview) {
			return `{"truncated":true}`
		}
		preview = truncateUTF8(preview, len(preview)-excess)
	}
}

// truncateUTF8 corta em no máximo maxLen bytes sem partir um rune
// no meio (byte inválido em text/jsonb também derruba o INSERT).
func truncateUTF8(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	cut := maxLen
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

func (s *ChannelEventService) ListAdmin(ctx context.Context, filters ChannelEventListFilters) (*ChannelEventListResult, error) {
	events, total, err := s.repo.List(ctx, filters)
	if err != nil {
		return nil, err
	}
	limit := filters.Limit
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	offset := filters.Offset
	if offset < 0 {
		offset = 0
	}
	return &ChannelEventListResult{Events: events, Total: total, Limit: limit, Offset: offset}, nil
}

func (s *ChannelEventService) CleanupOld(ctx context.Context, retentionDays int) {
	if s == nil || s.repo == nil {
		return
	}
	if retentionDays <= 0 {
		retentionDays = ChannelEventRetentionDays
	}
	cutoff := time.Now().AddDate(0, 0, -retentionDays)
	// Rollup do agregado diário ANTES de apagar: o resumo de 90
	// dias do backup essencial sobrevive à retenção dos logs.
	// Falha no rollup adia a exclusão (não perde o resumo);
	// tabela ausente (banco pré-0015) não trava a limpeza.
	if _, rerr := s.repo.RollupDailySummaries(ctx, cutoff); rerr != nil {
		if isMissingTableErr(rerr) {
			logger.WarnCtx(ctx, "CHANNEL_EVENTS", "Tabela de resumo diário ausente, limpando sem rollup: %v", rerr)
		} else {
			logger.WarnCtx(ctx, "CHANNEL_EVENTS", "Rollup do resumo diário falhou, exclusão adiada: %v", rerr)
			return
		}
	}
	_, _ = s.repo.PruneDailySummaries(ctx, time.Now().AddDate(0, 0, -400).Format("2006-01-02"))
	deleted, err := s.repo.DeleteOlderThan(ctx, cutoff)
	if err != nil {
		logger.WarnCtx(ctx, "CHANNEL_EVENTS", "Falha ao limpar eventos antigos: %v", err)
		return
	}
	if deleted > 0 {
		logger.InfoCtx(ctx, "CHANNEL_EVENTS", "Eventos antigos removidos: %d", deleted)
	}
	// Auditoria admin: retenção separada e longa (default 365d).
	auditDays := config.AuditRetentionDays
	if auditDays <= 0 {
		auditDays = 365
	}
	auditDeleted, err := s.repo.DeleteAuditOlderThan(ctx, time.Now().AddDate(0, 0, -auditDays))
	if err != nil {
		logger.WarnCtx(ctx, "CHANNEL_EVENTS", "Falha ao limpar auditoria antiga: %v", err)
		return
	}
	if auditDeleted > 0 {
		logger.InfoCtx(ctx, "CHANNEL_EVENTS", "Auditoria antiga removida: %d", auditDeleted)
	}
}

func (s *ChannelEventService) DeleteAll(ctx context.Context) (int64, error) {
	if s == nil || s.repo == nil {
		return 0, nil
	}
	deleted, err := s.repo.DeleteAll(ctx)
	if err != nil {
		logger.WarnCtx(ctx, "CHANNEL_EVENTS", "Falha ao excluir todos os eventos: %v", err)
		return 0, err
	}
	logger.InfoCtx(ctx, "CHANNEL_EVENTS", "Todos os eventos foram excluídos: %d registros", deleted)
	return deleted, nil
}

func (s *ChannelEventService) StartCleanupScheduler(ctx context.Context, getRetentionDays func(ctx context.Context) int) {
	if s == nil || s.repo == nil {
		return
	}

	// Limpeza inicial no startup + a cada 1 hora. Com 2+ instâncias, um
	// claim de janela no Redis (Frente D3) faz só uma limpar por hora;
	// Redis fora = fail-open (a limpeza é idempotente).
	cleanup := func() {
		claimed, err := claimChannelEventsCleanup(ctx)
		if err != nil {
			logger.WarnCtx(ctx, "CHANNEL_EVENTS", "Claim de limpeza indisponível (%v), limpando sem coordenação (fail-open)", err)
		} else if !claimed {
			logger.InfoCtx(ctx, "CHANNEL_EVENTS", "Limpeza já reivindicada por outra instância nesta janela, pulando")
			return
		}
		retention := ChannelEventRetentionDays
		if getRetentionDays != nil {
			retention = getRetentionDays(ctx)
		}
		s.CleanupOld(ctx, retention)
	}

	cleanup()

	ticker := time.NewTicker(1 * time.Hour)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cleanup()
		}
	}
}

// isMissingTableErr reconhece tabela inexistente nos dois dialetos.
func isMissingTableErr(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "no such table") ||
		strings.Contains(msg, "does not exist") ||
		strings.Contains(msg, "undefined_table")
}
