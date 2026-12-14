package models

import "time"

type UserCaptionTemplate struct {
	ID        string                      `gorm:"type:text;primaryKey"`
	UserID    int64                       `gorm:"index:idx_user_template_code,unique"`
	Code      string                      `gorm:"index:idx_user_template_code,unique"`
	Caption   string                      `gorm:"type:text"`
	Reactions string                      `gorm:"type:text"`
	Buttons   []UserCaptionTemplateButton `gorm:"foreignKey:OwnerTemplateID;constraint:OnDelete:CASCADE;"`
	CreatedAt time.Time                   `gorm:"autoCreateTime"`
	UpdatedAt time.Time                   `gorm:"autoUpdateTime"`
}

type UserCaptionTemplateButton struct {
	ButtonID        string `gorm:"type:text;primaryKey"`
	NameButton      string `gorm:"type:text;not null"`
	ButtonURL       string `gorm:"type:text"`
	Style           string `gorm:"type:text"`
	PositionX       int    `gorm:"default:0"`
	PositionY       int    `gorm:"default:0"`
	OwnerTemplateID string `gorm:"index"`
}
