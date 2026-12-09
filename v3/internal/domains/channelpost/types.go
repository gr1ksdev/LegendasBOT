// Package channelpost processa posts publicados em canais: decide legenda,
// botões, permissões e envia o resultado.
package channelpost

import "strings"

// MessageType classifica o conteúdo de um post.
type MessageType string

const (
	MessageTypeText      MessageType = "text"
	MessageTypeAudio     MessageType = "audio"
	MessageTypeSticker   MessageType = "sticker"
	MessageTypePhoto     MessageType = "photo"
	MessageTypeVideo     MessageType = "video"
	MessageTypeAnimation MessageType = "animation"
	MessageTypeDocument  MessageType = "document"
)

// Entity é uma entidade de mensagem do Telegram, independente da lib de
// transporte (a conversão fica no adapter).
type Entity struct {
	Type          string
	Offset        int
	Length        int
	URL           string
	Language      string
	CustomEmojiID string
	UserID        int64
}

// Button é um botão inline v3.
type Button struct {
	ID    string
	Label string
	URL   string
	Style string
	Row   int
	Col   int
}

// Caption é uma legenda configurada: padrão, customizada (#hashtag) ou
// template do usuário (!prefixo).
type Caption struct {
	Code         string // hashtag/prefixo, quando aplicável
	Text         string
	EntitiesJSON string
	UseEntities  bool
	LinkPreview  bool
	Buttons      []Button
}

// MessagePermissions controla o que pode ser editado por tipo de mídia.
type MessagePermissions struct {
	LinkPreview bool
	Message     bool
	Audio       bool
	Video       bool
	Photo       bool
	Document    bool
	Sticker     bool
	GIF         bool
	Reactions   bool
}

// ButtonPermissions controla em que tipos de mídia botões podem aparecer.
type ButtonPermissions struct {
	Message  bool
	Audio    bool
	Video    bool
	Photo    bool
	Document bool
	Sticker  bool
	GIF      bool
}

// Channel é a configuração do canal necessária ao pipeline.
type Channel struct {
	ID    int64
	Title string

	OwnerID int64

	DynamicLinks   bool
	DLBotButtons   bool
	DLBotCaptions  bool
	DLBotReactions bool

	DefaultCaption *Caption
	CustomCaptions []Caption
	Buttons        []Button

	Reactions              []string
	ReactionPosition       int
	NativeReactions        []string
	NativeReactionsEnabled bool
	NativeReactionMode     string

	OwnerBlacklisted bool
	Separator        *Separator

	NewPackCaption        string
	NewPackButtons        bool
	NewPackStickerButtons bool
	NewPackPosition       string
	NewPackReplyToSticker bool

	MessagePermissions *MessagePermissions
	ButtonPermissions  *ButtonPermissions
}

// Separator é o sticker ou emoji enviado após o post.
type Separator struct {
	Type          string // sticker | custom_emoji
	StickerFileID string
	EmojiText     string
	EmojiID       string
}

// FindCustomCaption busca uma legenda customizada pelo código (#hashtag),
// sem diferenciar maiúsculas.
func (c *Channel) FindCustomCaption(code string) *Caption {
	if c == nil || code == "" {
		return nil
	}
	for i := range c.CustomCaptions {
		if strings.EqualFold(c.CustomCaptions[i].Code, code) {
			return &c.CustomCaptions[i]
		}
	}
	return nil
}

// MediaItem é um item de álbum (media group).
type MediaItem struct {
	MessageID       int
	FileID          string
	HasCaption      bool
	Caption         string
	CaptionEntities []Entity
}

// Post é o post recebido do canal, já normalizado pelo adapter.
type Post struct {
	ChatID       int64
	ChatTitle    string
	ChatUsername string
	MessageID    int
	SenderID     int64
	ViaBotID     int64

	Type            MessageType
	Text            string
	Entities        []Entity
	Caption         string
	CaptionEntities []Entity
	MediaFileID     string
	StickerFileID   string
	StickerSetName  string

	MediaGroupID  string
	GroupMessages []MediaItem
}

// IsMediaGroup indica álbum de mídia.
func (p Post) IsMediaGroup() bool { return p.MediaGroupID != "" }

// BaseText devolve o texto e as entities do post original.
func (p Post) BaseText() (string, []Entity) {
	if p.IsMediaGroup() {
		for _, m := range p.GroupMessages {
			if m.HasCaption {
				return m.Caption, m.CaptionEntities
			}
		}
		return "", nil
	}
	if p.Type == MessageTypeText {
		return p.Text, p.Entities
	}
	return p.Caption, p.CaptionEntities
}
