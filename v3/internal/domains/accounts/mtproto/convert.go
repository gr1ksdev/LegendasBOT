package mtproto

import (
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/gotd/td/tg"
)

// messageEntityDTO é o formato JSON de entities compartilhado com o pipeline.
type messageEntityDTO struct {
	Type          string `json:"type"`
	Offset        int    `json:"offset"`
	Length        int    `json:"length"`
	URL           string `json:"url,omitempty"`
	Language      string `json:"language,omitempty"`
	CustomEmojiID string `json:"customEmojiId,omitempty"`
	UserID        int64  `json:"userId,omitempty"`
}

// entitiesJSONToGotd converte o JSON de entities para os tipos do gotd.
func entitiesJSONToGotd(raw string) ([]tg.MessageEntityClass, error) {
	if raw == "" {
		return nil, nil
	}

	var dtos []messageEntityDTO
	if err := json.Unmarshal([]byte(raw), &dtos); err != nil {
		return nil, fmt.Errorf("entities JSON inválido: %w", err)
	}

	out := make([]tg.MessageEntityClass, 0, len(dtos))
	for _, dto := range dtos {
		out = append(out, dtoToMessageEntity(dto))
	}
	return out, nil
}

func dtoToMessageEntity(dto messageEntityDTO) tg.MessageEntityClass {
	switch dto.Type {
	case "bold":
		return &tg.MessageEntityBold{Offset: dto.Offset, Length: dto.Length}
	case "italic":
		return &tg.MessageEntityItalic{Offset: dto.Offset, Length: dto.Length}
	case "underline":
		return &tg.MessageEntityUnderline{Offset: dto.Offset, Length: dto.Length}
	case "strikethrough":
		return &tg.MessageEntityStrike{Offset: dto.Offset, Length: dto.Length}
	case "spoiler":
		return &tg.MessageEntitySpoiler{Offset: dto.Offset, Length: dto.Length}
	case "code":
		return &tg.MessageEntityCode{Offset: dto.Offset, Length: dto.Length}
	case "pre":
		return &tg.MessageEntityPre{Offset: dto.Offset, Length: dto.Length, Language: dto.Language}
	case "text_link":
		return &tg.MessageEntityTextURL{Offset: dto.Offset, Length: dto.Length, URL: dto.URL}
	case "text_mention":
		return &tg.MessageEntityMentionName{Offset: dto.Offset, Length: dto.Length, UserID: dto.UserID}
	case "url":
		return &tg.MessageEntityURL{Offset: dto.Offset, Length: dto.Length}
	case "email":
		return &tg.MessageEntityEmail{Offset: dto.Offset, Length: dto.Length}
	case "phone", "phone_number":
		return &tg.MessageEntityPhone{Offset: dto.Offset, Length: dto.Length}
	case "mention":
		return &tg.MessageEntityMention{Offset: dto.Offset, Length: dto.Length}
	case "hashtag":
		return &tg.MessageEntityHashtag{Offset: dto.Offset, Length: dto.Length}
	case "cashtag":
		return &tg.MessageEntityCashtag{Offset: dto.Offset, Length: dto.Length}
	case "bot_command":
		return &tg.MessageEntityBotCommand{Offset: dto.Offset, Length: dto.Length}
	case "blockquote", "expandable_blockquote":
		return &tg.MessageEntityBlockquote{Offset: dto.Offset, Length: dto.Length}
	case "custom_emoji":
		documentID, _ := strconv.ParseInt(dto.CustomEmojiID, 10, 64)
		return &tg.MessageEntityCustomEmoji{Offset: dto.Offset, Length: dto.Length, DocumentID: documentID}
	default:
		return &tg.MessageEntityUnknown{Offset: dto.Offset, Length: dto.Length}
	}
}

// convertKeyboard converte o teclado genérico para o ReplyMarkupClass do gotd.
func convertKeyboard(keyboard *InlineKeyboardMarkup) tg.ReplyMarkupClass {
	if keyboard == nil || len(keyboard.InlineKeyboard) == 0 {
		return nil
	}

	rows := make([]tg.KeyboardButtonRow, len(keyboard.InlineKeyboard))
	for i, row := range keyboard.InlineKeyboard {
		buttons := make([]tg.KeyboardButtonClass, len(row))
		for j, btn := range row {
			switch {
			case btn.URL != "":
				buttons[j] = &tg.KeyboardButtonURL{Text: btn.Text, URL: btn.URL}
			case btn.CallbackData != "":
				buttons[j] = &tg.KeyboardButtonCallback{Text: btn.Text, Data: []byte(btn.CallbackData)}
			default:
				buttons[j] = &tg.KeyboardButton{Text: btn.Text}
			}
		}
		rows[i] = tg.KeyboardButtonRow{Buttons: buttons}
	}
	return &tg.ReplyInlineMarkup{Rows: rows}
}
