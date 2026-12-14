package models

import "time"

type UserPostTemplate struct {
	ID           string    `gorm:"type:text;primaryKey"`
	OwnerID      int64     `gorm:"index"`
	Name         string    `gorm:"type:text"`
	TemplateData string    `gorm:"type:text"`
	CreatedAt    time.Time `gorm:"autoCreateTime"`
	UpdatedAt    time.Time `gorm:"autoUpdateTime"`
}
