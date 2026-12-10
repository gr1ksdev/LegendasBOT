// Package accounts gerencia contas Telegram conectadas via MTProto, com
// sessões sempre criptografadas em repouso.
package accounts

import (
	"context"
	"database/sql"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	accountsdb "github.com/leirbagxis/FreddyBot/v3/internal/domains/accounts/db"
	"github.com/leirbagxis/FreddyBot/v3/internal/platform/crypto"
)

// ConnectedAccount é a conta pessoal do usuário conectada ao bot.
type ConnectedAccount struct {
	ID             string
	UserID         int64
	TelegramUserID int64
	Username       string
	FirstName      string
	Status         string
}

// AdminAccount é a conta gerenciada pelo administrador.
type AdminAccount struct {
	ID             string
	TelegramUserID int64
	Username       string
	Phone          string
	Enabled        bool
}

// Repository persiste contas com sessões criptografadas em repouso.
type Repository struct {
	q      *accountsdb.Queries
	cipher *crypto.Cipher
}

// NewRepository cria o repositório.
func NewRepository(dbtx accountsdb.DBTX, cipher *crypto.Cipher) (*Repository, error) {
	if cipher == nil {
		return nil, errors.New("cipher obrigatório")
	}
	return &Repository{q: accountsdb.New(dbtx), cipher: cipher}, nil
}

// SaveSession criptografa e grava a sessão MTProto da conta do usuário.
func (r *Repository) SaveSession(ctx context.Context, acc ConnectedAccount, session []byte) (*ConnectedAccount, error) {
	if len(session) == 0 {
		return nil, errors.New("sessão vazia")
	}

	enc, err := r.cipher.Encrypt(session)
	if err != nil {
		return nil, err
	}

	id := uuid.New()
	if acc.ID != "" {
		if id, err = uuid.Parse(acc.ID); err != nil {
			return nil, err
		}
	}

	row, err := r.q.UpsertConnectedAccount(ctx, accountsdb.UpsertConnectedAccountParams{
		ID:             id,
		UserID:         acc.UserID,
		TelegramUserID: acc.TelegramUserID,
		Username:       nullText(acc.Username),
		FirstName:      nullText(acc.FirstName),
		Session:        enc,
	})
	if err != nil {
		return nil, err
	}

	return &ConnectedAccount{
		ID:             row.ID.String(),
		UserID:         row.UserID,
		TelegramUserID: row.TelegramUserID,
		Username:       row.Username.String,
		FirstName:      row.FirstName.String,
		Status:         row.Status,
	}, nil
}

// LoadSession devolve a sessão descriptografada (nil quando não há conta).
func (r *Repository) LoadSession(ctx context.Context, userID int64) ([]byte, *ConnectedAccount, error) {
	row, err := r.q.GetConnectedAccount(ctx, userID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, nil
		}
		return nil, nil, err
	}

	session, err := r.cipher.Decrypt(row.Session)
	if err != nil {
		return nil, nil, err
	}

	return session, &ConnectedAccount{
		ID:             row.ID.String(),
		UserID:         row.UserID,
		TelegramUserID: row.TelegramUserID,
		Username:       row.Username.String,
		FirstName:      row.FirstName.String,
		Status:         row.Status,
	}, nil
}

// SessionAndID devolve a sessão descriptografada e o ID da conta (porta do
// executor MTProto). Retorna (nil, "", nil) quando não há conta.
func (r *Repository) SessionAndID(ctx context.Context, userID int64) ([]byte, string, error) {
	session, acc, err := r.LoadSession(ctx, userID)
	if acc == nil {
		return nil, "", err
	}
	return session, acc.ID, err
}

// HasActiveAccount informa se o usuário tem conta conectada ativa (sem
// descriptografar a sessão).
func (r *Repository) HasActiveAccount(ctx context.Context, userID int64) bool {
	_, err := r.q.GetConnectedAccount(ctx, userID)
	return err == nil
}

// Delete remove a conta do usuário.
func (r *Repository) Delete(ctx context.Context, userID int64) (bool, error) {
	n, err := r.q.DeleteConnectedAccount(ctx, userID)
	return n > 0, err
}

// SaveAdminSession criptografa e grava a sessão da conta admin.
func (r *Repository) SaveAdminSession(ctx context.Context, acc AdminAccount, session []byte) (*AdminAccount, error) {
	if len(session) == 0 {
		return nil, errors.New("sessão vazia")
	}

	enc, err := r.cipher.Encrypt(session)
	if err != nil {
		return nil, err
	}

	id := uuid.New()
	if acc.ID != "" {
		if id, err = uuid.Parse(acc.ID); err != nil {
			return nil, err
		}
	}

	saved, err := r.q.InsertAdminAccount(ctx, accountsdb.InsertAdminAccountParams{
		ID:             id,
		TelegramUserID: acc.TelegramUserID,
		Username:       nullText(acc.Username),
		Phone:          nullText(acc.Phone),
		Session:        enc,
	})
	if err != nil {
		return nil, err
	}

	acc.ID = saved.String()
	return &acc, nil
}

// AdminSession devolve a sessão descriptografada da conta admin habilitada
// mais recente (nil quando não existe).
func (r *Repository) AdminSession(ctx context.Context) ([]byte, string, error) {
	row, err := r.q.GetEnabledAdminSession(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, "", nil
		}
		return nil, "", err
	}

	session, err := r.cipher.Decrypt(row.Session)
	if err != nil {
		return nil, "", err
	}
	return session, row.ID.String(), nil
}

// ListAdminAccounts lista as contas admin (sem expor sessões).
func (r *Repository) ListAdminAccounts(ctx context.Context) ([]AdminAccount, error) {
	rows, err := r.q.ListAdminAccounts(ctx)
	if err != nil {
		return nil, err
	}

	out := make([]AdminAccount, 0, len(rows))
	for _, row := range rows {
		out = append(out, AdminAccount{
			ID:             row.ID.String(),
			TelegramUserID: row.TelegramUserID,
			Username:       row.Username.String,
			Phone:          row.Phone.String,
			Enabled:        row.Enabled,
		})
	}
	return out, nil
}

// ToggleAdminAccount habilita/desabilita a conta admin.
func (r *Repository) ToggleAdminAccount(ctx context.Context, id string) error {
	uid, err := uuid.Parse(id)
	if err != nil {
		return err
	}
	return r.q.ToggleAdminAccount(ctx, uid)
}

// DeleteAdminAccount remove a conta admin.
func (r *Repository) DeleteAdminAccount(ctx context.Context, id string) (bool, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return false, nil
	}
	n, err := r.q.DeleteAdminAccount(ctx, uid)
	return n > 0, err
}

func nullText(s string) pgtype.Text {
	return pgtype.Text{String: s, Valid: s != ""}
}
