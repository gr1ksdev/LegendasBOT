package models

import "time"

type AutoDeletePost struct {
	ID        uint  `gorm:"primaryKey;autoIncrement"`
	ChannelID int64 `gorm:"index:idx_autodel_due"`
	MessageID int
	DeleteAt  time.Time `gorm:"index:idx_autodel_due"`
	Status    string    `gorm:"index:idx_autodel_due;default:'pending'"` // "pending" | "processing" | "deleted" | "failed"
	// BroadcastID/ActorID: preenchidos quando a exclusão vem de um
	// broadcast do Painel Admin (deleteAfterMinutes); vazios no
	// auto-delete comum de post de canal. Migration 0012.
	BroadcastID string `gorm:"type:text;index:idx_autodel_broadcast"`
	ActorID     int64
	// RetryCount conta as tentativas de exclusão já feitas
	// (migration 0014): falha transitória/429 reagenda com backoff
	// em vez de virar failed terminal na primeira falha.
	RetryCount int `gorm:"default:0"`
	LastError  string
	DeletedAt  *time.Time
	CreatedAt  time.Time `gorm:"autoCreateTime"`
	UpdatedAt  time.Time `gorm:"autoUpdateTime"`
}
