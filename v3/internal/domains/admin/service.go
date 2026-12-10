package admin

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

// Erros de negócio.
var (
	ErrKeyRequired     = errors.New("chave da configuração é obrigatória")
	ErrInvalidValue    = errors.New("valor precisa ser JSON válido")
	ErrSettingNotFound = errors.New("configuração não encontrada")
)

// Store persiste as consultas administrativas.
type Store interface {
	ListUsers(ctx context.Context, limit, offset int) ([]UserSummary, error)
	CountUsers(ctx context.Context) (int64, error)
	GetUser(ctx context.Context, userID int64) (*UserSummary, error)
	ListChannels(ctx context.Context, limit, offset int) ([]ChannelSummary, error)
	CountChannels(ctx context.Context) (int64, error)
	ListSettings(ctx context.Context) ([]Setting, error)
	UpsertSetting(ctx context.Context, key, value string) error
	DeleteSetting(ctx context.Context, key string) (bool, error)
}

// Service aplica as regras administrativas.
type Service struct {
	store   Store
	ownerID int64
}

// NewService cria o serviço.
func NewService(store Store, ownerID int64) *Service {
	return &Service{store: store, ownerID: ownerID}
}

// IsAdmin indica se o usuário é o owner ou tem a flag admin no banco.
func (s *Service) IsAdmin(ctx context.Context, userID int64) bool {
	if s.ownerID != 0 && userID == s.ownerID {
		return true
	}
	user, err := s.store.GetUser(ctx, userID)
	return err == nil && user != nil && user.IsAdmin
}

// ListUsers devolve a página e o total de usuários.
func (s *Service) ListUsers(ctx context.Context, page Page) ([]UserSummary, int64, error) {
	page = page.Normalize()
	list, err := s.store.ListUsers(ctx, page.Limit, page.Offset)
	if err != nil {
		return nil, 0, err
	}
	total, err := s.store.CountUsers(ctx)
	return list, total, err
}

// ListChannels devolve a página e o total de canais.
func (s *Service) ListChannels(ctx context.Context, page Page) ([]ChannelSummary, int64, error) {
	page = page.Normalize()
	list, err := s.store.ListChannels(ctx, page.Limit, page.Offset)
	if err != nil {
		return nil, 0, err
	}
	total, err := s.store.CountChannels(ctx)
	return list, total, err
}

// Settings lista as configurações globais.
func (s *Service) Settings(ctx context.Context) ([]Setting, error) {
	return s.store.ListSettings(ctx)
}

// SetSetting grava uma configuração; o valor precisa ser JSON válido.
func (s *Service) SetSetting(ctx context.Context, key, rawValue string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return ErrKeyRequired
	}
	if !json.Valid([]byte(rawValue)) {
		return ErrInvalidValue
	}
	return s.store.UpsertSetting(ctx, key, rawValue)
}

// DeleteSetting remove uma configuração.
func (s *Service) DeleteSetting(ctx context.Context, key string) error {
	ok, err := s.store.DeleteSetting(ctx, key)
	if err != nil {
		return err
	}
	if !ok {
		return ErrSettingNotFound
	}
	return nil
}
