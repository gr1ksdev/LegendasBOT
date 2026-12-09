package users

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jackc/pgx/v5/pgtype"

	usersdb "github.com/leirbagxis/FreddyBot/v3/internal/domains/users/db"
)

// Repository persiste usuários via sqlc.
type Repository struct {
	q *usersdb.Queries
}

// New cria o repositório.
func New(dbtx usersdb.DBTX) *Repository {
	return &Repository{q: usersdb.New(dbtx)}
}

// Get retorna o usuário ou nil quando não existe.
func (r *Repository) Get(ctx context.Context, id int64) (*User, error) {
	row, err := r.q.GetUser(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	u := fromRow(row)
	return &u, nil
}

// Upsert salva/atualiza o perfil do Telegram preservando flags
// (admin/blacklist/contributor).
func (r *Repository) Upsert(ctx context.Context, p TelegramProfile) (*User, error) {
	row, err := r.q.UpsertUser(ctx, usersdb.UpsertUserParams{
		UserID:       p.ID,
		FirstName:    p.FirstName,
		LastName:     nullable(p.LastName),
		Username:     nullable(p.Username),
		LanguageCode: nullable(p.LanguageCode),
	})
	if err != nil {
		return nil, err
	}
	u := fromRow(row)
	return &u, nil
}

// SetAdmin promove/remove admin.
func (r *Repository) SetAdmin(ctx context.Context, id int64, admin bool) error {
	return r.q.SetUserAdmin(ctx, usersdb.SetUserAdminParams{UserID: id, IsAdmin: admin})
}

// SetBlacklisted bloqueia/desbloqueia o usuário.
func (r *Repository) SetBlacklisted(ctx context.Context, id int64, blacklisted bool) error {
	return r.q.SetUserBlacklisted(ctx, usersdb.SetUserBlacklistedParams{UserID: id, IsBlacklisted: blacklisted})
}

func fromRow(row usersdb.User) User {
	return User{
		ID:            row.UserID,
		FirstName:     row.FirstName,
		LastName:      row.LastName.String,
		Username:      row.Username.String,
		LanguageCode:  row.LanguageCode.String,
		IsAdmin:       row.IsAdmin,
		IsBlacklisted: row.IsBlacklisted,
		IsContributor: row.IsContributor,
		CreatedAt:     row.CreatedAt.Time,
		UpdatedAt:     row.UpdatedAt.Time,
	}
}

func nullable(s string) pgtype.Text {
	return pgtype.Text{String: s, Valid: s != ""}
}
