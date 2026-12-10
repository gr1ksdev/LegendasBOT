// Package admin reúne as operações administrativas do bot.
package admin

import (
	"encoding/json"
	"time"
)

// UserSummary é a visão de usuário do painel admin.
type UserSummary struct {
	ID            int64
	FirstName     string
	Username      string
	IsAdmin       bool
	IsBlacklisted bool
	IsContributor bool
	CreatedAt     time.Time
}

// ChannelSummary é a visão de canal do painel admin.
type ChannelSummary struct {
	ID        int64
	Title     string
	OwnerID   int64
	OwnerName string
	CreatedAt time.Time
}

// Setting é uma configuração global do servidor.
type Setting struct {
	Key       string
	Value     json.RawMessage
	UpdatedAt time.Time
}

// Page é a paginação das listagens.
type Page struct {
	Limit  int
	Offset int
}

// Limites de paginação.
const (
	DefaultLimit = 50
	MaxLimit     = 200
)

// Normalize aplica limites seguros.
func (p Page) Normalize() Page {
	if p.Limit <= 0 {
		p.Limit = DefaultLimit
	}
	if p.Limit > MaxLimit {
		p.Limit = MaxLimit
	}
	if p.Offset < 0 {
		p.Offset = 0
	}
	return p
}
