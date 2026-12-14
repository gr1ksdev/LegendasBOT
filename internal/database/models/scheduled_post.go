package models

import "time"

type ScheduledPost struct {
	ID           string `gorm:"type:text;primaryKey"`
	OwnerID      int64  `gorm:"index:idx_schedule_owner"`
	ChannelID    int64  `gorm:"index"`
	ChannelTitle string
	PostData     string `gorm:"type:text"` // JSON do PostBuilderState

	ScheduleType string     // "once" | "daily" | "weekly" | "queue"
	ScheduleTime string     // "HH:MM" UTC para recorrente
	ScheduledAt  *time.Time // datetime exato para "once"
	ScheduleDays string     // JSON "[1,3,5]" para weekly
	NextRunAt    time.Time  `gorm:"index:idx_schedule_next_run"`
	RepeatUntil  *time.Time
	IntervalMin  int `gorm:"default:0"`
	WindowStart  string
	WindowEnd    string

	QueueGroupID  string `gorm:"index:idx_schedule_queue"`
	QueuePosition int
	LoopQueue     bool
	PinMessage    bool `gorm:"default:false"`
	AutoDeleteMin int  `gorm:"default:0"`

	Status       string `gorm:"index:idx_schedule_next_run"` // "pending"|"processing"|"sent"|"cancelled"|"paused"|"failed"
	ProcessingAt *time.Time
	SentAt       *time.Time
	SentCount    int
	LastError    string
	RetryCount   int
	CreatedAt    time.Time `gorm:"autoCreateTime"`
	UpdatedAt    time.Time `gorm:"autoUpdateTime"`
}
