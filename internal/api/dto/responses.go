package dto

import (
	"encoding/json"
	"time"
)

// DTOs de resposta da Frente C (schema/DTOs): substituem models GORM crus e
// gin.H soltos nos controllers. O JSON é idêntico ao anterior — inclusive
// snake_case legado (first_name, created_at), a grafia "maintence", o
// "TokenVersion" sem tag no model e o emojiEntitiesJson minúsculo do
// separator cru. A ordem dos campos segue a do model (ou a alfabética do
// gin.H, que o encoding/json emite ordenada) para a resposta ser
// byte-idêntica; os testes golden em mapper_golden_test.go provam isso.

// UserFullDTO é o equivalente completo do model User (admin/users e
// admin/overview), diferente do UserDTO enxuto do dashboard do usuário.
type UserFullDTO struct {
	ID            int64            `json:"id"`
	FirstName     string           `json:"first_name"`
	LastName      string           `json:"last_name,omitempty"`
	PhotoURL      string           `json:"photo_url,omitempty"`
	Username      string           `json:"username"`
	IsAdmin       bool             `json:"is_admin"`
	IsBlacklisted bool             `json:"is_blacklisted"`
	IsContribute  bool             `json:"isContribute"`
	Features      string           `json:"features"`
	Channels      []ChannelFullDTO `json:"channels"`
	CreatedAt     time.Time        `json:"created_at"`
	UpdatedAt     time.Time        `json:"updated_at"`
}

// ChannelFullDTO é o equivalente completo do model Channel.
type ChannelFullDTO struct {
	ID                     int64                  `json:"id"`
	Title                  string                 `json:"title"`
	NewPackCaption         string                 `json:"newPackCaption"`
	NewPackMessageButtons  *bool                  `json:"newPackMessageButtons"`
	NewPackStickerButtons  *bool                  `json:"newPackStickerButtons"`
	NewPackMessagePosition *string                `json:"newPackMessagePosition"`
	NewPackReplyToSticker  *bool                  `json:"newPackReplyToSticker"`
	InviteURL              string                 `json:"inviteUrl"`
	OwnerID                int64                  `json:"ownerId"`
	Owner                  *UserFullDTO           `json:"owner,omitempty"`
	DefaultCaption         *DefaultCaptionFullDTO `json:"defaultCaption,omitempty"`
	Buttons                []ButtonFullDTO        `json:"buttons"`
	Separator              *SeparatorFullDTO      `json:"separator,omitempty"`
	CustomCaptions         []CustomCaptionFullDTO `json:"customCaptions"`
	TokenVersion           int64                  `json:"TokenVersion"`
	Reactions              string                 `json:"reactions"`
	ReactionPosition       int                    `json:"reactionPosition"`
	DynamicLinks           bool                   `json:"dynamicLinks"`
	DLBotButtons           bool                   `json:"dlBotButtons"`
	DLBotCaptions          bool                   `json:"dlBotCaptions"`
	DLBotReactions         bool                   `json:"dlBotReactions"`
	NativeReactionsEnabled bool                   `json:"nativeReactionsEnabled"`
	NativeReactions        string                 `json:"nativeReactions"`
	NativeReactionMode     string                 `json:"nativeReactionMode"`
	CreatedAt              time.Time              `json:"created_at"`
	UpdatedAt              time.Time              `json:"updated_at"`
}

type DefaultCaptionFullDTO struct {
	CaptionID         string                    `json:"captionId"`
	Caption           string                    `json:"caption"`
	Entities          string                    `json:"entities"`
	UseEntities       bool                      `json:"useEntities"`
	MessagePermission *MessagePermissionFullDTO `json:"messagePermission,omitempty"`
	ButtonsPermission *ButtonsPermissionFullDTO `json:"buttonsPermission,omitempty"`
	OwnerChannelID    int64                     `json:"ownerChannelId"`
	CreatedAt         time.Time                 `json:"created_at"`
	UpdatedAt         time.Time                 `json:"updated_at"`
}

type MessagePermissionFullDTO struct {
	MessagePermissionID string    `json:"messagePermissionId"`
	LinkPreview         bool      `json:"linkPreview"`
	Message             bool      `json:"message"`
	Audio               bool      `json:"audio"`
	Video               bool      `json:"video"`
	Photo               bool      `json:"photo"`
	Document            bool      `json:"document"`
	Sticker             bool      `json:"sticker"`
	GIF                 bool      `json:"gif"`
	Reactions           bool      `json:"reactions"`
	OwnerCaptionID      string    `json:"ownerCaptionId"`
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`
}

type ButtonsPermissionFullDTO struct {
	ButtonsPermissionID string    `json:"buttonsPermissionId"`
	Message             bool      `json:"message"`
	Audio               bool      `json:"audio"`
	Video               bool      `json:"video"`
	Photo               bool      `json:"photo"`
	Document            bool      `json:"document"`
	Sticker             bool      `json:"sticker"`
	GIF                 bool      `json:"gif"`
	OwnerCaptionID      string    `json:"ownerCaptionId"`
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`
}

type ButtonFullDTO struct {
	ButtonID       string    `json:"buttonId"`
	NameButton     string    `json:"nameButton"`
	ButtonURL      string    `json:"buttonUrl"`
	Style          string    `json:"style,omitempty"`
	PositionX      int       `json:"positionX"`
	PositionY      int       `json:"positionY"`
	OwnerChannelID int64     `json:"ownerChannelId"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// SeparatorFullDTO é o separator cru aninhado no ChannelFullDTO. Note
// emojiEntitiesJson (minúsculo), diferente do SeparatorInfoDTO.
type SeparatorFullDTO struct {
	ID                string    `json:"id"`
	Type              string    `json:"type"`
	SeparatorID       string    `json:"separatorId"`
	SeparatorURL      string    `json:"separatorUrl"`
	EmojiText         string    `json:"emojiText"`
	EmojiID           string    `json:"emojiId"`
	EmojiEntitiesJSON string    `json:"emojiEntitiesJson"`
	OwnerChannelID    int64     `json:"ownerChannelId"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

type CustomCaptionFullDTO struct {
	CaptionID      string                       `json:"captionId"`
	Code           string                       `json:"code"`
	Caption        string                       `json:"caption"`
	LinkPreview    bool                         `json:"linkPreview"`
	Buttons        []CustomCaptionButtonFullDTO `json:"buttons"`
	OwnerChannelID int64                        `json:"ownerChannelId"`
	CreatedAt      time.Time                    `json:"created_at"`
	UpdatedAt      time.Time                    `json:"updated_at"`
}

type CustomCaptionButtonFullDTO struct {
	ButtonID       string    `json:"buttonId"`
	NameButton     string    `json:"nameButton"`
	ButtonURL      string    `json:"buttonUrl"`
	Style          string    `json:"style,omitempty"`
	PositionX      int       `json:"positionX"`
	PositionY      int       `json:"positionY"`
	OwnerCaptionID string    `json:"ownerCaptionId"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// ServerConfigDTO é o equivalente completo do model ServerConfig
// (GET/PUT /api/admin/config), com a grafia legada "maintence".
type ServerConfigDTO struct {
	ID                      uint      `json:"id"`
	Maintence               bool      `json:"maintence"`
	ForceJoin               bool      `json:"forceJoin"`
	GlobalDefaultCaption    string    `json:"globalDefaultCaption"`
	GlobalNewPackCaption    string    `json:"globalNewPackCaption"`
	FixedPostBuilderEnabled bool      `json:"fixedPostBuilderEnabled"`
	FixedPostBuilderKey     string    `json:"fixedPostBuilderKey"`
	FixedPostBuilderPayload string    `json:"fixedPostBuilderPayload"`
	LogRetentionDays        int       `json:"logRetentionDays"`
	LogsEnabled             bool      `json:"logsEnabled"`
	CreatedAt               time.Time `json:"created_at"`
	UpdatedAt               time.Time `json:"updated_at"`
}

type ChannelEventDTO struct {
	ID                string    `json:"id"`
	ChannelID         int64     `json:"channelId"`
	ChannelTitle      string    `json:"channelTitle"`
	OwnerID           int64     `json:"ownerId"`
	ActorID           int64     `json:"actorId"`
	Source            string    `json:"source"`
	EventType         string    `json:"eventType"`
	Status            string    `json:"status"`
	MessageType       string    `json:"messageType"`
	TelegramMessageID int       `json:"telegramMessageId"`
	SessionID         string    `json:"sessionId"`
	ErrorMessage      string    `json:"errorMessage"`
	Metadata          string    `json:"metadata"`
	CreatedAt         time.Time `json:"created_at"`
}

type ChannelEventListDTO struct {
	Events []ChannelEventDTO `json:"events"`
	Total  int64             `json:"total"`
	Limit  int               `json:"limit"`
	Offset int               `json:"offset"`
}

// ScheduledPostDTO é o equivalente completo do model ScheduledPost.
// Ponteiros sem omitempty viram null, como no model cru.
type ScheduledPostDTO struct {
	ID           string `json:"id"`
	OwnerID      int64  `json:"ownerId"`
	ChannelID    int64  `json:"channelId"`
	ChannelTitle string `json:"channelTitle"`
	PostData     string `json:"postData"`
	// PreviewText é o trecho legível do post (título/corpo/texto
	// do PostData), para a lista de agendamentos não precisar
	// interpretar o payload inteiro.
	PreviewText string `json:"previewText"`
	// MediaName/MediaType vêm do PostData (snapshot da dashboard
	// ou PostBuilder antigo), para o card/preview mostrarem a
	// mídia sem interpretar o payload. Ausentes sem mídia.
	MediaName    string     `json:"mediaName,omitempty"`
	MediaType    string     `json:"mediaType,omitempty"`
	ScheduleType string     `json:"scheduleType"`
	ScheduleTime string     `json:"scheduleTime"`
	ScheduledAt  *time.Time `json:"scheduledAt"`
	ScheduleDays string     `json:"scheduleDays"`
	// Weekday é o dia único do weekly (0=domingo), derivado de
	// ScheduleDays quando ele tem exatamente um dia.
	Weekday       *int       `json:"weekday,omitempty"`
	NextRunAt     time.Time  `json:"nextRunAt"`
	RepeatUntil   *time.Time `json:"repeatUntil"`
	IntervalMin   int        `json:"intervalMin"`
	WindowStart   string     `json:"windowStart"`
	WindowEnd     string     `json:"windowEnd"`
	QueueGroupID  string     `json:"queueGroupId"`
	QueuePosition int        `json:"queuePosition"`
	LoopQueue     bool       `json:"loopQueue"`
	PinMessage    bool       `json:"pinMessage"`
	AutoDeleteMin int        `json:"autoDeleteMin"`
	Status        string     `json:"status"`
	ProcessingAt  *time.Time `json:"processingAt,omitempty"`
	SentAt        *time.Time `json:"sentAt"`
	SentCount     int        `json:"sentCount"`
	LastError     string     `json:"lastError"`
	RetryCount    int        `json:"retryCount"`
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     time.Time  `json:"updatedAt"`
}

type UserCaptionTemplateDTO struct {
	ID        string                         `json:"id"`
	UserID    int64                          `json:"userId"`
	Code      string                         `json:"code"`
	Caption   string                         `json:"caption"`
	Reactions string                         `json:"reactions"`
	Buttons   []UserCaptionTemplateButtonDTO `json:"buttons"`
	CreatedAt time.Time                      `json:"createdAt"`
	UpdatedAt time.Time                      `json:"updatedAt"`
}

type UserCaptionTemplateButtonDTO struct {
	ButtonID        string `json:"buttonId"`
	NameButton      string `json:"nameButton"`
	ButtonURL       string `json:"buttonUrl"`
	Style           string `json:"style,omitempty"`
	PositionX       int    `json:"positionX"`
	PositionY       int    `json:"positionY"`
	OwnerTemplateID string `json:"ownerTemplateId"`
}

type UserPostTemplateDTO struct {
	ID           string    `json:"id"`
	OwnerID      int64     `json:"ownerId"`
	Name         string    `json:"name"`
	TemplateData string    `json:"templateData"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// AuditResultDTO agrupa canais por dono em GET /api/admin/audit/checkbot.
type AuditResultDTO struct {
	UserID    int64            `json:"userId"`
	FirstName string           `json:"firstName"`
	Channels  []ChannelFullDTO `json:"channels"`
}

// AdminOverviewDTO é o data de GET /api/admin/overview (antes gin.H;
// ordem alfabética channels/users preserva os bytes).
type AdminOverviewDTO struct {
	Channels []ChannelFullDTO `json:"channels"`
	Users    []UserFullDTO    `json:"users"`
}

// BulkDeleteResultDTO é o data de POST /api/admin/audit/bulk-delete;
// failedIds só aparece no 207 (omitempty reproduz o gin.H condicional).
type BulkDeleteResultDTO struct {
	DeletedCount int     `json:"deletedCount"`
	FailedIDs    []int64 `json:"failedIds,omitempty"`
}

// NoticeEnqueuedDTO é o data de POST /api/admin/notice (auditoria
// B8): quantos jobs entraram na fila durável e o broadcastId do
// lote (sempre criado, com ou sem exclusão automática; acompanhe
// em GET /api/admin/broadcasts). Duplicate=true quando a
// Idempotency-Key já tinha sido processada (nada foi enfileirado
// de novo; broadcastId é o do lote original).
type NoticeEnqueuedDTO struct {
	Enqueued    int    `json:"enqueued"`
	BroadcastID string `json:"broadcastId,omitempty"`
	Duplicate   bool   `json:"duplicate,omitempty"`
}

// BroadcastBatchDTO é um lote de GET /api/admin/broadcasts.
// discarded soma o descarte no dispatch (blacklist/inalcançável/
// desconhecido) com o descarte na revalidação do envio; pending é
// enqueued menos os desfechos finais. status:
// dispatching|running|finished; finishedAt null até fechar.
type BroadcastBatchDTO struct {
	ID                 string     `json:"id"`
	CreatedAt          time.Time  `json:"createdAt"`
	ActorID            int64      `json:"actorId"`
	Target             string     `json:"target"`
	Total              int        `json:"total"`
	Enqueued           int        `json:"enqueued"`
	Sent               int        `json:"sent"`
	Failed             int        `json:"failed"`
	Unreachable        int        `json:"unreachable"`
	Discarded          int        `json:"discarded"`
	Pending            int        `json:"pending"`
	FinishedAt         *time.Time `json:"finishedAt"`
	Status             string     `json:"status"`
	DeleteAfterMinutes int        `json:"deleteAfterMinutes"`
}

// BroadcastListDTO é o data de GET /api/admin/broadcasts.
type BroadcastListDTO struct {
	Broadcasts []BroadcastBatchDTO `json:"broadcasts"`
}

type LogsDeletedDTO struct {
	Deleted int64  `json:"deleted"`
	Message string `json:"message"`
}

type UserAdminFlagDTO struct {
	IsAdmin bool `json:"isAdmin"`
}

type UserBlacklistFlagDTO struct {
	IsBlacklisted bool `json:"isBlacklisted"`
}

// LoginDataDTO é o data de POST /api/login (antes gin.H). Nome/foto
// vêm do InitData validado e sincronizado neste login (aditivos,
// omitempty: JSON antigo intacto quando vazios).
type LoginDataDTO struct {
	IsBlacklisted bool   `json:"isBlacklisted"`
	Role          string `json:"role"`
	FirstName     string `json:"first_name,omitempty"`
	LastName      string `json:"last_name,omitempty"`
	Username      string `json:"username,omitempty"`
	PhotoURL      string `json:"photo_url,omitempty"`
}

type RowsAffectedDTO struct {
	RowsAffected int64 `json:"rows_affected"`
}

type LayoutTotalDTO struct {
	Total int `json:"total"`
}

type MessageDataDTO struct {
	Message string `json:"message"`
}

// ChannelWithOwnerDTO é o data de GET /api/channel/{channelId} (antes gin.H).
type ChannelWithOwnerDTO struct {
	Channel ChannelDTO `json:"channel"`
	User    UserDTO    `json:"user"`
}

// SeparatorInfoDTO é o data de GET /api/channel/{channelId}/separator
// (antes gin.H; note emojiEntitiesJSON maiúsculo, diferente do cru).
type SeparatorInfoDTO struct {
	EmojiEntitiesJSON string `json:"emojiEntitiesJSON"`
	EmojiID           string `json:"emojiId"`
	EmojiText         string `json:"emojiText"`
	ID                string `json:"id"`
	OwnerChannelID    int64  `json:"ownerChannelId"`
	Type              string `json:"type"`
}

// CaptionTemplateSavedDTO é o data de POST .../caption-templates (antes gin.H).
type CaptionTemplateSavedDTO struct {
	CreatedAt    time.Time `json:"createdAt"`
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	TemplateData string    `json:"templateData"`
}

// CaptionTemplateDetailDTO é o data de GET .../caption-templates/{id}.
type CaptionTemplateDetailDTO struct {
	CreatedAt    time.Time `json:"createdAt"`
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	TemplateData string    `json:"templateData"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// CaptionTemplateListItemDTO é o item de GET .../caption-templates;
// datas já formatadas como string no mapper, como era no controller.
type CaptionTemplateListItemDTO struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	TemplateData string `json:"templateData"`
	CreatedAt    string `json:"createdAt"`
	UpdatedAt    string `json:"updatedAt"`
}

type EmojiHistoryDTO struct {
	IDs []string `json:"ids"`
}

type HealthStatusDTO struct {
	Status string `json:"status"`
}

type ReadinessStatusDTO struct {
	Database string `json:"database"`
	Redis    string `json:"redis"`
	Status   string `json:"status"`
}

type PingDTO struct {
	Ping string `json:"ping"`
}

// MediaErrorDTO é o erro fora do envelope do media-proxy: {"error": ...}.
type MediaErrorDTO struct {
	Error string `json:"error"`
}

// EndpointNotFoundDTO é o 404 de /api/* não mapeado: {"code","message"}.
type EndpointNotFoundDTO struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// DynamicLinksDTO é o eco de PUT .../dynamic-links (mesma forma do request).
type DynamicLinksDTO struct {
	DynamicLinks   bool `json:"dynamicLinks"`
	DLBotButtons   bool `json:"dlBotButtons"`
	DLBotCaptions  bool `json:"dlBotCaptions"`
	DLBotReactions bool `json:"dlBotReactions"`
}

// PostBuilderStateDTO é o data de POST /api/me/post-templates/{id}/load,
// equivalente ao cache.PostBuilderState serializado antes.
type PostBuilderStateDTO struct {
	MediaType         string                 `json:"media_type"`
	MediaFileID       string                 `json:"media_file_id"`
	MenuMessageID     int                    `json:"menu_message_id"`
	PromptMessageID   int                    `json:"prompt_message_id"`
	Title             string                 `json:"title"`
	Body              string                 `json:"body"`
	Footer            string                 `json:"footer"`
	Reactions         string                 `json:"reactions"`
	Buttons           []PostBuilderButtonDTO `json:"buttons"`
	Step              string                 `json:"step"`
	TemplateSessionID string                 `json:"template_session_id,omitempty"`
	AutoDeleteMin     int                    `json:"auto_delete_min,omitempty"`
}

type PostBuilderButtonDTO struct {
	Text          string `json:"text"`
	URL           string `json:"url"`
	Style         string `json:"style,omitempty"`
	CustomEmojiID string `json:"custom_emoji_id,omitempty"`
	Row           *int   `json:"row,omitempty"`
}

// DeadLetterListDTO é o data de GET /api/admin/dead-letters.
type DeadLetterListDTO struct {
	Queue string            `json:"queue"`
	Total int64             `json:"total"`
	Items []json.RawMessage `json:"items"`
}

// DeadLetterReplayDTO é o data de POST /api/admin/dead-letters/replay.
type DeadLetterReplayDTO struct {
	Queue    string `json:"queue"`
	Replayed int    `json:"replayed"`
}

// DeadLetterClearDTO é o data de DELETE /api/admin/dead-letters.
type DeadLetterClearDTO struct {
	Queue   string `json:"queue"`
	Cleared int64  `json:"cleared"`
}

// PublishPostDTO é o data de POST /api/channel/:channelId/post
// (janela do "+" da dashboard): a mensagem criada no canal.
type PublishPostDTO struct {
	ChannelID int64 `json:"channelId"`
	MessageID int   `json:"messageId"`
}

// PublishPostBuilderDTO é o data de
// POST /api/channel/:channelId/post/postbuilder: a sessão salva e
// o código inline pronto para colar em qualquer chat.
type PublishPostBuilderDTO struct {
	SessionID string `json:"sessionId"`
	Code      string `json:"code"`
}

// MonitoringSummaryDTO é o data de GET /api/admin/monitoring/summary.
// Redis fora: deadLetters* vêm null (desconhecido, não zero),
// pendentes contam só o fallback em memória e queuesAvailable=false
// marca o retrato como parcial.
type MonitoringSummaryDTO struct {
	PostsToday              int64  `json:"postsToday"`
	ErrorsToday             int64  `json:"errorsToday"`
	ActiveChannelsToday     int64  `json:"activeChannelsToday"`
	QueuePending            int64  `json:"queuePending"`
	QueueBroadcastPending   int64  `json:"queueBroadcastPending"`
	QueueChannelPostPending int64  `json:"queueChannelPostPending"`
	DeadLettersBroadcast    *int64 `json:"deadLettersBroadcast"`
	DeadLettersChannelPost  *int64 `json:"deadLettersChannelPost"`
	QueuesAvailable         bool   `json:"queuesAvailable"`
}

// AlertConfigDTO é o data de GET/PUT /api/admin/alerts.
type AlertConfigDTO struct {
	EnabledErrosSeguidos      bool   `json:"enabledErrosSeguidos"`
	EnabledBotRemovido        bool   `json:"enabledBotRemovido"`
	EnabledDeadLetter         bool   `json:"enabledDeadLetter"`
	EnabledCanalParado        bool   `json:"enabledCanalParado"`
	EnabledBroadcastFalhas    bool   `json:"enabledBroadcastFalhas"`
	LimiarErros               int    `json:"limiarErros"`
	LimiarBroadcastFalhas     int    `json:"limiarBroadcastFalhas"`
	LimiarBroadcastPercentual int    `json:"limiarBroadcastPercentual"`
	LimiarMinutos             int    `json:"limiarMinutos"`
	SilencioMinutos           int    `json:"silencioMinutos"`
	ResumoDiario              bool   `json:"resumoDiario"`
	ResumoHorario             string `json:"resumoHorario"`
}

// BackupStatusDTO é o data de GET /api/admin/backup/status.
// lastBackupAt null = nunca houve backup essencial pelo painel.
type BackupStatusDTO struct {
	LastBackupAt  *time.Time `json:"lastBackupAt"`
	LastSizeBytes int64      `json:"lastSizeBytes"`
}

// BackupCreatedDTO é o data de POST /api/admin/backup quando o
// pacote sobe para o R2 (url assinada). Sem R2 configurado, o POST
// devolve o arquivo como download (Content-Disposition) em vez de
// JSON — ver OpenAPI.
type BackupCreatedDTO struct {
	SizeBytes int64     `json:"sizeBytes"`
	URL       string    `json:"url,omitempty"`
	Filename  string    `json:"filename"`
	CreatedAt time.Time `json:"createdAt"`
}
