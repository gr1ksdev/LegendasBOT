// Package broadcast envia avisos para usuários/canais de forma assíncrona,
// com jobs persistidos, entregas individuais e relatório.
package broadcast

import (
	"errors"
	"strings"
	"time"
)

// Audiências suportadas.
const (
	AudienceUsers    = "users"
	AudienceChannels = "channels"
	AudienceSingle   = "single"
)

// Status de um job.
const (
	StatusQueued   = "queued"
	StatusSending  = "sending"
	StatusDone     = "done"
	StatusCanceled = "canceled"
)

// Status de uma entrega.
const (
	DeliveryPending    = "pending"
	DeliveryProcessing = "processing"
	DeliverySent       = "sent"
	DeliveryFailed     = "failed"
	DeliverySkipped    = "skipped"
)

// Erros de negócio.
var (
	ErrEmptyMessage    = errors.New("mensagem vazia")
	ErrNoRecipients    = errors.New("nenhum destinatário")
	ErrInvalidAudience = errors.New("audiência inválida")
	ErrNotFound        = errors.New("broadcast não encontrado")
	ErrInvalidState    = errors.New("operação inválida neste estado")
)

// Button é um botão inline do aviso.
type Button struct {
	Label        string `json:"label"`
	URL          string `json:"url,omitempty"`
	CallbackData string `json:"callbackData,omitempty"`
	Style        string `json:"style,omitempty"`
}

// Message é o conteúdo do aviso (mesmo espírito do Post Builder).
type Message struct {
	Text               string   `json:"text"`
	EntitiesJSON       string   `json:"entitiesJson,omitempty"`
	MediaType          string   `json:"mediaType,omitempty"`
	MediaFileID        string   `json:"mediaFileId,omitempty"`
	Buttons            []Button `json:"buttons,omitempty"`
	DisableLinkPreview bool     `json:"disableLinkPreview,omitempty"`
}

// Empty indica mensagem sem texto nem mídia.
func (m Message) Empty() bool {
	return strings.TrimSpace(m.Text) == "" && m.MediaFileID == ""
}

// JobInput parametriza um novo broadcast.
type JobInput struct {
	Audience string
	TargetID int64 // somente para AudienceSingle
	Message  Message
	SendAt   time.Time // zero = agora
}

// Job é um envio em massa persistido.
type Job struct {
	ID         string    `json:"id"`
	ActorID    int64     `json:"actorId"`
	Audience   string    `json:"audience"`
	TargetID   int64     `json:"targetId,omitempty"`
	Message    Message   `json:"payload"`
	SendAt     time.Time `json:"sendAt"`
	Status     string    `json:"status"`
	Total      int       `json:"total"`
	Sent       int       `json:"sent"`
	Failed     int       `json:"failed"`
	Skipped    int       `json:"skipped"`
	LastError  string    `json:"lastError,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
	StartedAt  time.Time `json:"startedAt,omitempty"`
	FinishedAt time.Time `json:"finishedAt,omitempty"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

// Recipient é um destinatário resolvido da audiência.
type Recipient struct {
	Type string // user | channel
	ID   int64
}

// Delivery é a entrega individual de um job.
type Delivery struct {
	ID          string
	BroadcastID string
	TargetType  string
	TargetID    int64
	Status      string
	Attempts    int
	Error       string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}
