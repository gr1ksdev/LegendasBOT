package postbuilder

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func newTestService() *Service {
	return NewService(NewMemoryStore(), nil)
}

func TestFullFlow(t *testing.T) {
	ctx := context.Background()
	svc := newTestService()
	const uid = int64(123)

	if _, err := svc.Get(ctx, uid); err != nil {
		t.Fatalf("Get vazio: %v", err)
	}

	session, err := svc.Start(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	if session.Step != StepMenu || session.UserID != uid {
		t.Fatalf("session = %+v", session)
	}

	// título
	if _, err := svc.BeginText(ctx, uid, FieldTitle); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.InputText(ctx, uid, "  Novo pack  "); err != nil {
		t.Fatal(err)
	}

	// corpo e rodapé
	_, _ = svc.BeginText(ctx, uid, FieldBody)
	if _, err := svc.InputText(ctx, uid, "Confira o pack novo"); err != nil {
		t.Fatal(err)
	}
	_, _ = svc.BeginText(ctx, uid, FieldFooter)
	if _, err := svc.InputText(ctx, uid, "t.me/animelegends"); err != nil {
		t.Fatal(err)
	}

	// mídia
	session, err = svc.InputMedia(ctx, uid, "photo", "file-123")
	if err != nil {
		t.Fatal(err)
	}
	if session.Step != StepMenu || session.Post.MediaFileID != "file-123" {
		t.Fatalf("session = %+v", session)
	}

	// botão em duas etapas
	if _, err := svc.BeginButton(ctx, uid); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.InputText(ctx, uid, "Abrir canal"); err != nil {
		t.Fatal(err)
	}
	session, err = svc.InputText(ctx, uid, "@animelegends")
	if err != nil {
		t.Fatal(err)
	}
	if len(session.Post.Buttons) != 1 || session.Post.Buttons[0].URL != "https://t.me/animelegends" {
		t.Fatalf("buttons = %+v", session.Post.Buttons)
	}
	if session.Step != StepMenu || session.Draft != (Button{}) {
		t.Fatalf("estado após botão = %+v", session)
	}

	// reações
	session, err = svc.SetReactions(ctx, uid, []string{"🔥", " ", "❤️"})
	if err != nil {
		t.Fatal(err)
	}

	preview := svc.Preview(session)
	if !strings.Contains(preview.Text, "<b>Novo pack</b>") || !strings.Contains(preview.Text, "Confira o pack novo") {
		t.Errorf("preview = %q", preview.Text)
	}
	if len(preview.Reactions) != 2 {
		t.Errorf("reações = %v", preview.Reactions)
	}
	if preview.Empty() {
		t.Error("preview não deveria estar vazio")
	}

	// remover botão
	session, err = svc.RemoveButton(ctx, uid, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(session.Post.Buttons) != 0 {
		t.Errorf("buttons = %+v", session.Post.Buttons)
	}

	// cancelar
	if err := svc.Cancel(ctx, uid); err != nil {
		t.Fatal(err)
	}
	if s, _ := svc.Get(ctx, uid); s != nil {
		t.Errorf("sessão deveria ter sido apagada: %+v", s)
	}
}

func TestErrors(t *testing.T) {
	ctx := context.Background()
	svc := newTestService()
	const uid = int64(1)

	if _, err := svc.BeginText(ctx, uid, FieldTitle); !errors.Is(err, ErrNoSession) {
		t.Errorf("esperava ErrNoSession, obteve %v", err)
	}

	_, _ = svc.Start(ctx, uid)

	if _, err := svc.InputText(ctx, uid, "   "); !errors.Is(err, ErrEmptyText) {
		t.Errorf("esperava ErrEmptyText, obteve %v", err)
	}
	if _, err := svc.InputText(ctx, uid, "texto"); !errors.Is(err, ErrUnexpectedStep) {
		t.Errorf("esperava ErrUnexpectedStep, obteve %v", err)
	}
	if _, err := svc.InputMedia(ctx, uid, "photo", ""); !errors.Is(err, ErrInvalidMedia) {
		t.Errorf("esperava ErrInvalidMedia, obteve %v", err)
	}
	if _, err := svc.RemoveButton(ctx, uid, 0); !errors.Is(err, ErrButtonNotFound) {
		t.Errorf("esperava ErrButtonNotFound, obteve %v", err)
	}

	_, _ = svc.BeginButton(ctx, uid)
	_, _ = svc.InputText(ctx, uid, "Botão")
	if _, err := svc.InputText(ctx, uid, "ftp://arquivo"); !errors.Is(err, ErrInvalidURL) {
		t.Errorf("esperava ErrInvalidURL, obteve %v", err)
	}
}

func TestNormalizeButtonURL(t *testing.T) {
	cases := map[string]string{
		"@canal":           "https://t.me/canal",
		"t.me/canal":       "https://t.me/canal",
		"exemplo.com/path": "https://exemplo.com/path",
		"https://x.com":    "https://x.com",
		"tg://user?id=1":   "tg://user?id=1",
	}
	for in, want := range cases {
		got, err := NormalizeButtonURL(in)
		if err != nil || got != want {
			t.Errorf("NormalizeButtonURL(%q) = %q, %v; quer %q", in, got, err, want)
		}
	}

	for _, invalid := range []string{"", "ftp://x", "javascript:alert(1)"} {
		if _, err := NormalizeButtonURL(invalid); err == nil {
			t.Errorf("esperava erro para %q", invalid)
		}
	}
}
