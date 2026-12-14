package types

// Tipos de entrada do core (Frente C): controllers e handlers do Telegram
// não constroem models GORM direto; passam estes inputs e o service monta
// o model. Sem tags JSON: não são payload de API.

// UserUpsertInput é o cadastro/atualização básica de usuário (login e
// middleware do Telegram). Flags de admin/blacklist não entram: o upsert
// preserva as existentes em conflito.
type UserUpsertInput struct {
	UserID    int64
	FirstName string
	LastName  string
	PhotoURL  string
	Username  string
}

// SeparatorInput é a criação/atualização do separador de um canal.
// ID vazio é gerado pelo repositório.
type SeparatorInput struct {
	ID                string
	Type              string
	SeparatorID       string
	SeparatorURL      string
	EmojiText         string
	EmojiID           string
	EmojiEntitiesJSON string
	OwnerChannelID    int64
}

// UserCaptionTemplateButtonInput é a criação de botão de template do usuário.
type UserCaptionTemplateButtonInput struct {
	ButtonID        string
	NameButton      string
	ButtonURL       string
	Style           string
	PositionX       int
	PositionY       int
	OwnerTemplateID string
}
