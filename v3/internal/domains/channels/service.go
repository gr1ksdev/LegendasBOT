package channels

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/leirbagxis/FreddyBot/v3/internal/domains/channelpost"
	channelsdb "github.com/leirbagxis/FreddyBot/v3/internal/domains/channels/db"
)

// Erros de negócio do domínio.
var (
	ErrNotFound     = errors.New("canal não encontrado")
	ErrForbidden    = errors.New("sem permissão para este canal")
	ErrConflict     = errors.New("canal já cadastrado ou alterado por outra operação")
	ErrInvalidInput = errors.New("dados inválidos")
)

// Pool agrega o que o serviço precisa do banco (implementado por *pgxpool.Pool).
type Pool interface {
	channelsdb.DBTX
	Begin(ctx context.Context) (pgx.Tx, error)
}

// Service aplica as regras de gestão de canais.
type Service struct {
	pool Pool
}

// NewService cria o serviço.
func NewService(pool Pool) *Service {
	return &Service{pool: pool}
}

// ChannelInfo são os dados necessários para cadastrar um canal.
type ChannelInfo struct {
	ID             int64
	Title          string
	Username       string
	InviteURL      string
	NewPackCaption string
	DefaultCaption string
}

// Create cadastra o canal com settings, legenda padrão, permissões e o botão
// inicial (título → invite).
func (s *Service) Create(ctx context.Context, info ChannelInfo, ownerID int64) error {
	if info.ID == 0 || ownerID == 0 {
		return fmt.Errorf("canal e dono são obrigatórios")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	repo := New(tx)
	if _, err := repo.q.GetChannelOwner(ctx, info.ID); err == nil {
		return fmt.Errorf("%w: canal %d", ErrConflict, info.ID)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}

	if err := repo.q.InsertChannel(ctx, channelsdb.InsertChannelParams{
		ID:        info.ID,
		Title:     info.Title,
		Username:  nullableText(info.Username),
		InviteUrl: nullableText(info.InviteURL),
		OwnerID:   ownerID,
	}); err != nil {
		return err
	}

	if err := repo.q.InsertChannelSettings(ctx, channelsdb.InsertChannelSettingsParams{
		ChannelID:      info.ID,
		NewPackCaption: nullableText(info.NewPackCaption),
	}); err != nil {
		return err
	}

	captionID, err := repo.q.InsertDefaultCaption(ctx, channelsdb.InsertDefaultCaptionParams{
		ChannelID: info.ID,
		Text:      info.DefaultCaption,
	})
	if err != nil {
		return err
	}
	if err := repo.q.InsertMessagePermissions(ctx, captionID); err != nil {
		return err
	}
	if err := repo.q.InsertButtonPermissions(ctx, captionID); err != nil {
		return err
	}
	if info.InviteURL != "" {
		if err := repo.q.InsertCaptionButton(ctx, channelsdb.InsertCaptionButtonParams{
			CaptionID: captionID,
			Label:     info.Title,
			Url:       info.InviteURL,
			Row:       0,
			Col:       0,
		}); err != nil {
			return err
		}
	}

	return tx.Commit(ctx)
}

// Transfer muda o dono do canal. Só o dono atual (ou um privilegiado) pode.
func (s *Service) Transfer(ctx context.Context, actorID, channelID, newOwnerID int64, privileged bool) error {
	if newOwnerID == 0 {
		return fmt.Errorf("novo dono é obrigatório")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	repo := New(tx)
	owner, err := repo.q.GetChannelOwner(ctx, channelID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if !privileged && owner != actorID {
		return ErrForbidden
	}

	rows, err := repo.q.UpdateChannelOwner(ctx, channelsdb.UpdateChannelOwnerParams{
		NewOwnerID:      newOwnerID,
		ChannelID:       channelID,
		ExpectedOwnerID: owner,
	})
	if err != nil {
		return err
	}
	if rows == 0 {
		return ErrConflict
	}
	return tx.Commit(ctx)
}

// Delete remove o canal e tudo em cascata. Só o dono atual (ou privilegiado).
func (s *Service) Delete(ctx context.Context, actorID, channelID int64, privileged bool) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	repo := New(tx)
	owner, err := repo.q.GetChannelOwner(ctx, channelID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if !privileged && owner != actorID {
		return ErrForbidden
	}

	rows, err := repo.q.DeleteChannel(ctx, channelsdb.DeleteChannelParams{
		ChannelID:       channelID,
		ExpectedOwnerID: owner,
	})
	if err != nil {
		return err
	}
	if rows == 0 {
		return ErrConflict
	}
	return tx.Commit(ctx)
}

// CountByOwner conta canais de um usuário.
func (s *Service) CountByOwner(ctx context.Context, ownerID int64) (int64, error) {
	return New(s.pool).q.CountChannelsByOwner(ctx, ownerID)
}

// ListByOwner lista os canais do usuário.
func (s *Service) ListByOwner(ctx context.Context, ownerID int64) ([]ChannelSummary, error) {
	return New(s.pool).ListByOwner(ctx, ownerID)
}

// ListSummaries lista os canais do usuário com dados para o dashboard.
func (s *Service) ListSummaries(ctx context.Context, ownerID int64) ([]Summary, error) {
	return New(s.pool).ListSummariesByOwner(ctx, ownerID)
}

// GetForOwner devolve o agregado somente se o ator for o dono.
func (s *Service) GetForOwner(ctx context.Context, actorID, channelID int64) (*channelpost.Channel, error) {
	ch, err := New(s.pool).GetChannel(ctx, channelID)
	if err != nil {
		return nil, err
	}
	if ch == nil {
		return nil, ErrNotFound
	}
	if ch.OwnerID != actorID {
		return nil, ErrForbidden
	}
	return ch, nil
}

// ButtonInput são os dados de um botão da legenda padrão.
type ButtonInput struct {
	Label string
	URL   string
	Style string
	Row   int
	Col   int
}

// ButtonPosition é a posição desejada de um botão no layout.
type ButtonPosition struct {
	ID  string
	Row int
	Col int
}

// CreateButton adiciona um botão à legenda padrão (somente dono).
func (s *Service) CreateButton(ctx context.Context, actorID, channelID int64, in ButtonInput) error {
	if _, err := s.GetForOwner(ctx, actorID, channelID); err != nil {
		return err
	}
	btn, err := normalizeButton(in)
	if err != nil {
		return err
	}
	return New(s.pool).CreateButton(ctx, channelID, btn)
}

// UpdateButton atualiza um botão da legenda padrão (somente dono).
func (s *Service) UpdateButton(ctx context.Context, actorID, channelID int64, buttonID string, in ButtonInput) error {
	if _, err := s.GetForOwner(ctx, actorID, channelID); err != nil {
		return err
	}
	btn, err := normalizeButton(in)
	if err != nil {
		return err
	}
	ok, err := New(s.pool).UpdateButton(ctx, channelID, buttonID, btn)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	return nil
}

// DeleteButton remove um botão da legenda padrão (somente dono).
func (s *Service) DeleteButton(ctx context.Context, actorID, channelID int64, buttonID string) error {
	if _, err := s.GetForOwner(ctx, actorID, channelID); err != nil {
		return err
	}
	ok, err := New(s.pool).DeleteButton(ctx, channelID, buttonID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	return nil
}

// UpdateButtonsLayout reposiciona botões da legenda padrão (somente dono).
func (s *Service) UpdateButtonsLayout(ctx context.Context, actorID, channelID int64, positions []ButtonPosition) error {
	if _, err := s.GetForOwner(ctx, actorID, channelID); err != nil {
		return err
	}
	repo := New(s.pool)
	for _, pos := range positions {
		ok, err := repo.UpdateButtonPosition(ctx, channelID, pos.ID, pos.Row, pos.Col)
		if err != nil {
			return err
		}
		if !ok {
			return ErrNotFound
		}
	}
	return nil
}

// UpdateMessagePermissions grava as permissões de mensagem (somente dono).
func (s *Service) UpdateMessagePermissions(ctx context.Context, actorID, channelID int64, perm channelpost.MessagePermissions) error {
	if _, err := s.GetForOwner(ctx, actorID, channelID); err != nil {
		return err
	}
	return New(s.pool).UpsertMessagePermissions(ctx, channelID, perm)
}

// UpdateButtonPermissions grava as permissões de botões (somente dono).
func (s *Service) UpdateButtonPermissions(ctx context.Context, actorID, channelID int64, perm channelpost.ButtonPermissions) error {
	if _, err := s.GetForOwner(ctx, actorID, channelID); err != nil {
		return err
	}
	return New(s.pool).UpsertButtonPermissions(ctx, channelID, perm)
}

func normalizeButton(in ButtonInput) (ButtonInput, error) {
	in.Label = strings.TrimSpace(in.Label)
	url := channelpost.NormalizeTelegramURL(strings.TrimSpace(in.URL))
	if in.Label == "" || !channelpost.IsValidButtonURL(url) {
		return ButtonInput{}, fmt.Errorf("%w: label e url válida são obrigatórios", ErrInvalidInput)
	}
	if in.Row < 0 || in.Col < 0 {
		return ButtonInput{}, fmt.Errorf("%w: row/col não podem ser negativos", ErrInvalidInput)
	}
	in.URL = url
	return in, nil
}

// UpdateCaption atualiza a legenda padrão somente para o dono.
func (s *Service) UpdateCaption(ctx context.Context, actorID, channelID int64, text string, linkPreview bool) error {
	if _, err := s.GetForOwner(ctx, actorID, channelID); err != nil {
		return err
	}
	return New(s.pool).UpdateDefaultCaption(ctx, channelID, text, linkPreview)
}

func nullableText(s string) pgtype.Text {
	return pgtype.Text{String: s, Valid: s != ""}
}
