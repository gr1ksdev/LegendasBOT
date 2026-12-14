package services

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
	"github.com/leirbagxis/FreddyBot/internal/metrics"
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

type ChannelEventService struct {
	repo          *repositories.ChannelEventRepository
	isLogsEnabled func(ctx context.Context) bool
}

func NewChannelEventService(repo *repositories.ChannelEventRepository, isLogsEnabled ...func(ctx context.Context) bool) *ChannelEventService {
	var enabledFn func(ctx context.Context) bool
	if len(isLogsEnabled) > 0 {
		enabledFn = isLogsEnabled[0]
	}
	return &ChannelEventService{
		repo:          repo,
		isLogsEnabled: enabledFn,
	}
}

func (s *ChannelEventService) SetLogsEnabledFunc(fn func(ctx context.Context) bool) {
	s.isLogsEnabled = fn
}

func (s *ChannelEventService) Record(ctx context.Context, input ChannelEventRecordInput) {
	s.record(ctx, input, false)
}

// RecordAdminAudit registra uma ação administrativa (S1) no log
// estruturado e, se o serviço estiver disponível, na tabela de
// eventos com source=admin_audit. target descreve o alvo (ex.:
// "user:123", "channel:-100...", "config"); metadata leva detalhes
// não sensíveis (nunca segredos, links de backup ou conteúdo de
// broadcast). Falha ao gravar não bloqueia a ação, mas fica logada.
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
		metadata = string(payload)
		if len(metadata) > maxChannelEventMetadataLen {
			metadata = metadata[:maxChannelEventMetadataLen]
		}
	}

	errorMessage := input.ErrorMessage
	if input.Error != nil {
		errorMessage = input.Error.Error()
	}
	if len(errorMessage) > 4000 {
		errorMessage = errorMessage[:4000]
	}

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
	deleted, err := s.repo.DeleteOlderThan(ctx, cutoff)
	if err != nil {
		logger.WarnCtx(ctx, "CHANNEL_EVENTS", "Falha ao limpar eventos antigos: %v", err)
		return
	}
	if deleted > 0 {
		logger.InfoCtx(ctx, "CHANNEL_EVENTS", "Eventos antigos removidos: %d", deleted)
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
