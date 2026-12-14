package database

import (
	"context"
	"errors"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/metrics"
	"gorm.io/gorm"
)

// metricsPlugin mede duração/erros de toda operação GORM por tipo de
// operação (lista fechada). Sem label de tabela/query: cardinalidade
// e vazamento de SQL ficam fora; o pool vai nos gauges do scrape.
type metricsPlugin struct{}

func (metricsPlugin) Name() string { return "freddybot:metrics" }

type metricsCtxKey struct{}

func (metricsPlugin) Initialize(db *gorm.DB) error {
	// O tipo do processor de callbacks do GORM não é exportado; cada
	// operação entra como closure que registra before/after nela.
	type operation struct {
		name     string
		register func(before, after func(*gorm.DB))
	}
	ops := []operation{
		{"query", func(b, a func(*gorm.DB)) {
			_ = db.Callback().Query().Before("gorm:query").Register("freddybot:metrics:before:query", b)
			_ = db.Callback().Query().After("gorm:query").Register("freddybot:metrics:after:query", a)
		}},
		{"create", func(b, a func(*gorm.DB)) {
			_ = db.Callback().Create().Before("gorm:create").Register("freddybot:metrics:before:create", b)
			_ = db.Callback().Create().After("gorm:create").Register("freddybot:metrics:after:create", a)
		}},
		{"update", func(b, a func(*gorm.DB)) {
			_ = db.Callback().Update().Before("gorm:update").Register("freddybot:metrics:before:update", b)
			_ = db.Callback().Update().After("gorm:update").Register("freddybot:metrics:after:update", a)
		}},
		{"delete", func(b, a func(*gorm.DB)) {
			_ = db.Callback().Delete().Before("gorm:delete").Register("freddybot:metrics:before:delete", b)
			_ = db.Callback().Delete().After("gorm:delete").Register("freddybot:metrics:after:delete", a)
		}},
		{"row", func(b, a func(*gorm.DB)) {
			_ = db.Callback().Row().Before("gorm:row").Register("freddybot:metrics:before:row", b)
			_ = db.Callback().Row().After("gorm:row").Register("freddybot:metrics:after:row", a)
		}},
		{"raw", func(b, a func(*gorm.DB)) {
			_ = db.Callback().Raw().Before("gorm:raw").Register("freddybot:metrics:before:raw", b)
			_ = db.Callback().Raw().After("gorm:raw").Register("freddybot:metrics:after:raw", a)
		}},
	}
	for _, op := range ops {
		op := op
		op.register(
			func(tx *gorm.DB) {
				tx.Statement.Context = context.WithValue(tx.Statement.Context, metricsCtxKey{}, time.Now())
			},
			func(tx *gorm.DB) {
				if start, ok := tx.Statement.Context.Value(metricsCtxKey{}).(time.Time); ok && !start.IsZero() {
					metrics.Observe("db_operation_duration_seconds",
						"Duracao das operacoes do banco por tipo.",
						time.Since(start).Seconds(), metrics.Labels{"operation": op.name})
				}
				result := "ok"
				if tx.Error != nil {
					if errors.Is(tx.Error, gorm.ErrRecordNotFound) {
						result = "not_found"
					} else {
						result = "error"
					}
				}
				metrics.Inc("db_operations_total", "Operacoes do banco por tipo e resultado.",
					metrics.Labels{"operation": op.name, "result": result})
			})
	}
	return nil
}
