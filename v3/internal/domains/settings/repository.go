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
