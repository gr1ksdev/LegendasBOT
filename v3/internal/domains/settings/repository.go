// Package settings lê as configurações globais do servidor.
package settings

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository acessa a tabela server_settings (chave-valor JSONB).
type Repository struct {
	pool *pgxpool.Pool
}

// New cria o repositório.
func New(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

// Maintenance informa se o bot está em modo manutenção.
func (r *Repository) Maintenance(ctx context.Context) bool {
	var raw []byte
	if err := r.pool.QueryRow(ctx,
		"SELECT value FROM server_settings WHERE key = 'maintenance'").Scan(&raw); err != nil {
		return false
	}

	var enabled bool
	if err := json.Unmarshal(raw, &enabled); err == nil {
		return enabled
	}
	var obj struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.Unmarshal(raw, &obj); err == nil {
		return obj.Enabled
	}
	return false
}

// GlobalCaptions retorna as legendas globais padrão e de novo pack.
func (r *Repository) GlobalCaptions(ctx context.Context) (defaultCaption, newPackCaption string) {
	read := func(key string) string {
		var raw []byte
		if err := r.pool.QueryRow(ctx,
			"SELECT value FROM server_settings WHERE key = $1", key).Scan(&raw); err != nil {
			return ""
		}
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return ""
		}
		return s
	}
	return read("captions.global_default"), read("captions.global_new_pack")
}

// BasePrice retorna o preço base da assinatura premium em Stars.
func (r *Repository) BasePrice(ctx context.Context) int {
	var raw []byte
	if err := r.pool.QueryRow(ctx,
		"SELECT value FROM server_settings WHERE key = 'subscription.base_price'").Scan(&raw); err != nil {
		return 80
	}
	var price int
	if err := json.Unmarshal(raw, &price); err == nil && price > 0 {
		return price
	}
	return 80
}

// LogRetentionDays informa por quantos dias manter os logs de canal.
func (r *Repository) LogRetentionDays(ctx context.Context) int {
	var raw []byte
	if err := r.pool.QueryRow(ctx,
		"SELECT value FROM server_settings WHERE key = 'logs.retention_days'").Scan(&raw); err != nil {
		return 30
	}
	var days int
	if err := json.Unmarshal(raw, &days); err == nil && days > 0 {
		return days
	}
	return 30
}
