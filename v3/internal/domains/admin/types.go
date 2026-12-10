// Package admin reúne as operações administrativas do bot.
package admin

import (
	"encoding/json"
	"time"
)

// UserSummary é a visão de usuário do painel admin.
type UserSummary struct {
	ID            int64     `json:"userId"`
	FirstName     string    `json:"firstName"`
	Username      string    `json:"username"`
	IsAdmin       bool      `json:"isAdmin"`
	IsBlacklisted bool      `json:"isBlacklisted"`
	IsContributor bool      `json:"isContributor"`
	CreatedAt     time.Time `json:"createdAt"`
}

// ChannelSummary é a visão de canal do painel admin.
type ChannelSummary struct {
	ID        int64     `json:"channelId"`
	Title     string    `json:"title"`
	OwnerID   int64     `json:"ownerId"`
	OwnerName string    `json:"ownerName"`
	CreatedAt time.Time `json:"createdAt"`
}

// Setting é uma configuração global do servidor.
type Setting struct {
	Key       string          `json:"key"`
	Value     json.RawMessage `json:"value"`
	UpdatedAt time.Time       `json:"updatedAt"`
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
