// Package models contém apenas as entidades GORM (schema do banco).
//
// Models NÃO são serializados para a API: sem tags json de propósito
// (Frente C). Toda resposta HTTP passa por DTOs em internal/api/dto, que
// reproduzem o JSON legado byte a byte (testes golden). Não adicione
// tags json aqui nem devolva model cru de controller.
//
// Única serialização interna de model: o cache de canal
// (internal/cache/channel.go) grava models.Channel em JSON no Redis com
// chave versionada (channel:v3) — o formato é detalhe interno e a
// versão da chave sobe se ele mudar.
package models

import "time"

type ServerConfig struct {
	ID                      uint `gorm:"primaryKey"`
	Maintence               bool `gorm:"column:maintence;default:false"`
	ForceJoin               bool `gorm:"default:false"`
	GlobalDefaultCaption    string
	GlobalNewPackCaption    string
	FixedPostBuilderEnabled bool      `gorm:"default:true"`
	FixedPostBuilderKey     string    `gorm:"default:legendasbot"`
	FixedPostBuilderPayload string    `gorm:"type:text"`
	LogRetentionDays        int       `gorm:"default:30"`
	LogsEnabled             bool      `gorm:"default:true"`
	CreatedAt               time.Time `gorm:"autoCreateTime"`
	UpdatedAt               time.Time `gorm:"autoUpdateTime"`
}

type User struct {
	UserId    int64 `gorm:"primaryKey"` // ID do Telegram
	FirstName string
	LastName  string
	// PhotoURL é a foto de perfil do Telegram (photo_url do InitData
	// validado no login). Pode mudar/expirar: atualizada a cada login;
	// vazia = dashboard cai nas iniciais.
	PhotoURL      string
	Username      string `gorm:"index"`
	IsAdmin       bool   `gorm:"default:false"`
	IsBlacklisted bool   `gorm:"default:false"`
	IsContribute  bool   `gorm:"default:false"`
	// TokenVersion é a versão de sessão do usuário (claim `tv` do JWT):
	// logout/blacklist/toggle de admin incrementam e revogam tokens antigos.
	TokenVersion int64 `gorm:"not null;default:1"`
	// BroadcastUnreachableAt marca quando um broadcast tomou erro
	// permanente deste usuário (bloqueou o bot, conta desativada,
	// chat inexistente; migration 0020). Enquanto preenchido, o
	// usuário sai dos próximos broadcasts em massa; volta só com
	// interação privada com o bot ou entrega direta (target=single
	// ou /send) — login na dashboard e envio em massa não limpam.
	BroadcastUnreachableAt *time.Time
	Channels               []Channel `gorm:"foreignKey:OwnerID"`
	CreatedAt              time.Time `gorm:"autoCreateTime;index"`
	UpdatedAt              time.Time `gorm:"autoUpdateTime"`
}

type Channel struct {
	ID                     int64 `gorm:"primaryKey"` // ID do Telegram
	Title                  string
	NewPackCaption         string
	NewPackMessageButtons  *bool   `gorm:"default:true"`
	NewPackStickerButtons  *bool   `gorm:"default:true"`
	NewPackMessagePosition *string `gorm:"default:above"`
	NewPackReplyToSticker  *bool   `gorm:"default:false"`
	InviteURL              string
	OwnerID                int64           `gorm:"index"`
	Owner                  *User           `gorm:"foreignKey:OwnerID"`
	DefaultCaption         *DefaultCaption `gorm:"foreignKey:OwnerChannelID;constraint:OnDelete:CASCADE;"`
	Buttons                []Button        `gorm:"foreignKey:OwnerChannelID;constraint:OnDelete:CASCADE;"`
	Separator              *Separator      `gorm:"foreignKey:OwnerChannelID;constraint:OnDelete:CASCADE;"`
	CustomCaptions         []CustomCaption `gorm:"foreignKey:OwnerChannelID;constraint:OnDelete:CASCADE;"`
	TokenVersion           int64           `gorm:"not null;default:1"`
	Reactions              string
	ReactionPosition       int  `gorm:"default:0"`
	DynamicLinks           bool `gorm:"default:false"`
	DLBotButtons           bool `gorm:"default:true"`
	DLBotCaptions          bool `gorm:"default:true"`
	DLBotReactions         bool `gorm:"default:true"`
	NativeReactionsEnabled bool `gorm:"default:false"`
	NativeReactions        string
	NativeReactionMode     string `gorm:"default:random"`
	// BroadcastUnreachableAt marca erro permanente de broadcast
	// neste canal (bot removido/sem direitos/chat inexistente;
	// migration 0021): sai dos broadcasts em massa até o bot
	// voltar a ser admin (bot_restored) ou um envio direto
	// (/send) ser entregue.
	BroadcastUnreachableAt *time.Time
	CreatedAt              time.Time `gorm:"autoCreateTime"`
	UpdatedAt              time.Time `gorm:"autoUpdateTime;index"`
}

type ChannelEvent struct {
	ID                string `gorm:"type:text;primaryKey"`
	ChannelID         int64  `gorm:"index;index:idx_channel_event_channel_created"`
	ChannelTitle      string `gorm:"index"`
	OwnerID           int64  `gorm:"index;index:idx_channel_event_owner_created"`
	ActorID           int64  `gorm:"index"`
	Source            string `gorm:"index"`
	EventType         string `gorm:"index"`
	Status            string `gorm:"index"`
	MessageType       string
	TelegramMessageID int
	SessionID         string    `gorm:"index"`
	ErrorMessage      string    `gorm:"type:text"`
	Metadata          string    `gorm:"type:text"`
	CreatedAt         time.Time `gorm:"autoCreateTime;index;index:idx_channel_event_channel_created,sort:desc;index:idx_channel_event_owner_created,sort:desc"`
}

type DefaultCaption struct {
	CaptionID         string `gorm:"type:text;primaryKey"`
	Caption           string
	Entities          string             `gorm:"type:text"`     // JSON das MessageEntities (legado, nao utilizado na edicao)
	UseEntities       bool               `gorm:"default:false"` // Usar entities ao invés de DetectParseMode
	MessagePermission *MessagePermission `gorm:"foreignKey:OwnerCaptionID;constraint:OnDelete:CASCADE;"`
	ButtonsPermission *ButtonsPermission `gorm:"foreignKey:OwnerCaptionID;constraint:OnDelete:CASCADE;"`
	OwnerChannelID    int64              `gorm:"unique;index"`
	CreatedAt         time.Time          `gorm:"autoCreateTime"`
	UpdatedAt         time.Time          `gorm:"autoUpdateTime"`
}

type MessagePermission struct {
	MessagePermissionID string    `gorm:"type:text;primaryKey"`
	LinkPreview         bool      `gorm:"default:true"`
	Message             bool      `gorm:"default:true"`
	Audio               bool      `gorm:"default:true"`
	Video               bool      `gorm:"default:true"`
	Photo               bool      `gorm:"default:true"`
	Document            bool      `gorm:"default:true"`
	Sticker             bool      `gorm:"default:true"`
	GIF                 bool      `gorm:"default:true"`
	Reactions           bool      `gorm:"default:true"`
	OwnerCaptionID      string    `gorm:"unique;index"`
	CreatedAt           time.Time `gorm:"autoCreateTime"`
	UpdatedAt           time.Time `gorm:"autoUpdateTime"`
}

type ButtonsPermission struct {
	ButtonsPermissionID string    `gorm:"type:text;primaryKey"`
	Message             bool      `gorm:"default:true"`
	Audio               bool      `gorm:"default:true"`
	Video               bool      `gorm:"default:true"`
	Photo               bool      `gorm:"default:true"`
	Document            bool      `gorm:"default:true"`
	Sticker             bool      `gorm:"default:true"`
	GIF                 bool      `gorm:"default:true"`
	OwnerCaptionID      string    `gorm:"unique;index"`
	CreatedAt           time.Time `gorm:"autoCreateTime"`
	UpdatedAt           time.Time `gorm:"autoUpdateTime"`
}

type Button struct {
	ButtonID       string `gorm:"type:text;primaryKey"`
	NameButton     string
	ButtonURL      string
	Style          string    `gorm:"type:text"`
	PositionX      int       `gorm:"default:0;index:idx_button_pos"`
	PositionY      int       `gorm:"default:0;index:idx_button_pos"`
	OwnerChannelID int64     `gorm:"index"`
	CreatedAt      time.Time `gorm:"autoCreateTime"`
	UpdatedAt      time.Time `gorm:"autoUpdateTime"`
}

type Separator struct {
	ID                string    `gorm:"type:text;primaryKey"`
	Type              string    `gorm:"type:text;default:sticker"` // "sticker" ou "custom_emoji"
	SeparatorID       string    // FileID do sticker (tipo "sticker")
	SeparatorURL      string    // URL do sticker (tipo "sticker")
	EmojiText         string    // caractere do emoji (tipo "custom_emoji")
	EmojiID           string    // ID do primeiro emoji customizado (tipo "custom_emoji")
	EmojiEntitiesJSON string    // JSON completo das entities custom_emoji (para multiplos emojis diferentes)
	OwnerChannelID    int64     `gorm:"unique;index"`
	CreatedAt         time.Time `gorm:"autoCreateTime"`
	UpdatedAt         time.Time `gorm:"autoUpdateTime"`
}

type CustomCaption struct {
	CaptionID      string `gorm:"type:text;primaryKey"`
	Code           string `gorm:"index:idx_hashtag_lookup"`
	Caption        string
	LinkPreview    bool
	Buttons        []CustomCaptionButton `gorm:"foreignKey:OwnerCaptionID;constraint:OnDelete:CASCADE;"`
	OwnerChannelID int64                 `gorm:"index;index:idx_hashtag_lookup"`
	CreatedAt      time.Time             `gorm:"autoCreateTime"`
	UpdatedAt      time.Time             `gorm:"autoUpdateTime"`
}

type CustomCaptionButton struct {
	ButtonID       string `gorm:"type:text;primaryKey"`
	NameButton     string
	ButtonURL      string
	Style          string    `gorm:"type:text"`
	PositionX      int       `gorm:"default:0"`
	PositionY      int       `gorm:"default:0"`
	OwnerCaptionID string    `gorm:"index"`
	CreatedAt      time.Time `gorm:"autoCreateTime"`
	UpdatedAt      time.Time `gorm:"autoUpdateTime"`
}

// ── Custom Emoji (cache global do arquivo) ──
type CustomEmoji struct {
	EmojiID  string `gorm:"primaryKey;type:text"`
	FileData []byte `gorm:"type:bytea"`              // BLOB do arquivo (bytea no PostgreSQL)
	FileType string `gorm:"type:text;default:.webp"` // ".webp", ".webm" ou ".tgs"
	// LastAccessedAt alimenta a eviction LRU do cache de emojis
	// (retenção apaga os menos usados acima do teto). NULL = legado,
	// tratado como o mais antigo.
	LastAccessedAt *time.Time
	CreatedAt      time.Time `gorm:"autoCreateTime"`
	UpdatedAt      time.Time `gorm:"autoUpdateTime"`
}

// ── User → Emoji Access (controle de quem pode visualizar) ──
type UserEmojiAccess struct {
	ID        uint      `gorm:"primaryKey;autoIncrement"`
	UserID    int64     `gorm:"index:idx_user_emoji,unique"`
	EmojiID   string    `gorm:"index:idx_user_emoji,unique;type:text"`
	CreatedAt time.Time `gorm:"autoCreateTime"`
}

type Vote struct {
	ID              uint   `gorm:"primaryKey"`
	ChatID          int64  `gorm:"index:idx_vote_user,unique;index:idx_vote_count"`
	MessageID       int    `gorm:"index:idx_vote_user,unique;index:idx_vote_count"`
	InlineMessageID string `gorm:"index:idx_vote_user,unique;index:idx_vote_count"`
	UserID          int64  `gorm:"index:idx_vote_user,unique"`
	Emoji           string `gorm:"index:idx_vote_count"`
	CreatedAt       time.Time
}
