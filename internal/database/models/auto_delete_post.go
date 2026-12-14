package models

import "time"

type AutoDeletePost struct {
	ID        uint  `gorm:"primaryKey;autoIncrement"`
	ChannelID int64 `gorm:"index:idx_autodel_due"`
	MessageID int
	DeleteAt  time.Time `gorm:"index:idx_autodel_due"`
	Status    string    `gorm:"index:idx_autodel_due;default:'pending'"` // "pending" | "processing" | "deleted" | "failed"
	LastError string
	DeletedAt *time.Time
	CreatedAt time.Time `gorm:"autoCreateTime"`
	UpdatedAt time.Time `gorm:"autoUpdateTime"`
}
