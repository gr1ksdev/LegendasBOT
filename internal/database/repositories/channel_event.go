package repositories

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"gorm.io/gorm"
)

type ChannelEventFilters struct {
	ChannelID int64
	OwnerID   int64
	ActorID   int64
	Source    string
	EventType string
	Status    string
	SessionID string
	Query     string
	DateFrom  *time.Time
	DateTo    *time.Time
	Limit     int
	Offset    int
}

type ChannelEventRepository struct {
	db *gorm.DB
}

func NewChannelEventRepository(db *gorm.DB) *ChannelEventRepository {
	return &ChannelEventRepository{db: db}
}

func (r *ChannelEventRepository) Create(ctx context.Context, event *models.ChannelEvent) error {
	return r.db.WithContext(ctx).Create(event).Error
}

func (r *ChannelEventRepository) List(ctx context.Context, filters ChannelEventFilters) ([]models.ChannelEvent, int64, error) {
	var events []models.ChannelEvent
	var total int64

	query := r.applyFilters(r.db.WithContext(ctx).Model(&models.ChannelEvent{}), filters)
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	limit := filters.Limit
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	offset := filters.Offset
	if offset < 0 {
		offset = 0
	}

	err := query.Order("created_at DESC").Limit(limit).Offset(offset).Find(&events).Error
	return events, total, err
}

// DeleteOlderThan apaga o log comum antigo. Auditoria admin
// (source=admin_audit) NÃO entra: ela tem retenção própria e mais
// longa (DeleteAuditOlderThan) — antes a limpeza de 30/90 dias
// apagava a trilha de quem fez o quê no painel.
func (r *ChannelEventRepository) DeleteOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	return deleteInBatches(ctx, r.db, &models.ChannelEvent{},
		"created_at < ? AND source <> ?", cutoff, "admin_audit")
}

// DeleteAuditOlderThan apaga auditoria admin acima da retenção
// dela (AUDIT_RETENTION_DAYS, default 365).
func (r *ChannelEventRepository) DeleteAuditOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	return deleteInBatches(ctx, r.db, &models.ChannelEvent{},
		"created_at < ? AND source = ?", cutoff, "admin_audit")
}

// DeleteAll apaga o log comum inteiro (botão do painel), preservando
// a auditoria admin — inclusive o registro da própria exclusão,
// gravado depois pelo handler.
func (r *ChannelEventRepository) DeleteAll(ctx context.Context) (int64, error) {
	return deleteInBatches(ctx, r.db, &models.ChannelEvent{}, "source <> ?", "admin_audit")
}

func (r *ChannelEventRepository) applyFilters(query *gorm.DB, filters ChannelEventFilters) *gorm.DB {
	if filters.ChannelID != 0 {
		query = query.Where("channel_id = ?", filters.ChannelID)
	}
	if filters.OwnerID != 0 {
		query = query.Where("owner_id = ?", filters.OwnerID)
	}
	if filters.ActorID != 0 {
		query = query.Where("actor_id = ?", filters.ActorID)
	}
	if filters.Source != "" {
		query = query.Where("source = ?", filters.Source)
	}
	if filters.EventType != "" {
		query = query.Where("event_type = ?", filters.EventType)
	}
	if filters.Status != "" {
		query = query.Where("status = ?", filters.Status)
	}
	if filters.SessionID != "" {
		query = query.Where("session_id = ?", filters.SessionID)
	}
	if filters.DateFrom != nil {
		query = query.Where("created_at >= ?", *filters.DateFrom)
	}
	if filters.DateTo != nil {
		query = query.Where("created_at <= ?", *filters.DateTo)
	}
	if q := strings.TrimSpace(filters.Query); q != "" {
		if len(q) > 200 {
			q = q[:200]
		}
		// Escape dos curingas: "%"/"_" digitados são texto, não
		// padrão (sem isso, q="%" casava a tabela inteira).
		// Postgres usa ILIKE (case-insensitive, usa o índice
		// trigram da 0015); SQLite LIKE já é case-insensitive
		// para ASCII.
		like := "%" + escapeLike(q) + "%"
		op := "LIKE"
		metadataExpr := "metadata"
		if query.Dialector.Name() == "postgres" {
			op = "ILIKE"
			metadataExpr = "metadata::text"
		}
		textWhere := "channel_title " + op + " ? ESCAPE '\\' OR error_message " + op +
			" ? ESCAPE '\\' OR " + metadataExpr + " " + op + " ? ESCAPE '\\'"
		if id, err := strconv.ParseInt(q, 10, 64); err == nil {
			// Busca por ID de canal/usuário no mesmo campo de texto
			// (Monitoramento): número casa os IDs além do texto.
			query = query.Where(
				"channel_id = ? OR owner_id = ? OR actor_id = ? OR "+textWhere,
				id, id, id, like, like, like)
		} else {
			query = query.Where(textWhere, like, like, like)
		}
	}
	return query
}

// escapeLike escapa os curingas do LIKE (\, %, _) para busca literal.
func escapeLike(q string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(q)
}

// RollupDailySummaries persiste o agregado dos dias completos
// anteriores a cutoff (posts/erros/canais ativos por dia) antes de
// a retenção apagar os eventos brutos. ON CONFLICT DO NOTHING: o
// primeiro rollup de um dia captura o dia inteiro; repetições
// (delete parcial, próxima janela) nunca sobrescrevem com parcial.
// Devolve quantos dias foram persistidos.
func (r *ChannelEventRepository) RollupDailySummaries(ctx context.Context, cutoff time.Time) (int64, error) {
	// Só dias completos: eventos de hoje/dia do cutoff ainda chegam.
	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		loc = time.UTC
	}
	local := cutoff.In(loc)
	completeBefore := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc).UTC()

	dayExpr := "DATE(created_at)"
	if r.db.Dialector.Name() == "postgres" {
		dayExpr = "DATE(created_at AT TIME ZONE 'America/Sao_Paulo')"
	}
	sql := `INSERT INTO channel_event_daily_summaries (day, posts, errors, active_channels, created_at, updated_at)
		SELECT ` + dayExpr + ` AS day,
			SUM(CASE WHEN status = 'success' AND event_type IN ('post_processed','postbuilder_sent_to_channel') THEN 1 ELSE 0 END),
			SUM(CASE WHEN status = 'error' THEN 1 ELSE 0 END),
			COUNT(DISTINCT CASE WHEN channel_id <> 0 THEN channel_id END),
			CURRENT_TIMESTAMP, CURRENT_TIMESTAMP
		FROM channel_events
		WHERE created_at < ? AND source <> 'admin_audit'
		GROUP BY ` + dayExpr + `
		ON CONFLICT (day) DO NOTHING`
	res := r.db.WithContext(ctx).Exec(sql, completeBefore)
	return res.RowsAffected, res.Error
}

// PruneDailySummaries apaga agregados muito antigos (o resumo do
// backup olha 90 dias; 400 dá folga sem crescer para sempre).
func (r *ChannelEventRepository) PruneDailySummaries(ctx context.Context, beforeDay string) (int64, error) {
	res := r.db.WithContext(ctx).
		Where("day < ?", beforeDay).
		Delete(&models.ChannelEventDailySummary{})
	return res.RowsAffected, res.Error
}
