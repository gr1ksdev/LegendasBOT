package postbuilder

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Erros de templates.
var (
	ErrTemplateNotFound = errors.New("template não encontrado")
	ErrTemplateName     = errors.New("nome do template é obrigatório")
)

// Template é um post salvo pelo usuário.
type Template struct {
	ID        string
	UserID    int64
	Name      string
	Post      Post
	UpdatedAt time.Time
}

// TemplateStore persiste os templates de post.
type TemplateStore interface {
	Save(ctx context.Context, userID int64, tpl *Template) (*Template, error)
	List(ctx context.Context, userID int64) ([]Template, error)
	Get(ctx context.Context, id string) (*Template, error)
	Delete(ctx context.Context, userID int64, id string) (bool, error)
}

// BeginTemplateName coloca o builder em espera do nome do template.
func (s *Service) BeginTemplateName(ctx context.Context, userID int64) (*Session, error) {
	session, err := s.require(ctx, userID)
	if err != nil {
		return nil, err
	}
	session.Step = StepTemplateName
	return session, s.save(ctx, session)
}

func (s *Service) saveTemplate(ctx context.Context, userID int64, name string) (*Template, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, ErrTemplateName
	}
	if s.templates == nil {
		return nil, errors.New("templates não configurados")
	}
	session, err := s.require(ctx, userID)
	if err != nil {
		return nil, err
	}
	return s.templates.Save(ctx, userID, &Template{ID: uuid.NewString(), Name: name, Post: session.Post})
}

// ListTemplates lista os templates do usuário.
func (s *Service) ListTemplates(ctx context.Context, userID int64) ([]Template, error) {
	if s.templates == nil {
		return nil, nil
	}
	return s.templates.List(ctx, userID)
}

// LoadTemplate aplica um template na sessão do usuário.
func (s *Service) LoadTemplate(ctx context.Context, userID int64, id string) (*Session, error) {
	if s.templates == nil {
		return nil, ErrTemplateNotFound
	}
	tpl, err := s.templates.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if tpl == nil || tpl.UserID != userID {
		return nil, ErrTemplateNotFound
	}

	session, err := s.require(ctx, userID)
	if err != nil {
		if !errors.Is(err, ErrNoSession) {
			return nil, err
		}
		session = &Session{UserID: userID}
	}

	session.Post = tpl.Post
	session.Step = StepMenu
	return session, s.save(ctx, session)
}

// DeleteTemplate remove um template do usuário.
func (s *Service) DeleteTemplate(ctx context.Context, userID int64, id string) error {
	if s.templates == nil {
		return ErrTemplateNotFound
	}
	ok, err := s.templates.Delete(ctx, userID, id)
	if err != nil {
		return err
	}
	if !ok {
		return ErrTemplateNotFound
	}
	return nil
}
