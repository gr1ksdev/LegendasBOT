package telegram

import (
	"strings"
	"testing"
)

func TestLoadAndRenderMessages(t *testing.T) {
	messages, err := LoadMessages()
	if err != nil {
		t.Fatalf("LoadMessages: %v", err)
	}

	text, buttons, err := messages.Render("start", map[string]string{
		"firstName":   "Ana",
		"botUsername": "meubot",
	})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !strings.Contains(text, "Ana") {
		t.Errorf("texto sem o nome: %q", text)
	}
	if strings.Contains(text, "{firstName}") {
		t.Errorf("placeholder não resolvido: %q", text)
	}

	found := false
	for _, row := range buttons {
		for _, b := range row {
			if strings.Contains(b.URL, "meubot") {
				found = true
			}
		}
	}
	if !found {
		t.Errorf("botão com URL do bot não renderizado: %+v", buttons)
	}

	if _, _, err := messages.Render("nao-existe", nil); err == nil {
		t.Error("esperava erro para mensagem inexistente")
	}
}

func TestButtonsToKeyboardDropsUnresolved(t *testing.T) {
	rows := [][]Button{
		{
			{Text: "OK", CallbackData: "start"},
			{Text: "Quebrado", WebApp: "{miniAppUrl}"},
			{Text: "Link", URL: "https://t.me/x"},
		},
	}
	kb := ButtonsToKeyboard(rows)
	if len(kb.InlineKeyboard) != 1 {
		t.Fatalf("keyboard = %+v", kb)
	}
	if len(kb.InlineKeyboard[0]) != 2 {
		t.Fatalf("linha = %+v (esperava 2 botões)", kb.InlineKeyboard[0])
	}
	if kb.InlineKeyboard[0][0].CallbackData != "start" || kb.InlineKeyboard[0][1].Url != "https://t.me/x" {
		t.Errorf("botões = %+v", kb.InlineKeyboard[0])
	}
}
