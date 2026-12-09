package postbuilder

import (
	"context"
	"errors"
	"testing"
)

type fakeTemplates struct {
	data map[string]*Template
}

func newFakeTemplates() *fakeTemplates {
	return &fakeTemplates{data: map[string]*Template{}}
}

func (f *fakeTemplates) Save(_ context.Context, userID int64, tpl *Template) (*Template, error) {
	tpl.UserID = userID
	cp := *tpl
	f.data[tpl.ID] = &cp
	return tpl, nil
}

func (f *fakeTemplates) List(_ context.Context, userID int64) ([]Template, error) {
	var out []Template
	for _, tpl := range f.data {
		if tpl.UserID == userID {
			out = append(out, *tpl)
		}
	}
	return out, nil
}

func (f *fakeTemplates) Get(_ context.Context, id string) (*Template, error) {
	return f.data[id], nil
}

func (f *fakeTemplates) Delete(_ context.Context, userID int64, id string) (bool, error) {
	tpl, ok := f.data[id]
	if !ok || tpl.UserID != userID {
		return false, nil
	}
	delete(f.data, id)
	return true, nil
}

func TestTemplateFlow(t *testing.T) {
	ctx := context.Background()
	svc := NewService(NewMemoryStore(), newFakeTemplates())
	const uid = int64(42)

	_, _ = svc.Start(ctx, uid)
	_, _ = svc.BeginText(ctx, uid, FieldTitle)
	_, _ = svc.InputText(ctx, uid, "Meu pack")

	if _, err := svc.BeginTemplateName(ctx, uid); err != nil {
		t.Fatal(err)
	}
	session, err := svc.InputText(ctx, uid, "Template 1")
	if err != nil {
		t.Fatal(err)
	}
	if session.Step != StepMenu {
		t.Fatalf("step = %s, quer menu", session.Step)
	}

	list, err := svc.ListTemplates(ctx, uid)
	if err != nil || len(list) != 1 || list[0].Name != "Template 1" {
		t.Fatalf("list = %+v, %v", list, err)
	}

	// limpa o rascunho e carrega o template de volta
	_, _ = svc.Start(ctx, uid)
	loaded, err := svc.LoadTemplate(ctx, uid, list[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Post.Title != "Meu pack" {
		t.Errorf("post carregado = %+v", loaded.Post)
	}

	// outro usuário não enxerga o template
	if _, err := svc.LoadTemplate(ctx, 99, list[0].ID); !errors.Is(err, ErrTemplateNotFound) {
		t.Errorf("esperava ErrTemplateNotFound, obteve %v", err)
	}
	if err := svc.DeleteTemplate(ctx, 99, list[0].ID); !errors.Is(err, ErrTemplateNotFound) {
		t.Errorf("outro usuário não deveria apagar: %v", err)
	}

	if err := svc.DeleteTemplate(ctx, uid, list[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteTemplate(ctx, uid, list[0].ID); !errors.Is(err, ErrTemplateNotFound) {
		t.Errorf("esperava ErrTemplateNotFound, obteve %v", err)
	}
}
