package telegram

import (
	"embed"
	"fmt"
	"regexp"
	"strings"

	"github.com/PaulSonOfLars/gotgbot/v2"
	"gopkg.in/yaml.v3"
)

//go:embed messages.yml
var messagesFS embed.FS

// Button é um botão de mensagem definido no messages.yml.
type Button struct {
	Text                         string `yaml:"text"`
	CallbackData                 string `yaml:"callback_data,omitempty"`
	URL                          string `yaml:"url,omitempty"`
	SwitchInlineQuery            string `yaml:"switch_inline_query,omitempty"`
	SwitchInlineQueryCurrentChat string `yaml:"switch_inline_query_current_chat,omitempty"`
	IconCustomEmojiID            string `yaml:"custom_emoji,omitempty"`
	Style                        string `yaml:"style,omitempty"`
	WebApp                       string `yaml:"web_app,omitempty"`
}

// Message é uma entrada do messages.yml.
type Message struct {
	Name    string     `yaml:"name"`
	Text    string     `yaml:"text"`
	Buttons [][]Button `yaml:"buttons,omitempty"`
}

// Messages é o catálogo de mensagens carregado do YAML embutido.
type Messages struct {
	byName map[string]Message
}

var placeholderRegex = regexp.MustCompile(`\{(\w+)\}`)

// LoadMessages lê o messages.yml embutido no binário.
func LoadMessages() (*Messages, error) {
	raw, err := messagesFS.ReadFile("messages.yml")
	if err != nil {
		return nil, err
	}

	var list []Message
	if err := yaml.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("messages.yml inválido: %w", err)
	}

	byName := make(map[string]Message, len(list))
	for _, m := range list {
		byName[m.Name] = m
	}
	return &Messages{byName: byName}, nil
}

// Render substitui {chave} no texto e nos botões. Placeholders sem valor
// ficam intactos (o botão com placeholder não resolvido é descartado ao
// montar o teclado).
func (m *Messages) Render(name string, vars map[string]string) (string, [][]Button, error) {
	msg, ok := m.byName[name]
	if !ok {
		return "", nil, fmt.Errorf("mensagem %q não encontrada", name)
	}
	return fill(msg.Text, vars), fillButtons(msg.Buttons, vars), nil
}

func fill(text string, vars map[string]string) string {
	if text == "" {
		return ""
	}
	return placeholderRegex.ReplaceAllStringFunc(text, func(match string) string {
		key := placeholderRegex.FindStringSubmatch(match)[1]
		if v, ok := vars[key]; ok {
			return v
		}
		return match
	})
}

func fillButtons(rows [][]Button, vars map[string]string) [][]Button {
	if len(rows) == 0 {
		return nil
	}
	out := make([][]Button, 0, len(rows))
	for _, row := range rows {
		newRow := make([]Button, 0, len(row))
		for _, b := range row {
			b.Text = fill(b.Text, vars)
			b.CallbackData = fill(b.CallbackData, vars)
			b.URL = fill(b.URL, vars)
			b.SwitchInlineQuery = fill(b.SwitchInlineQuery, vars)
			b.SwitchInlineQueryCurrentChat = fill(b.SwitchInlineQueryCurrentChat, vars)
			b.WebApp = fill(b.WebApp, vars)
			newRow = append(newRow, b)
		}
		out = append(out, newRow)
	}
	return out
}

// ButtonsToKeyboard converte os botões renderizados para o teclado da
// gotgbot, descartando botões com placeholders não resolvidos.
func ButtonsToKeyboard(rows [][]Button) gotgbot.InlineKeyboardMarkup {
	keyboard := gotgbot.InlineKeyboardMarkup{InlineKeyboard: [][]gotgbot.InlineKeyboardButton{}}

	for _, row := range rows {
		line := make([]gotgbot.InlineKeyboardButton, 0, len(row))
		for _, b := range row {
			if hasPlaceholder(b.CallbackData) || hasPlaceholder(b.URL) || hasPlaceholder(b.WebApp) || hasPlaceholder(b.SwitchInlineQuery) {
				continue
			}
			btn := gotgbot.InlineKeyboardButton{
				Text:         b.Text,
				CallbackData: b.CallbackData,
				Url:          b.URL,
				Style:        b.Style,
			}
			if b.SwitchInlineQuery != "" {
				q := b.SwitchInlineQuery
				btn.SwitchInlineQuery = &q
			}
			if b.WebApp != "" {
				btn.WebApp = &gotgbot.WebAppInfo{Url: b.WebApp}
			}
			line = append(line, btn)
		}
		if len(line) > 0 {
			keyboard.InlineKeyboard = append(keyboard.InlineKeyboard, line)
		}
	}
	return keyboard
}

func hasPlaceholder(s string) bool {
	return strings.Contains(s, "{")
}
