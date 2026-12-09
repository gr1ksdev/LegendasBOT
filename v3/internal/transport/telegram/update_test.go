package telegram

import (
	"testing"

	"github.com/PaulSonOfLars/gotgbot/v2"

	"github.com/leirbagxis/FreddyBot/v3/internal/domains/channelpost"
)

func TestPostFromUpdate(t *testing.T) {
	if _, ok := PostFromUpdate(&gotgbot.Update{}); ok {
		t.Fatal("update sem post de canal não deveria ser aceito")
	}

	u := &gotgbot.Update{ChannelPost: &gotgbot.Message{
		MessageId: 42,
		Chat:      gotgbot.Chat{Id: -100123, Title: "Anime Legends", Username: "animelegends"},
		From:      &gotgbot.User{Id: 123},
		Text:      "olá",
		Entities:  []gotgbot.MessageEntity{{Type: "bold", Offset: 0, Length: 3}},
	}}
	post, ok := PostFromUpdate(u)
	if !ok {
		t.Fatal("esperava post")
	}
	if post.ChatID != -100123 || post.MessageID != 42 || post.SenderID != 123 {
		t.Errorf("post = %+v", post)
	}
	if post.Type != channelpost.MessageTypeText {
		t.Errorf("Type = %q", post.Type)
	}
	if len(post.Entities) != 1 || post.Entities[0].Type != "bold" {
		t.Errorf("Entities = %+v", post.Entities)
	}
}

func TestPostFromMessageMedia(t *testing.T) {
	photo := PostFromMessage(&gotgbot.Message{
		Chat:  gotgbot.Chat{Id: -1},
		Photo: []gotgbot.PhotoSize{{FileId: "small"}, {FileId: "big"}},
	})
	if photo.Type != channelpost.MessageTypePhoto || photo.MediaFileID != "big" {
		t.Errorf("photo = %+v", photo)
	}

	sticker := PostFromMessage(&gotgbot.Message{
		Chat:    gotgbot.Chat{Id: -1},
		Sticker: &gotgbot.Sticker{FileId: "stk"},
	})
	if sticker.Type != channelpost.MessageTypeSticker || sticker.StickerFileID != "stk" {
		t.Errorf("sticker = %+v", sticker)
	}

	video := PostFromMessage(&gotgbot.Message{
		Chat:  gotgbot.Chat{Id: -1},
		Video: &gotgbot.Video{FileId: "vid"},
	})
	if video.Type != channelpost.MessageTypeVideo || video.MediaFileID != "vid" {
		t.Errorf("video = %+v", video)
	}
}
