package postbuilder

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Erros de negócio.
var (
	ErrNoSession      = errors.New("sessão do Post Builder não encontrada")
	ErrEmptyText      = errors.New("texto vazio")
	ErrInvalidURL     = errors.New("url inválida")
	ErrUnexpectedStep = errors.New("etapa não espera essa entrada")
	ErrButtonNotFound = errors.New("botão não encontrado")
	ErrInvalidMedia   = errors.New("file_id da mídia é obrigatório")
)

// Store persiste as sessões do builder.
type Store interface {
	Load(ctx context.Context, userID int64) (*Session, error)
	Save(ctx context.Context, s *Session) error
	Delete(ctx context.Context, userID int64) error
}

// Service aplica as transições do builder.
type Service struct {
	store     Store
	templates TemplateStore
	now       func() time.Time
}

// NewService cria o serviço. templates pode ser nil (sem persistência).
func NewService(store Store, templates TemplateStore) *Service {
	return &Service{store: store, templates: templates, now: time.Now}
}

// Start (re)inicia a sessão do usuário no menu.
func (s *Service) Start(ctx context.Context, userID int64) (*Session, error) {
	session := &Session{UserID: userID, Step: StepMenu}
	return session, s.save(ctx, session)
}

// Get retorna a sessão ou nil.
func (s *Service) Get(ctx context.Context, userID int64) (*Session, error) {
	return s.store.Load(ctx, userID)
}

// Cancel apaga a sessão.
func (s *Service) Cancel(ctx context.Context, userID int64) error {
	return s.store.Delete(ctx, userID)
}

// BeginText coloca o builder em espera de um campo textual.
func (s *Service) BeginText(ctx context.Context, userID int64, field Field) (*Session, error) {
	session, err := s.require(ctx, userID)
	if err != nil {
		return nil, err
	}

	switch field {
	case FieldTitle:
		session.Step = StepTitle
	case FieldBody:
		session.Step = StepBody
	case FieldFooter:
		session.Step = StepFooter
	default:
		return nil, fmt.Errorf("campo inválido: %s", field)
	}
	return session, s.save(ctx, session)
}

// BeginScheduleTime guarda o canal alvo e espera a data/hora do agendamento.
func (s *Service) BeginScheduleTime(ctx context.Context, userID, channelID int64) (*Session, error) {
	session, err := s.require(ctx, userID)
	if err != nil {
		return nil, err
	}
	session.ScheduleChannelID = channelID
	session.Step = StepScheduleTime
	return session, s.save(ctx, session)
}

// ResetStep volta a sessão ao menu sem perder o conteúdo.
func (s *Service) ResetStep(ctx context.Context, userID int64) (*Session, error) {
	session, err := s.require(ctx, userID)
	if err != nil {
		return nil, err
	}
	session.Step = StepMenu
	return session, s.save(ctx, session)
}

// BeginMedia coloca o builder em espera de uma mídia.
func (s *Service) BeginMedia(ctx context.Context, userID int64) (*Session, error) {
	session, err := s.require(ctx, userID)
	if err != nil {
		return nil, err
	}
	session.Step = StepMedia
	return session, s.save(ctx, session)
}

// BeginReactions coloca o builder em espera das reações.
func (s *Service) BeginReactions(ctx context.Context, userID int64) (*Session, error) {
	session, err := s.require(ctx, userID)
	if err != nil {
		return nil, err
	}
	session.Step = StepReactions
	return session, s.save(ctx, session)
}

// InputText consome o texto enviado conforme a etapa atual.
func (s *Service) InputText(ctx context.Context, userID int64, text string) (*Session, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, ErrEmptyText
	}

	session, err := s.require(ctx, userID)
	if err != nil {
		return nil, err
	}

	switch session.Step {
	case StepTitle:
		session.Post.Title = text
	case StepBody:
		session.Post.Body = text
	case StepFooter:
		session.Post.Footer = text
	case StepButton:
		session.Draft.Text = text
		session.Step = StepButtonURL
		return session, s.save(ctx, session)
	case StepButtonURL:
		normalized, err := NormalizeButtonURL(text)
		if err != nil {
			return nil, err
		}
		session.Post.Buttons = append(session.Post.Buttons, Button{Text: session.Draft.Text, URL: normalized})
		session.Draft = Button{}
	case StepReactions:
		session.Post.Reactions = splitReactions(text)
	case StepTemplateName:
		if _, err := s.saveTemplate(ctx, userID, text); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("%w: %s", ErrUnexpectedStep, session.Step)
	}

	session.Step = StepMenu
	return session, s.save(ctx, session)
}

// InputMedia define a mídia do post (foto/vídeo/animação/documento/áudio).
func (s *Service) InputMedia(ctx context.Context, userID int64, mediaType, fileID string) (*Session, error) {
	if fileID == "" {
		return nil, ErrInvalidMedia
	}

	session, err := s.require(ctx, userID)
	if err != nil {
		return nil, err
	}

	session.Post.MediaType = mediaType
	session.Post.MediaFileID = fileID
	session.Step = StepMenu
	return session, s.save(ctx, session)
}

// BeginButton inicia a criação de um botão.
func (s *Service) BeginButton(ctx context.Context, userID int64) (*Session, error) {
	session, err := s.require(ctx, userID)
	if err != nil {
		return nil, err
	}
	session.Step = StepButton
	session.Draft = Button{}
	return session, s.save(ctx, session)
}

// RemoveButton remove um botão pelo índice (0-based).
func (s *Service) RemoveButton(ctx context.Context, userID int64, index int) (*Session, error) {
	session, err := s.require(ctx, userID)
	if err != nil {
		return nil, err
	}
	if index < 0 || index >= len(session.Post.Buttons) {
		return nil, ErrButtonNotFound
	}
	session.Post.Buttons = append(session.Post.Buttons[:index], session.Post.Buttons[index+1:]...)
	return session, s.save(ctx, session)
}

// SetReactions define as reações do post.
func (s *Service) SetReactions(ctx context.Context, userID int64, reactions []string) (*Session, error) {
	session, err := s.require(ctx, userID)
	if err != nil {
		return nil, err
	}
	clean := make([]string, 0, len(reactions))
	for _, r := range reactions {
		if r = strings.TrimSpace(r); r != "" {
			clean = append(clean, r)
		}
	}
	session.Post.Reactions = clean
	return session, s.save(ctx, session)
}

// Preview monta o texto final do post.
func (s *Service) Preview(session *Session) Preview {
	var parts []string
	if t := strings.TrimSpace(session.Post.Title); t != "" {
		parts = append(parts, "<b>"+t+"</b>")
	}
	if b := strings.TrimSpace(session.Post.Body); b != "" {
		parts = append(parts, b)
	}
	if f := strings.TrimSpace(session.Post.Footer); f != "" {
		parts = append(parts, f)
	}

	return Preview{
		Text:        strings.Join(parts, "\n\n"),
		MediaType:   session.Post.MediaType,
		MediaFileID: session.Post.MediaFileID,
		Buttons:     session.Post.Buttons,
		Reactions:   session.Post.Reactions,
	}
}

// Empty indica que o post ainda não tem conteúdo.
func (p Preview) Empty() bool {
	return p.Text == "" && p.MediaFileID == ""
}

func (s *Service) require(ctx context.Context, userID int64) (*Session, error) {
	session, err := s.store.Load(ctx, userID)
	if err != nil {
		return nil, err
	}
	if session == nil {
		return nil, ErrNoSession
	}
	return session, nil
}

func (s *Service) save(ctx context.Context, session *Session) error {
	session.UpdatedAt = s.now().UTC()
	return s.store.Save(ctx, session)
}

// splitReactions separa reações por vírgula/espaço.
func splitReactions(text string) []string {
	fields := strings.FieldsFunc(text, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\n' || r == ';'
	})
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

// NormalizeButtonURL valida e normaliza a URL de um botão (@handle, t.me/x,
// domínio solto ou http/https/tg).
func NormalizeButtonURL(raw string) (string, error) {
	u := strings.TrimSpace(raw)
	if u == "" {
		return "", ErrInvalidURL
	}

	switch {
	case strings.HasPrefix(u, "@"):
		u = "https://t.me/" + strings.TrimPrefix(u, "@")
	case !strings.Contains(u, "://"):
		u = "https://" + u
	}

	parsed, err := url.Parse(u)
	if err != nil || parsed.Host == "" {
		return "", ErrInvalidURL
	}
	switch parsed.Scheme {
	case "http", "https", "tg":
	default:
		return "", ErrInvalidURL
	}
	return u, nil
}
