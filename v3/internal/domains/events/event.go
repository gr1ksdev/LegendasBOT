// Package events registra logs de auditoria dos canais de forma assíncrona.
package events

import "context"

// Event é um registro de auditoria/log de canal.
type Event struct {
	ChannelID         int64
	ChannelTitle      string
	OwnerID           int64
	ActorID           int64
	Source            string
	Type              string
	Status            string
	MessageType       string
	TelegramMessageID int
	Error             string
	Metadata          map[string]any
}

// Store persiste eventos.
type Store interface {
	Record(ctx context.Context, e Event) error
}
