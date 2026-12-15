package dto

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
)

// Testes golden da Frente C: o JSON dos DTOs é byte-idêntico ao que os
// endpoints devolviam com model cru / gin.H antes da migração (literais
// capturados da serialização anterior, incluindo maintence, TokenVersion,
// snake_case legado, null em slice sem preload e omitempty).
// Se um destes falhar, o contrato com o dashboard mudou: não ajuste o
// literal sem versionar a API.

var goldenTime = time.Date(2026, 12, 14, 10, 30, 0, 0, time.UTC)

func goldenBoolPtr(b bool) *bool       { return &b }
func goldenStringPtr(s string) *string { return &s }

func goldenChannel() models.Channel {
	return models.Channel{
		ID: -100123, Title: "Canal", NewPackCaption: "pack",
		NewPackMessageButtons: goldenBoolPtr(true), NewPackStickerButtons: goldenBoolPtr(false),
		NewPackMessagePosition: goldenStringPtr("below"), NewPackReplyToSticker: goldenBoolPtr(true),
		InviteURL: "https://t.me/+x", OwnerID: 42,
		DefaultCaption: &models.DefaultCaption{
			CaptionID: "cap1", Caption: "legenda", Entities: "[]", UseEntities: true,
			MessagePermission: &models.MessagePermission{
				MessagePermissionID: "mp1", LinkPreview: true, Message: true, Audio: false,
				Video: true, Photo: true, Document: false, Sticker: true, GIF: false,
				Reactions: true, OwnerCaptionID: "cap1", CreatedAt: goldenTime, UpdatedAt: goldenTime,
			},
			ButtonsPermission: &models.ButtonsPermission{
				ButtonsPermissionID: "bp1", Message: true, Audio: true, Video: false,
				Photo: true, Document: true, Sticker: false, GIF: true,
				OwnerCaptionID: "cap1", CreatedAt: goldenTime, UpdatedAt: goldenTime,
			},
			OwnerChannelID: -100123, CreatedAt: goldenTime, UpdatedAt: goldenTime,
		},
		Buttons: []models.Button{
			{ButtonID: "b1", NameButton: "Site", ButtonURL: "https://x", Style: "primary", PositionX: 0, PositionY: 1, OwnerChannelID: -100123, CreatedAt: goldenTime, UpdatedAt: goldenTime},
			{ButtonID: "b2", NameButton: "Sem estilo", ButtonURL: "https://y", PositionX: 1, PositionY: 1, OwnerChannelID: -100123, CreatedAt: goldenTime, UpdatedAt: goldenTime},
		},
		Separator: &models.Separator{
			ID: "sep1", Type: "custom_emoji", SeparatorID: "fid", SeparatorURL: "path",
			EmojiText: "✨", EmojiID: "123", EmojiEntitiesJSON: "[]",
			OwnerChannelID: -100123, CreatedAt: goldenTime, UpdatedAt: goldenTime,
		},
		CustomCaptions: []models.CustomCaption{
			{
				CaptionID: "cc1", Code: "#promo", Caption: "promo", LinkPreview: true,
				Buttons: []models.CustomCaptionButton{
					{ButtonID: "cb1", NameButton: "Comprar", ButtonURL: "https://z", PositionX: 0, PositionY: 0, OwnerCaptionID: "cc1", CreatedAt: goldenTime, UpdatedAt: goldenTime},
				},
				OwnerChannelID: -100123, CreatedAt: goldenTime, UpdatedAt: goldenTime,
			},
		},
		TokenVersion: 3, Reactions: "🔥", ReactionPosition: 2,
		DynamicLinks: true, DLBotButtons: true, DLBotCaptions: false, DLBotReactions: true,
		NativeReactionsEnabled: true, NativeReactions: "❤️", NativeReactionMode: "fixed",
		CreatedAt: goldenTime, UpdatedAt: goldenTime,
	}
}

func assertGoldenJSON(t *testing.T, name string, value any, want string) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("%s: marshal: %v", name, err)
	}
	if string(data) != want {
		t.Errorf("%s: JSON mudou\n got: %s\nwant: %s", name, data, want)
	}
}

func TestMapperGoldenJSON(t *testing.T) {
	ch := goldenChannel()
	user := models.User{
		UserId: 42, FirstName: "Ana", Username: "@ana", IsAdmin: true,
		IsContribute: true,
		Channels:     []models.Channel{ch},
		CreatedAt:    goldenTime, UpdatedAt: goldenTime,
	}
	assertGoldenJSON(t, "UserFullDTO", ToUserFullDTO(&user), goldenUserFull)

	emptyCh := models.Channel{ID: -1, OwnerID: 42, CreatedAt: goldenTime, UpdatedAt: goldenTime}
	assertGoldenJSON(t, "ChannelFullDTO vazio (nulls)", ToChannelFullDTO(&emptyCh), goldenChannelEmpty)

	cfg := models.ServerConfig{
		ID: 1, Maintence: true, GlobalDefaultCaption: "gdc",
		GlobalNewPackCaption: "gnp", FixedPostBuilderEnabled: true,
		FixedPostBuilderKey: "legendasbot", FixedPostBuilderPayload: "{}",
		LogRetentionDays: 30, LogsEnabled: true, CreatedAt: goldenTime, UpdatedAt: goldenTime,
	}
	assertGoldenJSON(t, "ServerConfigDTO", ToServerConfigDTO(&cfg), goldenServerConfig)

	ev := models.ChannelEvent{
		ID: "ev1", ChannelID: -100123, ChannelTitle: "Canal", OwnerID: 42, ActorID: 42,
		Source: "channel_post", EventType: "caption_applied", Status: "success",
		MessageType: "photo", TelegramMessageID: 99, SessionID: "s1",
		Metadata: "{}", CreatedAt: goldenTime,
	}
	assertGoldenJSON(t, "ChannelEventListDTO",
		ToChannelEventListDTO([]models.ChannelEvent{ev}, 1, 50, 0), goldenChannelEventList)

	schedAt := goldenTime.Add(time.Hour)
	sp := models.ScheduledPost{
		ID: "sch1", OwnerID: 42, ChannelID: -100123, ChannelTitle: "Canal",
		PostData: "{}", ScheduleType: "once", ScheduleTime: "10:30",
		ScheduledAt: &schedAt, ScheduleDays: "[1,3]", NextRunAt: schedAt,
		IntervalMin: 60, WindowStart: "08:00", WindowEnd: "22:00",
		QueueGroupID: "q1", QueuePosition: 2, LoopQueue: true, PinMessage: true,
		AutoDeleteMin: 15, Status: "pending", RetryCount: 1,
		CreatedAt: goldenTime, UpdatedAt: goldenTime,
	}
	assertGoldenJSON(t, "ScheduledPostDTO", ToScheduledPostDTO(&sp), goldenScheduledPost)

	uct := models.UserCaptionTemplate{
		ID: "uct1", UserID: 42, Code: "#oi", Caption: "oi", Reactions: "🔥",
		Buttons: []models.UserCaptionTemplateButton{
			{ButtonID: "tb1", NameButton: "B", ButtonURL: "https://b", Style: "danger", OwnerTemplateID: "uct1"},
		},
		CreatedAt: goldenTime, UpdatedAt: goldenTime,
	}
	assertGoldenJSON(t, "UserCaptionTemplateDTO", ToUserCaptionTemplateDTO(&uct), goldenUserCaptionTemplate)

	uctEmpty := models.UserCaptionTemplate{ID: "uct2", UserID: 42, Code: "#x", CreatedAt: goldenTime, UpdatedAt: goldenTime}
	assertGoldenJSON(t, "UserCaptionTemplateDTO sem botões (null)",
		ToUserCaptionTemplateDTO(&uctEmpty), goldenUserCaptionTemplateEmpty)

	upt := models.UserPostTemplate{
		ID: "upt1", OwnerID: 42, Name: "rascunho", TemplateData: "{}",
		CreatedAt: goldenTime, UpdatedAt: goldenTime,
	}
	assertGoldenJSON(t, "UserPostTemplateDTO", ToUserPostTemplateDTO(&upt), goldenUserPostTemplate)
	assertGoldenJSON(t, "CaptionTemplateSavedDTO", ToCaptionTemplateSavedDTO(&upt), goldenCaptionTemplateSaved)
	assertGoldenJSON(t, "CaptionTemplateDetailDTO", ToCaptionTemplateDetailDTO(&upt), goldenCaptionTemplateDetail)

	assertGoldenJSON(t, "LoginDataDTO", LoginDataDTO{IsBlacklisted: true, Role: "admin"}, goldenLogin)
	assertGoldenJSON(t, "BulkDeleteResultDTO 207",
		BulkDeleteResultDTO{DeletedCount: 2, FailedIDs: []int64{-1, -2}}, goldenBulkDelete207)
	assertGoldenJSON(t, "BulkDeleteResultDTO 200",
		BulkDeleteResultDTO{DeletedCount: 2}, goldenBulkDelete200)
	assertGoldenJSON(t, "LogsDeletedDTO",
		LogsDeletedDTO{Deleted: 5, Message: "Todos os logs foram excluídos com sucesso"}, goldenLogsDeleted)
	assertGoldenJSON(t, "SeparatorInfoDTO", ToSeparatorInfoDTO(ch.Separator), goldenSeparatorInfo)
	assertGoldenJSON(t, "ReadinessStatusDTO",
		ReadinessStatusDTO{Database: "down", Redis: "up", Status: "unavailable"}, goldenReadiness)

	state := cache.PostBuilderState{
		MediaType: "photo", MediaFileID: "fid", MenuMessageID: 1, PromptMessageID: 2,
		Title: "t", Body: "b", Footer: "f", Reactions: "🔥",
		Buttons: []cache.PostBuilderButton{{Text: "B", URL: "https://b", CustomEmojiID: "9"}},
		Step:    "menu",
	}
	assertGoldenJSON(t, "PostBuilderStateDTO", ToPostBuilderStateDTO(state), goldenPostBuilderState)
}

const goldenUserFull = `{"id":42,"first_name":"Ana","username":"@ana","is_admin":true,"is_blacklisted":false,"isContribute":true,"features":"{}","channels":[{"id":-100123,"title":"Canal","newPackCaption":"pack","newPackMessageButtons":true,"newPackStickerButtons":false,"newPackMessagePosition":"below","newPackReplyToSticker":true,"inviteUrl":"https://t.me/+x","ownerId":42,"defaultCaption":{"captionId":"cap1","caption":"legenda","entities":"[]","useEntities":true,"messagePermission":{"messagePermissionId":"mp1","linkPreview":true,"message":true,"audio":false,"video":true,"photo":true,"document":false,"sticker":true,"gif":false,"reactions":true,"ownerCaptionId":"cap1","created_at":"2026-12-14T10:30:00Z","updated_at":"2026-12-14T10:30:00Z"},"buttonsPermission":{"buttonsPermissionId":"bp1","message":true,"audio":true,"video":false,"photo":true,"document":true,"sticker":false,"gif":true,"ownerCaptionId":"cap1","created_at":"2026-12-14T10:30:00Z","updated_at":"2026-12-14T10:30:00Z"},"ownerChannelId":-100123,"created_at":"2026-12-14T10:30:00Z","updated_at":"2026-12-14T10:30:00Z"},"buttons":[{"buttonId":"b1","nameButton":"Site","buttonUrl":"https://x","style":"primary","positionX":0,"positionY":1,"ownerChannelId":-100123,"created_at":"2026-12-14T10:30:00Z","updated_at":"2026-12-14T10:30:00Z"},{"buttonId":"b2","nameButton":"Sem estilo","buttonUrl":"https://y","positionX":1,"positionY":1,"ownerChannelId":-100123,"created_at":"2026-12-14T10:30:00Z","updated_at":"2026-12-14T10:30:00Z"}],"separator":{"id":"sep1","type":"custom_emoji","separatorId":"fid","separatorUrl":"path","emojiText":"✨","emojiId":"123","emojiEntitiesJson":"[]","ownerChannelId":-100123,"created_at":"2026-12-14T10:30:00Z","updated_at":"2026-12-14T10:30:00Z"},"customCaptions":[{"captionId":"cc1","code":"#promo","caption":"promo","linkPreview":true,"buttons":[{"buttonId":"cb1","nameButton":"Comprar","buttonUrl":"https://z","positionX":0,"positionY":0,"ownerCaptionId":"cc1","created_at":"2026-12-14T10:30:00Z","updated_at":"2026-12-14T10:30:00Z"}],"ownerChannelId":-100123,"created_at":"2026-12-14T10:30:00Z","updated_at":"2026-12-14T10:30:00Z"}],"TokenVersion":3,"reactions":"🔥","reactionPosition":2,"dynamicLinks":true,"dlBotButtons":true,"dlBotCaptions":false,"dlBotReactions":true,"nativeReactionsEnabled":true,"nativeReactions":"❤️","nativeReactionMode":"fixed","created_at":"2026-12-14T10:30:00Z","updated_at":"2026-12-14T10:30:00Z"}],"created_at":"2026-12-14T10:30:00Z","updated_at":"2026-12-14T10:30:00Z"}`
const goldenChannelEmpty = `{"id":-1,"title":"","newPackCaption":"","newPackMessageButtons":null,"newPackStickerButtons":null,"newPackMessagePosition":null,"newPackReplyToSticker":null,"inviteUrl":"","ownerId":42,"buttons":null,"customCaptions":null,"TokenVersion":0,"reactions":"","reactionPosition":0,"dynamicLinks":false,"dlBotButtons":false,"dlBotCaptions":false,"dlBotReactions":false,"nativeReactionsEnabled":false,"nativeReactions":"","nativeReactionMode":"","created_at":"2026-12-14T10:30:00Z","updated_at":"2026-12-14T10:30:00Z"}`
const goldenServerConfig = `{"id":1,"maintence":true,"forceJoin":false,"globalDefaultCaption":"gdc","globalNewPackCaption":"gnp","fixedPostBuilderEnabled":true,"fixedPostBuilderKey":"legendasbot","fixedPostBuilderPayload":"{}","logRetentionDays":30,"logsEnabled":true,"created_at":"2026-12-14T10:30:00Z","updated_at":"2026-12-14T10:30:00Z"}`
const goldenChannelEventList = `{"events":[{"id":"ev1","channelId":-100123,"channelTitle":"Canal","ownerId":42,"actorId":42,"source":"channel_post","eventType":"caption_applied","status":"success","messageType":"photo","telegramMessageId":99,"sessionId":"s1","errorMessage":"","metadata":"{}","created_at":"2026-12-14T10:30:00Z"}],"total":1,"limit":50,"offset":0}`
const goldenScheduledPost = `{"id":"sch1","ownerId":42,"channelId":-100123,"channelTitle":"Canal","postData":"{}","previewText":"","scheduleType":"once","scheduleTime":"10:30","scheduledAt":"2026-12-14T11:30:00Z","scheduleDays":"[1,3]","nextRunAt":"2026-12-14T11:30:00Z","repeatUntil":null,"intervalMin":60,"windowStart":"08:00","windowEnd":"22:00","queueGroupId":"q1","queuePosition":2,"loopQueue":true,"pinMessage":true,"autoDeleteMin":15,"status":"pending","sentAt":null,"sentCount":0,"lastError":"","retryCount":1,"createdAt":"2026-12-14T10:30:00Z","updatedAt":"2026-12-14T10:30:00Z"}`
const goldenUserCaptionTemplate = `{"id":"uct1","userId":42,"code":"#oi","caption":"oi","reactions":"🔥","buttons":[{"buttonId":"tb1","nameButton":"B","buttonUrl":"https://b","style":"danger","positionX":0,"positionY":0,"ownerTemplateId":"uct1"}],"createdAt":"2026-12-14T10:30:00Z","updatedAt":"2026-12-14T10:30:00Z"}`
const goldenUserCaptionTemplateEmpty = `{"id":"uct2","userId":42,"code":"#x","caption":"","reactions":"","buttons":null,"createdAt":"2026-12-14T10:30:00Z","updatedAt":"2026-12-14T10:30:00Z"}`
const goldenUserPostTemplate = `{"id":"upt1","ownerId":42,"name":"rascunho","templateData":"{}","createdAt":"2026-12-14T10:30:00Z","updatedAt":"2026-12-14T10:30:00Z"}`
const goldenLogin = `{"isBlacklisted":true,"role":"admin"}`
const goldenBulkDelete207 = `{"deletedCount":2,"failedIds":[-1,-2]}`
const goldenBulkDelete200 = `{"deletedCount":2}`
const goldenLogsDeleted = `{"deleted":5,"message":"Todos os logs foram excluídos com sucesso"}`
const goldenSeparatorInfo = `{"emojiEntitiesJSON":"[]","emojiId":"123","emojiText":"✨","id":"sep1","ownerChannelId":-100123,"type":"custom_emoji"}`
const goldenCaptionTemplateSaved = `{"createdAt":"2026-12-14T10:30:00Z","id":"upt1","name":"rascunho","templateData":"{}"}`
const goldenCaptionTemplateDetail = `{"createdAt":"2026-12-14T10:30:00Z","id":"upt1","name":"rascunho","templateData":"{}","updatedAt":"2026-12-14T10:30:00Z"}`
const goldenPostBuilderState = `{"media_type":"photo","media_file_id":"fid","menu_message_id":1,"prompt_message_id":2,"title":"t","body":"b","footer":"f","reactions":"🔥","buttons":[{"text":"B","url":"https://b","custom_emoji_id":"9"}],"step":"menu"}`
const goldenReadiness = `{"database":"down","redis":"up","status":"unavailable"}`
