package telegram

import (
	"github.com/PaulSonOfLars/gotgbot/v2"

	"github.com/leirbagxis/FreddyBot/v3/internal/domains/channelpost"
)

// PostFromUpdate converte um update de post de canal para o domínio.
func PostFromUpdate(u *gotgbot.Update) (*channelpost.Post, bool) {
	if u == nil || u.ChannelPost == nil {
		return nil, false
	}
	return PostFromMessage(u.ChannelPost), true
}

// PostFromMessage normaliza uma mensagem de canal nos tipos do domínio.
func PostFromMessage(msg *gotgbot.Message) *channelpost.Post {
	post := &channelpost.Post{
		ChatID:          msg.Chat.Id,
		ChatTitle:       msg.Chat.Title,
		ChatUsername:    msg.Chat.Username,
		MessageID:       int(msg.MessageId),
		MediaGroupID:    msg.MediaGroupId,
		Text:            msg.Text,
		Entities:        entitiesFromGotgbot(msg.Entities),
		Caption:         msg.Caption,
		CaptionEntities: entitiesFromGotgbot(msg.CaptionEntities),
	}
	if msg.From != nil {
		post.SenderID = msg.From.Id
	}
	if msg.ViaBot != nil {
		post.ViaBotID = msg.ViaBot.Id
	}

	switch {
	case msg.Text != "":
		post.Type = channelpost.MessageTypeText
	case len(msg.Photo) > 0:
		post.Type = channelpost.MessageTypePhoto
		post.MediaFileID = msg.Photo[len(msg.Photo)-1].FileId
	case msg.Video != nil:
		post.Type = channelpost.MessageTypeVideo
		post.MediaFileID = msg.Video.FileId
	case msg.Animation != nil:
		post.Type = channelpost.MessageTypeAnimation
		post.MediaFileID = msg.Animation.FileId
	case msg.Audio != nil:
		post.Type = channelpost.MessageTypeAudio
		post.MediaFileID = msg.Audio.FileId
	case msg.Document != nil:
		post.Type = channelpost.MessageTypeDocument
		post.MediaFileID = msg.Document.FileId
	case msg.Sticker != nil:
		post.Type = channelpost.MessageTypeSticker
		post.StickerFileID = msg.Sticker.FileId
		post.StickerSetName = msg.Sticker.SetName
	}
	return post
}

// entitiesFromGotgbot converte as entities da lib para o domínio.
func entitiesFromGotgbot(entities []gotgbot.MessageEntity) []channelpost.Entity {
	if len(entities) == 0 {
		return nil
	}
	out := make([]channelpost.Entity, 0, len(entities))
	for _, e := range entities {
		ent := channelpost.Entity{
			Type:          e.Type,
			Offset:        int(e.Offset),
			Length:        int(e.Length),
			URL:           e.Url,
			Language:      e.Language,
			CustomEmojiID: e.CustomEmojiId,
		}
		if e.User != nil {
			ent.UserID = e.User.Id
		}
		out = append(out, ent)
	}
	return out
}
