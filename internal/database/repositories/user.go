package repositories

import (
	"context"

	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type UserRepository struct {
	db *gorm.DB
}

func NewUserRepository(db *gorm.DB) *UserRepository {
	return &UserRepository{db: db}
}

func (r *UserRepository) UpsertUser(ctx context.Context, user *models.User) error {
	// last_name/photo_url só atualizam quando vêm preenchidos: o
	// middleware do bot (sem foto) e logins sem photo_url não apagam
	// o que um login anterior gravou.
	updates := map[string]interface{}{
		"first_name": clause.Column{Table: "excluded", Name: "first_name"},
		"username":   clause.Column{Table: "excluded", Name: "username"},
		"updated_at": clause.Column{Table: "excluded", Name: "updated_at"},
		// broadcast_unreachable_at NÃO limpa aqui: UpsertUser roda
		// em login na dashboard, evento de canal (MyChatMember) e
		// cadastro por terceiro — nenhum prova que o usuário
		// desbloqueou o bot. Só interação privada com o bot ou
		// entrega direta limpa (AdminPanelService).
	}
	if user.LastName != "" {
		updates["last_name"] = clause.Column{Table: "excluded", Name: "last_name"}
	}
	if user.PhotoURL != "" {
		updates["photo_url"] = clause.Column{Table: "excluded", Name: "photo_url"}
	}
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}},
		DoUpdates: clause.Assignments(updates),
	}).Create(user).Error
}

func (r *UserRepository) GetAllUsersPaginated(ctx context.Context, limit, offset int) ([]models.User, int64, error) {
	var users []models.User
	var total int64

	db := r.db.WithContext(ctx).Model(&models.User{})
	if err := db.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	if err := db.Limit(limit).Offset(offset).Order("created_at DESC").Find(&users).Error; err != nil {
		return nil, 0, err
	}

	return users, total, nil
}

func (r *UserRepository) GetAllUsers(ctx context.Context) ([]models.User, error) {
	var users []models.User
	err := r.db.WithContext(ctx).Order("created_at DESC").Find(&users).Error
	return users, err
}

func (r *UserRepository) GetAllUsersWithChannels(ctx context.Context) ([]models.User, error) {
	var users []models.User
	err := r.db.WithContext(ctx).Preload("Channels").Order("created_at DESC").Find(&users).Error
	return users, err
}

func (r *UserRepository) GetUserById(ctx context.Context, userID int64) (*models.User, error) {
	var user models.User
	err := r.db.WithContext(ctx).Where("user_id = ?", userID).First(&user).Error
	return &user, err
}

func (r *UserRepository) GetUserByUsername(ctx context.Context, username string) (*models.User, error) {
	var user models.User
	err := r.db.WithContext(ctx).Where("username = ?", username).First(&user).Error
	return &user, err
}

// UpdateUserAdmin alterna is_admin atomicamente (UPDATE ... NOT) e
// incrementa token_version: mudar privilégio revoga os JWTs emitidos
// antes, sem janela de read-modify-write entre toggles concorrentes.
func (r *UserRepository) UpdateUserAdmin(ctx context.Context, userID int64) (bool, error) {
	return r.toggleUserFlag(ctx, userID, "is_admin")
}

// BumpTokenVersion revoga todos os JWTs do usuário (logout). Retorna a
// nova versão; usuário inexistente é ErrRecordNotFound.
func (r *UserRepository) BumpTokenVersion(ctx context.Context, userID int64) (int64, error) {
	var version int64
	err := r.db.WithContext(ctx).Raw(
		"UPDATE users SET token_version = token_version + 1, updated_at = CURRENT_TIMESTAMP WHERE user_id = ? RETURNING token_version",
		userID).Scan(&version).Error
	if err != nil {
		return 0, err
	}
	if version == 0 {
		return 0, gorm.ErrRecordNotFound
	}
	return version, nil
}

func (r *UserRepository) toggleUserFlag(ctx context.Context, userID int64, column string) (bool, error) {
	// column é literal interno ("is_admin"/"is_blacklisted"), nunca entrada.
	var value bool
	err := r.db.WithContext(ctx).Raw(
		"UPDATE users SET "+column+" = NOT "+column+", token_version = token_version + 1, updated_at = CURRENT_TIMESTAMP WHERE user_id = ? RETURNING "+column,
		userID).Scan(&value).Error
	if err != nil {
		return false, err
	}
	// Scan de RETURNING vazio não é erro no GORM: confere existência.
	var count int64
	if err := r.db.WithContext(ctx).Model(&models.User{}).Where("user_id = ?", userID).Count(&count).Error; err != nil {
		return false, err
	}
	if count == 0 {
		return false, gorm.ErrRecordNotFound
	}
	return value, nil
}

// UpdateUserBlacklist alterna is_blacklisted atomicamente e revoga os
// JWTs do usuário (token_version+1) nos dois sentidos.
func (r *UserRepository) UpdateUserBlacklist(ctx context.Context, userID int64) (bool, error) {
	return r.toggleUserFlag(ctx, userID, "is_blacklisted")
}
