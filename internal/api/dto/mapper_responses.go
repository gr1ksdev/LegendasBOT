package dto

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
)

// mapSlice preserva nil (JSON null) vs slice vazia (JSON []), como o
// model cru serializava. Não trocar por append em slice nil: mudaria o
// contrato em listas vazias sem preload.
func mapSlice[T, U any](in []T, fn func(*T) U) []U {
	if in == nil {
		return nil
	}
	out := make([]U, len(in))
	for i := range in {
		out[i] = fn(&in[i])
	}
	return out
}

func ToUserFullDTO(u *models.User) UserFullDTO {
	if u == nil {
		return UserFullDTO{}
	}
	return UserFullDTO{
		ID:            u.UserId,
		FirstName:     u.FirstName,
		LastName:      u.LastName,
		PhotoURL:      u.PhotoURL,
		Username:      u.Username,
		IsAdmin:       u.IsAdmin,
		IsBlacklisted: u.IsBlacklisted,
		IsContribute:  u.IsContribute,
		Features:      "{}", // legado: coluna dropada na migração 0005; contrato mantido
		Channels:      mapSlice(u.Channels, ToChannelFullDTO),
		CreatedAt:     u.CreatedAt,
		UpdatedAt:     u.UpdatedAt,
	}
}

func ToUserFullDTOs(users []models.User) []UserFullDTO {
	return mapSlice(users, ToUserFullDTO)
}

func ToChannelFullDTO(c *models.Channel) ChannelFullDTO {
	if c == nil {
		return ChannelFullDTO{}
	}
	dto := ChannelFullDTO{
		ID:                     c.ID,
		Title:                  c.Title,
		NewPackCaption:         c.NewPackCaption,
		NewPackMessageButtons:  c.NewPackMessageButtons,
		NewPackStickerButtons:  c.NewPackStickerButtons,
		NewPackMessagePosition: c.NewPackMessagePosition,
		NewPackReplyToSticker:  c.NewPackReplyToSticker,
		InviteURL:              c.InviteURL,
		OwnerID:                c.OwnerID,
		Buttons:                mapSlice(c.Buttons, ToButtonFullDTO),
		CustomCaptions:         mapSlice(c.CustomCaptions, ToCustomCaptionFullDTO),
		TokenVersion:           c.TokenVersion,
		Reactions:              c.Reactions,
		ReactionPosition:       c.ReactionPosition,
		DynamicLinks:           c.DynamicLinks,
		DLBotButtons:           c.DLBotButtons,
		DLBotCaptions:          c.DLBotCaptions,
		DLBotReactions:         c.DLBotReactions,
		NativeReactionsEnabled: c.NativeReactionsEnabled,
		NativeReactions:        c.NativeReactions,
		NativeReactionMode:     c.NativeReactionMode,
		CreatedAt:              c.CreatedAt,
		UpdatedAt:              c.UpdatedAt,
	}
	if c.Owner != nil {
		owner := ToUserFullDTO(c.Owner)
		dto.Owner = &owner
	}
	if c.DefaultCaption != nil {
		dc := ToDefaultCaptionFullDTO(c.DefaultCaption)
		dto.DefaultCaption = &dc
	}
	if c.Separator != nil {
		sep := ToSeparatorFullDTO(c.Separator)
		dto.Separator = &sep
	}
	return dto
}

func ToChannelFullDTOs(channels []models.Channel) []ChannelFullDTO {
	return mapSlice(channels, ToChannelFullDTO)
}

func ToDefaultCaptionFullDTO(dc *models.DefaultCaption) DefaultCaptionFullDTO {
	if dc == nil {
		return DefaultCaptionFullDTO{}
	}
	dto := DefaultCaptionFullDTO{
		CaptionID:      dc.CaptionID,
		Caption:        dc.Caption,
		Entities:       dc.Entities,
		UseEntities:    dc.UseEntities,
		OwnerChannelID: dc.OwnerChannelID,
		CreatedAt:      dc.CreatedAt,
		UpdatedAt:      dc.UpdatedAt,
	}
	if dc.MessagePermission != nil {
		mp := ToMessagePermissionFullDTO(dc.MessagePermission)
		dto.MessagePermission = &mp
	}
	if dc.ButtonsPermission != nil {
		bp := ToButtonsPermissionFullDTO(dc.ButtonsPermission)
		dto.ButtonsPermission = &bp
	}
	return dto
}

func ToMessagePermissionFullDTO(mp *models.MessagePermission) MessagePermissionFullDTO {
	if mp == nil {
		return MessagePermissionFullDTO{}
	}
	return MessagePermissionFullDTO{
		MessagePermissionID: mp.MessagePermissionID,
		LinkPreview:         mp.LinkPreview,
		Message:             mp.Message,
		Audio:               mp.Audio,
		Video:               mp.Video,
		Photo:               mp.Photo,
		Document:            mp.Document,
		Sticker:             mp.Sticker,
		GIF:                 mp.GIF,
		Reactions:           mp.Reactions,
		OwnerCaptionID:      mp.OwnerCaptionID,
		CreatedAt:           mp.CreatedAt,
		UpdatedAt:           mp.UpdatedAt,
	}
}

func ToButtonsPermissionFullDTO(bp *models.ButtonsPermission) ButtonsPermissionFullDTO {
	if bp == nil {
		return ButtonsPermissionFullDTO{}
	}
	return ButtonsPermissionFullDTO{
		ButtonsPermissionID: bp.ButtonsPermissionID,
		Message:             bp.Message,
		Audio:               bp.Audio,
		Video:               bp.Video,
		Photo:               bp.Photo,
		Document:            bp.Document,
		Sticker:             bp.Sticker,
		GIF:                 bp.GIF,
		OwnerCaptionID:      bp.OwnerCaptionID,
		CreatedAt:           bp.CreatedAt,
		UpdatedAt:           bp.UpdatedAt,
	}
}

func ToButtonFullDTO(b *models.Button) ButtonFullDTO {
	if b == nil {
		return ButtonFullDTO{}
	}
	return ButtonFullDTO{
		ButtonID:       b.ButtonID,
		NameButton:     b.NameButton,
		ButtonURL:      b.ButtonURL,
		Style:          b.Style,
		PositionX:      b.PositionX,
		PositionY:      b.PositionY,
		OwnerChannelID: b.OwnerChannelID,
		CreatedAt:      b.CreatedAt,
		UpdatedAt:      b.UpdatedAt,
	}
}

func ToSeparatorFullDTO(s *models.Separator) SeparatorFullDTO {
	if s == nil {
		return SeparatorFullDTO{}
	}
	return SeparatorFullDTO{
		ID:                s.ID,
		Type:              s.Type,
		SeparatorID:       s.SeparatorID,
		SeparatorURL:      s.SeparatorURL,
		EmojiText:         s.EmojiText,
		EmojiID:           s.EmojiID,
		EmojiEntitiesJSON: s.EmojiEntitiesJSON,
		OwnerChannelID:    s.OwnerChannelID,
		CreatedAt:         s.CreatedAt,
		UpdatedAt:         s.UpdatedAt,
	}
}

// ToSeparatorInfoDTO monta o DTO do GET separator (antes gin.H no controller).
func ToSeparatorInfoDTO(s *models.Separator) SeparatorInfoDTO {
	if s == nil {
		return SeparatorInfoDTO{}
	}
	return SeparatorInfoDTO{
		EmojiEntitiesJSON: s.EmojiEntitiesJSON,
		EmojiID:           s.EmojiID,
		EmojiText:         s.EmojiText,
		ID:                s.ID,
		OwnerChannelID:    s.OwnerChannelID,
		Type:              s.Type,
	}
}

func ToCustomCaptionFullDTO(cc *models.CustomCaption) CustomCaptionFullDTO {
	if cc == nil {
		return CustomCaptionFullDTO{}
	}
	return CustomCaptionFullDTO{
		CaptionID:      cc.CaptionID,
		Code:           cc.Code,
		Caption:        cc.Caption,
		LinkPreview:    cc.LinkPreview,
		Buttons:        mapSlice(cc.Buttons, ToCustomCaptionButtonFullDTO),
		OwnerChannelID: cc.OwnerChannelID,
		CreatedAt:      cc.CreatedAt,
		UpdatedAt:      cc.UpdatedAt,
	}
}

func ToCustomCaptionButtonFullDTO(b *models.CustomCaptionButton) CustomCaptionButtonFullDTO {
	if b == nil {
		return CustomCaptionButtonFullDTO{}
	}
	return CustomCaptionButtonFullDTO{
		ButtonID:       b.ButtonID,
		NameButton:     b.NameButton,
		ButtonURL:      b.ButtonURL,
		Style:          b.Style,
		PositionX:      b.PositionX,
		PositionY:      b.PositionY,
		OwnerCaptionID: b.OwnerCaptionID,
		CreatedAt:      b.CreatedAt,
		UpdatedAt:      b.UpdatedAt,
	}
}

func ToServerConfigDTO(c *models.ServerConfig) ServerConfigDTO {
	if c == nil {
		return ServerConfigDTO{}
	}
	return ServerConfigDTO{
		ID:                      c.ID,
		Maintence:               c.Maintence,
		ForceJoin:               c.ForceJoin,
		GlobalDefaultCaption:    c.GlobalDefaultCaption,
		GlobalNewPackCaption:    c.GlobalNewPackCaption,
		FixedPostBuilderEnabled: c.FixedPostBuilderEnabled,
		FixedPostBuilderKey:     c.FixedPostBuilderKey,
		FixedPostBuilderPayload: c.FixedPostBuilderPayload,
		LogRetentionDays:        c.LogRetentionDays,
		LogsEnabled:             c.LogsEnabled,
		CreatedAt:               c.CreatedAt,
		UpdatedAt:               c.UpdatedAt,
	}
}

func ToChannelEventDTO(e *models.ChannelEvent) ChannelEventDTO {
	if e == nil {
		return ChannelEventDTO{}
	}
	return ChannelEventDTO{
		ID:                e.ID,
		ChannelID:         e.ChannelID,
		ChannelTitle:      e.ChannelTitle,
		OwnerID:           e.OwnerID,
		ActorID:           e.ActorID,
		Source:            e.Source,
		EventType:         e.EventType,
		Status:            e.Status,
		MessageType:       e.MessageType,
		TelegramMessageID: e.TelegramMessageID,
		SessionID:         e.SessionID,
		ErrorMessage:      e.ErrorMessage,
		Metadata:          e.Metadata,
		CreatedAt:         e.CreatedAt,
	}
}

func ToChannelEventListDTO(events []models.ChannelEvent, total int64, limit, offset int) ChannelEventListDTO {
	return ChannelEventListDTO{
		Events: mapSlice(events, ToChannelEventDTO),
		Total:  total,
		Limit:  limit,
		Offset: offset,
	}
}

func ToScheduledPostDTO(p *models.ScheduledPost) ScheduledPostDTO {
	if p == nil {
		return ScheduledPostDTO{}
	}
	mediaName, mediaType := scheduledPostMedia(p.PostData)
	return ScheduledPostDTO{
		ID:            p.ID,
		OwnerID:       p.OwnerID,
		ChannelID:     p.ChannelID,
		ChannelTitle:  p.ChannelTitle,
		PostData:      p.PostData,
		PreviewText:   scheduledPostPreviewText(p.PostData),
		MediaName:     mediaName,
		MediaType:     mediaType,
		ScheduleType:  p.ScheduleType,
		ScheduleTime:  p.ScheduleTime,
		ScheduledAt:   p.ScheduledAt,
		ScheduleDays:  p.ScheduleDays,
		Weekday:       scheduledPostWeekday(p.ScheduleDays),
		NextRunAt:     p.NextRunAt,
		RepeatUntil:   p.RepeatUntil,
		IntervalMin:   p.IntervalMin,
		WindowStart:   p.WindowStart,
		WindowEnd:     p.WindowEnd,
		QueueGroupID:  p.QueueGroupID,
		QueuePosition: p.QueuePosition,
		LoopQueue:     p.LoopQueue,
		PinMessage:    p.PinMessage,
		AutoDeleteMin: p.AutoDeleteMin,
		Status:        p.Status,
		ProcessingAt:  p.ProcessingAt,
		SentAt:        p.SentAt,
		SentCount:     p.SentCount,
		LastError:     p.LastError,
		RetryCount:    p.RetryCount,
		CreatedAt:     p.CreatedAt,
		UpdatedAt:     p.UpdatedAt,
	}
}

func ToScheduledPostDTOs(posts []models.ScheduledPost) []ScheduledPostDTO {
	return mapSlice(posts, ToScheduledPostDTO)
}

func ToUserCaptionTemplateDTO(t *models.UserCaptionTemplate) UserCaptionTemplateDTO {
	if t == nil {
		return UserCaptionTemplateDTO{}
	}
	return UserCaptionTemplateDTO{
		ID:        t.ID,
		UserID:    t.UserID,
		Code:      t.Code,
		Caption:   t.Caption,
		Reactions: t.Reactions,
		Buttons:   mapSlice(t.Buttons, ToUserCaptionTemplateButtonDTO),
		CreatedAt: t.CreatedAt,
		UpdatedAt: t.UpdatedAt,
	}
}

func ToUserCaptionTemplateDTOs(templates []models.UserCaptionTemplate) []UserCaptionTemplateDTO {
	return mapSlice(templates, ToUserCaptionTemplateDTO)
}

func ToUserCaptionTemplateButtonDTO(b *models.UserCaptionTemplateButton) UserCaptionTemplateButtonDTO {
	if b == nil {
		return UserCaptionTemplateButtonDTO{}
	}
	return UserCaptionTemplateButtonDTO{
		ButtonID:        b.ButtonID,
		NameButton:      b.NameButton,
		ButtonURL:       b.ButtonURL,
		Style:           b.Style,
		PositionX:       b.PositionX,
		PositionY:       b.PositionY,
		OwnerTemplateID: b.OwnerTemplateID,
	}
}

func ToUserPostTemplateDTO(t *models.UserPostTemplate) UserPostTemplateDTO {
	if t == nil {
		return UserPostTemplateDTO{}
	}
	return UserPostTemplateDTO{
		ID:           t.ID,
		OwnerID:      t.OwnerID,
		Name:         t.Name,
		TemplateData: t.TemplateData,
		CreatedAt:    t.CreatedAt,
		UpdatedAt:    t.UpdatedAt,
	}
}

func ToUserPostTemplateDTOs(templates []models.UserPostTemplate) []UserPostTemplateDTO {
	return mapSlice(templates, ToUserPostTemplateDTO)
}

// ToCaptionTemplateSavedDTO/Detail/ListItem mapeiam o UserPostTemplate que
// os endpoints de caption-templates devolvem (antes gin.H/struct local).
func ToCaptionTemplateSavedDTO(t *models.UserPostTemplate) CaptionTemplateSavedDTO {
	if t == nil {
		return CaptionTemplateSavedDTO{}
	}
	return CaptionTemplateSavedDTO{
		CreatedAt:    t.CreatedAt,
		ID:           t.ID,
		Name:         t.Name,
		TemplateData: t.TemplateData,
	}
}

func ToCaptionTemplateDetailDTO(t *models.UserPostTemplate) CaptionTemplateDetailDTO {
	if t == nil {
		return CaptionTemplateDetailDTO{}
	}
	return CaptionTemplateDetailDTO{
		CreatedAt:    t.CreatedAt,
		ID:           t.ID,
		Name:         t.Name,
		TemplateData: t.TemplateData,
		UpdatedAt:    t.UpdatedAt,
	}
}

func ToCaptionTemplateListItemDTO(t *models.UserPostTemplate) CaptionTemplateListItemDTO {
	if t == nil {
		return CaptionTemplateListItemDTO{}
	}
	return CaptionTemplateListItemDTO{
		ID:           t.ID,
		Name:         t.Name,
		TemplateData: t.TemplateData,
		CreatedAt:    t.CreatedAt.Format("2006-01-02T15:04:05Z"),
		UpdatedAt:    t.UpdatedAt.Format("2006-01-02T15:04:05Z"),
	}
}

func ToCaptionTemplateListItemDTOs(templates []models.UserPostTemplate) []CaptionTemplateListItemDTO {
	return mapSlice(templates, ToCaptionTemplateListItemDTO)
}

func ToPostBuilderStateDTO(s cache.PostBuilderState) PostBuilderStateDTO {
	return PostBuilderStateDTO{
		MediaType:         s.MediaType,
		MediaFileID:       s.MediaFileID,
		MenuMessageID:     s.MenuMessageID,
		PromptMessageID:   s.PromptMessageID,
		Title:             s.Title,
		Body:              s.Body,
		Footer:            s.Footer,
		Reactions:         s.Reactions,
		Buttons:           mapSlice(s.Buttons, ToPostBuilderButtonDTO),
		Step:              s.Step,
		TemplateSessionID: s.TemplateSessionID,
		AutoDeleteMin:     s.AutoDeleteMin,
	}
}

func ToPostBuilderButtonDTO(b *cache.PostBuilderButton) PostBuilderButtonDTO {
	if b == nil {
		return PostBuilderButtonDTO{}
	}
	return PostBuilderButtonDTO{
		Text:          b.Text,
		URL:           b.URL,
		Style:         b.Style,
		CustomEmojiID: b.CustomEmojiID,
		Row:           b.Row,
	}
}

// scheduledPostPreviewText extrai um trecho legível do PostData
// (snapshot da dashboard: text; PostBuilder antigo: title/body/
// footer) sem expor o payload inteiro. Máximo de 140 runes.
func scheduledPostPreviewText(postData string) string {
	var raw struct {
		Text   string `json:"text"`
		Title  string `json:"title"`
		Body   string `json:"body"`
		Footer string `json:"footer"`
	}
	if err := json.Unmarshal([]byte(postData), &raw); err != nil {
		return ""
	}
	parts := make([]string, 0, 3)
	for _, part := range []string{raw.Text, raw.Title, raw.Body, raw.Footer} {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	preview := strings.Join(parts, "\n")
	if utf8.RuneCountInString(preview) > 140 {
		preview = string([]rune(preview)[:140]) + "…"
	}
	return preview
}

// scheduledPostMedia extrai nome/tipo da mídia do PostData:
// snapshot da dashboard (mediaName/mediaType) ou PostBuilder
// antigo (media_type, sem nome — o file_id não guarda o arquivo).
// Sem mídia (ou JSON inválido), ambos vazios.
func scheduledPostMedia(postData string) (name, mediaType string) {
	var raw struct {
		MediaName    string `json:"mediaName"`
		MediaType    string `json:"mediaType"`
		LegacyName   string `json:"media_name"`
		LegacyType   string `json:"media_type"`
		MediaFileID  string `json:"mediaFileId"`
		LegacyFileID string `json:"media_file_id"`
	}
	if err := json.Unmarshal([]byte(postData), &raw); err != nil {
		return "", ""
	}
	name = strings.TrimSpace(raw.MediaName)
	if name == "" {
		name = strings.TrimSpace(raw.LegacyName)
	}
	mediaType = strings.TrimSpace(raw.MediaType)
	if mediaType == "" {
		mediaType = strings.TrimSpace(raw.LegacyType)
	}
	if mediaType == "" && name == "" &&
		raw.MediaFileID == "" && raw.LegacyFileID == "" {
		return "", ""
	}
	return name, mediaType
}

func scheduledPostWeekday(scheduleDays string) *int {
	var days []int
	if err := json.Unmarshal([]byte(scheduleDays), &days); err != nil || len(days) != 1 {
		return nil
	}
	return &days[0]
}
