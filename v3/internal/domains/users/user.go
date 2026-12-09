// Package users gerencia os usuários do Telegram conhecidos pelo bot.
package users

import "time"

// User é um usuário persistido.
type User struct {
	ID            int64
	FirstName     string
	LastName      string
	Username      string
	LanguageCode  string
	IsAdmin       bool
	IsBlacklisted bool
	IsContributor bool
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// TelegramProfile são os dados de usuário vindos de um update.
type TelegramProfile struct {
	ID           int64
	FirstName    string
	LastName     string
	Username     string
	LanguageCode string
}
