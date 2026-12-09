package postbuilder

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	postbuilderdb "github.com/leirbagxis/FreddyBot/v3/internal/domains/postbuilder/db"
)

// TemplateRepository persiste templates no Postgres via sqlc.
type TemplateRepository struct {
	q *postbuilderdb.Queries
}

// NewTemplateRepository cria o repositório.
func NewTemplateRepository(dbtx postbuilderdb.DBTX) *TemplateRepository {
	return &TemplateRepository{q: postbuilderdb.New(dbtx)}
}

var _ TemplateStore = (*TemplateRepository)(nil)

// Save grava (ou atualiza, se o usuário for o dono) o template.
func (r *TemplateRepository) Save(ctx context.Context, userID int64, tpl *Template) (*Template, error) {
	id, err := uuid.Parse(tpl.ID)
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(tpl.Post)
	if err != nil {
		return nil, err
	}

	savedID, err := r.q.SavePostTemplate(ctx, postbuilderdb.SavePostTemplateParams{
		ID:      id,
		UserID:  userID,
		Name:    tpl.Name,
		Payload: payload,
	})
	if err != nil {
		return nil, err
	}

	tpl.ID = savedID.String()
	tpl.UserID = userID
	return tpl, nil
}

// List lista os templates do usuário (mais recentes primeiro).
func (r *TemplateRepository) List(ctx context.Context, userID int64) ([]Template, error) {
	rows, err := r.q.ListPostTemplatesByUser(ctx, userID)
	if err != nil {
		return nil, err
	}

	out := make([]Template, 0, len(rows))
	for _, row := range rows {
		out = append(out, Template{
			ID:        row.ID.String(),
			UserID:    userID,
			Name:      row.Name,
			UpdatedAt: row.UpdatedAt.Time,
		})
	}
	return out, nil
}

// Get devolve nil quando o template não existe.
func (r *TemplateRepository) Get(ctx context.Context, id string) (*Template, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return nil, ErrTemplateNotFound
	}

	row, err := r.q.GetPostTemplate(ctx, uid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}

	var post Post
	if err := json.Unmarshal(row.Payload, &post); err != nil {
		return nil, err
	}
	return &Template{ID: row.ID.String(), UserID: row.UserID, Name: row.Name, Post: post}, nil
}

// Delete remove o template do usuário e informa se algo foi apagado.
func (r *TemplateRepository) Delete(ctx context.Context, userID int64, id string) (bool, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return false, nil
	}
	rows, err := r.q.DeletePostTemplate(ctx, postbuilderdb.DeletePostTemplateParams{ID: uid, UserID: userID})
	if err != nil {
		return false, err
	}
	return rows > 0, nil
}
