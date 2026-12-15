package postbuilder

import (
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/mymmrac/telego"
)

func isBotAdminTelego(chatMember telego.ChatMember) bool {
	if chatMember == nil {
		return false
	}
	status := chatMember.MemberStatus()
	if status == telego.MemberStatusCreator {
		return true
	}
	if status == telego.MemberStatusAdministrator {
		if admin, ok := chatMember.(*telego.ChatMemberAdministrator); ok {
			return admin.CanPostMessages && admin.CanEditMessages && admin.CanDeleteMessages && admin.CanInviteUsers
		}
	}
	return false
}

func isEmoji(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

func utf16CodeUnitLen(text string) int {
	units := 0
	for _, r := range text {
		units += len(utf16.Encode([]rune{r}))
	}
	return units
}

func stripLeadingEmojiFallback(label string) string {
	label = strings.TrimSpace(label)
	if label == "" {
		return ""
	}

	first, size := utf8.DecodeRuneInString(label)
	if first == utf8.RuneError && size == 0 {
		return ""
	}
	if unicode.IsLetter(first) || unicode.IsDigit(first) {
		return label
	}

	end := size
	for end < len(label) {
		r, rSize := utf8.DecodeRuneInString(label[end:])
		if r == '\ufe0e' || r == '\ufe0f' || unicode.Is(unicode.Mn, r) {
			end += rSize
			continue
		}
		if r == '\u200d' {
			end += rSize
			if end < len(label) {
				_, nextSize := utf8.DecodeRuneInString(label[end:])
				end += nextSize
			}
			continue
		}
		break
	}

	return strings.TrimSpace(label[end:])
}

func buildPostBuilderURLButton(btn cache.PostBuilderButton, useCustomEmoji bool) telego.InlineKeyboardButton {
	label := strings.TrimSpace(btn.Text)
	button := telego.InlineKeyboardButton{
		Text:  label,
		URL:   btn.URL,
		Style: btn.Style,
	}

	if btn.CustomEmojiID == "" || !useCustomEmoji {
		if button.Text == "" {
			button.Text = " "
		}
		return button
	}

	button.IconCustomEmojiID = btn.CustomEmojiID
	button.Text = stripLeadingEmojiFallback(label)
	if button.Text == "" {
		button.Text = " "
	}

	return button
}

func promptBackKB() *telego.InlineKeyboardMarkup {
	return &telego.InlineKeyboardMarkup{
		InlineKeyboard: [][]telego.InlineKeyboardButton{
			{
				{Text: "🔙 Voltar ao Menu", CallbackData: "pb-start"},
			},
		},
	}
}

func mustMarshal(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(data)
}
