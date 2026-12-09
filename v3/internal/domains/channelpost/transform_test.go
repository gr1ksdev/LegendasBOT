package channelpost

import (
	"context"
	"strings"
	"testing"
)

type fakeTemplates struct {
	byCode map[string]*Caption
}

func (f fakeTemplates) GetByUserAndCode(_ context.Context, _ int64, code string) (*Caption, error) {
	return f.byCode[code], nil
}

type fakeAccounts struct{ active bool }

func (f fakeAccounts) HasActiveAccount(context.Context, int64) bool { return f.active }

func newCtx(post Post, ch *Channel) *Context {
	return &Context{
		Post:        post,
		Channel:     ch,
		Permissions: &PermissionResult{CanEdit: true, CanAddButtons: true, CanAddReactions: true, CanUseLinkPreview: true},
	}
}

func TestTransformScenarios(t *testing.T) {
	t.Run("legenda default", func(t *testing.T) {
		ctx := newCtx(
			Post{Type: MessageTypeText, Text: "Olá mundo"},
			&Channel{DefaultCaption: &Caption{Text: "Legenda padrão"}},
		)
		if err := TransformStage(TransformDeps{})(ctx); err != nil {
			t.Fatal(err)
		}
		if want := "Olá mundo\n\nLegenda padrão"; ctx.FormattedText != want {
			t.Errorf("FormattedText = %q, quer %q", ctx.FormattedText, want)
		}
	})

	t.Run("legenda customizada por hashtag", func(t *testing.T) {
		ctx := newCtx(
			Post{Type: MessageTypeText, Text: "#anime texto legal"},
			&Channel{CustomCaptions: []Caption{{Code: "anime", Text: "Custom anime"}}},
		)
		if err := TransformStage(TransformDeps{})(ctx); err != nil {
			t.Fatal(err)
		}
		if want := "texto legal\n\nCustom anime"; ctx.FormattedText != want {
			t.Errorf("FormattedText = %q, quer %q", ctx.FormattedText, want)
		}
	})

	t.Run("template do usuário tem prioridade", func(t *testing.T) {
		deps := TransformDeps{UserTemplates: fakeTemplates{byCode: map[string]*Caption{
			"meu": {Text: "Template do usuário"},
		}}}
		ctx := newCtx(
			Post{Type: MessageTypeText, Text: "!meu conteúdo"},
			&Channel{CustomCaptions: []Caption{{Code: "meu", Text: "Nunca usado"}}},
		)
		if err := TransformStage(deps)(ctx); err != nil {
			t.Fatal(err)
		}
		if want := "conteúdo\n\nTemplate do usuário"; ctx.FormattedText != want {
			t.Errorf("FormattedText = %q, quer %q", ctx.FormattedText, want)
		}
	})

	t.Run("sem texto original remove quebras iniciais", func(t *testing.T) {
		ctx := newCtx(
			Post{Type: MessageTypePhoto, Caption: ""},
			&Channel{DefaultCaption: &Caption{Text: "\n\nLegenda"}},
		)
		if err := TransformStage(TransformDeps{})(ctx); err != nil {
			t.Fatal(err)
		}
		if ctx.FormattedText != "Legenda" {
			t.Errorf("FormattedText = %q, quer Legenda", ctx.FormattedText)
		}
	})

	t.Run("áudio substitui a legenda", func(t *testing.T) {
		ctx := newCtx(
			Post{Type: MessageTypeAudio, Caption: "original"},
			&Channel{DefaultCaption: &Caption{Text: "config"}},
		)
		if err := TransformStage(TransformDeps{})(ctx); err != nil {
			t.Fatal(err)
		}
		if ctx.FormattedText != "config" {
			t.Errorf("FormattedText = %q, quer config", ctx.FormattedText)
		}
	})

	t.Run("links dinâmicos viram botões", func(t *testing.T) {
		ctx := newCtx(
			Post{Type: MessageTypeText, Text: "!Abrir\n!https://example.com"},
			&Channel{DynamicLinks: true, DLBotButtons: true, DLBotCaptions: true, DLBotReactions: true},
		)
		if err := TransformStage(TransformDeps{})(ctx); err != nil {
			t.Fatal(err)
		}
		if len(ctx.FinalButtons) != 1 || ctx.FinalButtons[0].URL != "https://example.com" {
			t.Fatalf("buttons = %+v", ctx.FinalButtons)
		}
		if ctx.FormattedText != "" {
			t.Errorf("FormattedText = %q, quer vazio", ctx.FormattedText)
		}
	})

	t.Run("caminho de entities desloca offset da legenda", func(t *testing.T) {
		ctx := newCtx(
			Post{Type: MessageTypeText, Text: "oi", Entities: []Entity{{Type: "bold", Offset: 0, Length: 2}}},
			&Channel{DefaultCaption: &Caption{
				Text:         "legenda",
				EntitiesJSON: `[{"type":"italic","offset":0,"length":7}]`,
				UseEntities:  true,
			}},
		)
		if err := TransformStage(TransformDeps{Accounts: fakeAccounts{active: true}})(ctx); err != nil {
			t.Fatal(err)
		}
		if want := "oi\n\nlegenda"; ctx.FormattedText != want {
			t.Errorf("FormattedText = %q, quer %q", ctx.FormattedText, want)
		}

		entities, err := EntitiesFromJSON(ctx.FinalEntities)
		if err != nil {
			t.Fatal(err)
		}
		if len(entities) != 2 {
			t.Fatalf("entities = %+v", entities)
		}
		var italic *Entity
		for i := range entities {
			if entities[i].Type == "italic" {
				italic = &entities[i]
			}
		}
		if italic == nil || italic.Offset != 4 {
			t.Errorf("italic offset = %v, quer 4 (2 do texto + 2 do separador)", italic)
		}
	})

	t.Run("permissão de link preview desliga preview", func(t *testing.T) {
		ctx := newCtx(
			Post{Type: MessageTypeText, Text: "oi"},
			&Channel{},
		)
		ctx.Permissions.CanUseLinkPreview = false
		if err := TransformStage(TransformDeps{})(ctx); err != nil {
			t.Fatal(err)
		}
		if !ctx.DisableLinkPreview {
			t.Error("DisableLinkPreview deveria ser true")
		}
	})
}

func TestCompose(t *testing.T) {
	if got := Compose("", "", "\n\n", "append"); got != "" {
		t.Errorf("got %q", got)
	}
	if got := Compose("a", "", "\n\n", "append"); got != "a" {
		t.Errorf("got %q", got)
	}
	if got := Compose("a", "b", "\n", "append"); !strings.Contains(got, "a\nb") {
		t.Errorf("got %q", got)
	}
	if got := Compose("a", "b", "\n", "prepend"); !strings.HasPrefix(got, "b\n") {
		t.Errorf("got %q", got)
	}
}
