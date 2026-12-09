package channelpost

import "testing"

func TestBuildKeyboard(t *testing.T) {
	perms := &PermissionResult{CanAddButtons: true, CanAddReactions: true}

	t.Run("botões válidos e inválidos", func(t *testing.T) {
		kb := BuildKeyboard([]Button{
			{Label: "OK", URL: "https://example.com", Row: 0},
			{Label: "Inválido", URL: "nada", Row: 0},
			{Label: "", URL: "https://x.com", Row: 1},
		}, perms, false, nil, 0)
		if kb == nil || len(kb.Rows) != 1 || len(kb.Rows[0]) != 1 {
			t.Fatalf("keyboard = %+v", kb)
		}
		if kb.Rows[0][0].URL != "https://example.com" {
			t.Errorf("url = %q", kb.Rows[0][0].URL)
		}
	})

	t.Run("normaliza @handle", func(t *testing.T) {
		kb := BuildKeyboard([]Button{{Label: "Canal", URL: "@meucanal", Row: 0}}, perms, false, nil, 0)
		if kb == nil || kb.Rows[0][0].URL != "https://t.me/meucanal" {
			t.Fatalf("keyboard = %+v", kb)
		}
	})

	t.Run("permissão negada remove botões", func(t *testing.T) {
		denied := &PermissionResult{CanAddButtons: false}
		if kb := BuildKeyboard([]Button{{Label: "OK", URL: "https://example.com"}}, denied, false, nil, 0); kb != nil {
			t.Fatalf("keyboard = %+v, quer nil", kb)
		}
	})

	t.Run("botões customizados ignoram permissão", func(t *testing.T) {
		denied := &PermissionResult{CanAddButtons: false}
		kb := BuildKeyboard([]Button{{Label: "OK", URL: "https://example.com"}}, denied, true, nil, 0)
		if kb == nil {
			t.Fatal("esperava teclado")
		}
	})

	t.Run("reações em linha própria com conflito", func(t *testing.T) {
		kb := BuildKeyboard([]Button{{Label: "OK", URL: "https://example.com", Row: 0}}, perms, false, []string{"🔥", "❤️"}, 0)
		if kb == nil || len(kb.Rows) != 2 {
			t.Fatalf("keyboard = %+v", kb)
		}
		if len(kb.Rows[1]) != 2 || kb.Rows[1][0].CallbackData != "vote:🔥" {
			t.Errorf("linha de reações = %+v", kb.Rows[1])
		}
	})

	t.Run("vazio retorna nil", func(t *testing.T) {
		if kb := BuildKeyboard(nil, perms, false, nil, 0); kb != nil {
			t.Fatalf("keyboard = %+v, quer nil", kb)
		}
	})
}
