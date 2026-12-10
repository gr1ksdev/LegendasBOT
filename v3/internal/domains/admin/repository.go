package admin

import (
	"context"
	"database/sql"
	"errors"

	admindb "github.com/leirbagxis/FreddyBot/v3/internal/domains/admin/db"
)

// Repository implementa Store sobre o Postgres via sqlc.
type Repository struct {
	q *admindb.Queries
}

// NewRepository cria o repositório.
func NewRepository(dbtx admindb.DBTX) *Repository {
	return &Repository{q: admindb.New(dbtx)}
}

var _ Store = (*Repository)(nil)

// ListUsers lista usuários paginados.
func (r *Repository) ListUsers(ctx context.Context, limit, offset int) ([]UserSummary, error) {
	rows, err := r.q.ListUsersAdmin(ctx, admindb.ListUsersAdminParams{Limit: int32(limit), Offset: int32(offset)})
	if err != nil {
		return nil, err
	}

	out := make([]UserSummary, 0, len(rows))
	for _, row := range rows {
		out = append(out, UserSummary{
			ID:            row.UserID,
			FirstName:     row.FirstName,
			Username:      row.Username.String,
			IsAdmin:       row.IsAdmin,
			IsBlacklisted: row.IsBlacklisted,
			CreatedAt:     row.CreatedAt.Time,
		})
	}
	return out, nil
}

// CountUsers conta os usuários.
func (r *Repository) CountUsers(ctx context.Context) (int64, error) {
	return r.q.CountUsersAdmin(ctx)
}

// GetUser devolve nil quando não existe.
func (r *Repository) GetUser(ctx context.Context, userID int64) (*UserSummary, error) {
	row, err := r.q.GetUserAdmin(ctx, userID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &UserSummary{
		ID:            row.UserID,
		FirstName:     row.FirstName,
		Username:      row.Username.String,
		IsAdmin:       row.IsAdmin,
		IsBlacklisted: row.IsBlacklisted,
		IsContributor: row.IsContributor,
		CreatedAt:     row.CreatedAt.Time,
	}, nil
}

// ListChannels lista canais paginados com nome do dono.
func (r *Repository) ListChannels(ctx context.Context, limit, offset int) ([]ChannelSummary, error) {
	rows, err := r.q.ListChannelsAdmin(ctx, admindb.ListChannelsAdminParams{Limit: int32(limit), Offset: int32(offset)})
	if err != nil {
		return nil, err
	}

	out := make([]ChannelSummary, 0, len(rows))
	for _, row := range rows {
		out = append(out, ChannelSummary{
			ID:        row.ID,
			Title:     row.Title,
			OwnerID:   row.OwnerID,
			OwnerName: row.OwnerName.String,
			CreatedAt: row.CreatedAt.Time,
		})
	}
	return out, nil
}

// CountChannels conta os canais.
func (r *Repository) CountChannels(ctx context.Context) (int64, error) {
	return r.q.CountChannelsAdmin(ctx)
}

// ListSettings lista as configurações globais.
func (r *Repository) ListSettings(ctx context.Context) ([]Setting, error) {
	rows, err := r.q.ListServerSettings(ctx)
	if err != nil {
		return nil, err
	}

	out := make([]Setting, 0, len(rows))
	for _, row := range rows {
		out = append(out, Setting{Key: row.Key, Value: row.Value, UpdatedAt: row.UpdatedAt.Time})
	}
	return out, nil
}

// UpsertSetting grava uma configuração.
func (r *Repository) UpsertSetting(ctx context.Context, key, value string) error {
	return r.q.UpsertServerSetting(ctx, admindb.UpsertServerSettingParams{Key: key, Column2: []byte(value)})
}

// DeleteSetting remove uma configuração.
func (r *Repository) DeleteSetting(ctx context.Context, key string) (bool, error) {
	n, err := r.q.DeleteServerSetting(ctx, key)
	return n > 0, err
}
