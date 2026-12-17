package services

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/core/types"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
	"github.com/leirbagxis/FreddyBot/pkg/errors"
	"gorm.io/gorm"
)

type UserCaptionTemplateService struct {
	repo *repositories.UserCaptionTemplateRepository
}

func NewUserCaptionTemplateService(repo *repositories.UserCaptionTemplateRepository) *UserCaptionTemplateService {
	return &UserCaptionTemplateService{repo: repo}
}

func (s *UserCaptionTemplateService) Create(ctx context.Context, userID int64, code, caption, reactions string) (*models.UserCaptionTemplate, error) {
	if err := validateCode(code); err != nil {
		return nil, err
	}
	if err := validateCaptionText(caption); err != nil {
		return nil, err
	}
	canonicalReactions, err := validateReactionsList(reactions)
	if err != nil {
		return nil, err
	}
	tpl := &models.UserCaptionTemplate{
		ID:        fmt.Sprintf("uct_%d_%d", time.Now().UnixNano(), userID),
		UserID:    userID,
		Code:      normalizeTriggerCode(code),
		Caption:   caption,
		Reactions: canonicalReactions,
	}
	// Teto + duplicado case-insensitive + criação atômicos.
	err = s.repo.WithTransaction(ctx, func(tx *gorm.DB) error {
		if err := repositories.AdvisoryLock(tx, fmt.Sprintf("caption-templates:user:%d", userID)); err != nil {
			return err
		}
		var existing []models.UserCaptionTemplate
		if err := tx.Where("user_id = ?", userID).Find(&existing).Error; err != nil {
			return err
		}
		if len(existing) >= maxCaptionTemplatesPerUser {
			return errors.BadRequest("Limite de templates por usuário atingido")
		}
		for _, other := range existing {
			if strings.EqualFold(other.Code, tpl.Code) {
				return errors.BadRequest("Já existe template com esse código")
			}
		}
		return tx.Create(tpl).Error
	})
	if err != nil {
		return nil, appErrorOrInternal(err)
	}
	return tpl, nil
}

func (s *UserCaptionTemplateService) List(ctx context.Context, userID int64) ([]models.UserCaptionTemplate, error) {
	return s.repo.ListByUser(ctx, userID)
}

func (s *UserCaptionTemplateService) GetByID(ctx context.Context, id string) (*models.UserCaptionTemplate, error) {
	tpl, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, errors.ErrNotFound
	}
	return tpl, nil
}

func (s *UserCaptionTemplateService) GetByUserAndCode(ctx context.Context, userID int64, code string) (*models.UserCaptionTemplate, error) {
	normalized := normalizeTriggerCode(code)
	tpl, err := s.repo.GetByUserAndCode(ctx, userID, normalized)
	if err == nil {
		return tpl, nil
	}
	// Fallback p/ linha legada com caixa acentuada (LOWER do banco
	// nem sempre dobra acento): compara EqualFold na lista do dono.
	templates, listErr := s.repo.ListByUser(ctx, userID)
	if listErr != nil {
		return nil, nil // not found is not an error here — caller falls back
	}
	for i := range templates {
		if strings.EqualFold(templates[i].Code, normalized) {
			return &templates[i], nil
		}
	}
	return nil, nil
}

func (s *UserCaptionTemplateService) Update(ctx context.Context, userID int64, id, code, caption, reactions string) error {
	if err := validateCode(code); err != nil {
		return err
	}
	if err := validateCaptionText(caption); err != nil {
		return err
	}
	canonicalReactions, err := validateReactionsList(reactions)
	if err != nil {
		return err
	}
	tpl, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return errors.ErrNotFound
	}
	if tpl.UserID != userID {
		return errors.ErrNotFound // alheio = 404 (sem oráculo)
	}
	normalized := normalizeTriggerCode(code)
	err = s.repo.WithTransaction(ctx, func(tx *gorm.DB) error {
		if err := repositories.AdvisoryLock(tx, fmt.Sprintf("caption-templates:user:%d", userID)); err != nil {
			return err
		}
		var existing []models.UserCaptionTemplate
		if err := tx.Where("user_id = ? AND id <> ?", userID, id).Find(&existing).Error; err != nil {
			return err
		}
		for _, other := range existing {
			if strings.EqualFold(other.Code, normalized) {
				return errors.BadRequest("Já existe template com esse código")
			}
		}
		res := tx.Model(&models.UserCaptionTemplate{}).Where("id = ? AND user_id = ?", id, userID).
			Updates(map[string]interface{}{
				"code":       normalized,
				"caption":    caption,
				"reactions":  canonicalReactions,
				"updated_at": time.Now(),
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return errors.ErrNotFound
		}
		return nil
	})
	if err != nil {
		return appErrorOrInternal(err)
	}
	return nil
}

func (s *UserCaptionTemplateService) UpdateLayout(ctx context.Context, userID int64, id string, layout [][]types.ButtonLayoutItem) error {
	if layoutButtonCount(layout) > maxButtonsPerTemplate {
		return errors.BadRequest("Layout com botões demais")
	}
	tpl, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return errors.ErrNotFound
	}
	if tpl.UserID != userID {
		return errors.ErrNotFound // alheio = 404 (sem oráculo)
	}

	// Posições exatas x/y (buracos na grade preservados), igual
	// aos botões do canal e da legenda customizada.
	positions, err := layoutPositions(layout)
	if err != nil {
		return err
	}
	err = s.repo.WithTransaction(ctx, func(tx *gorm.DB) error {
		if err := repositories.AdvisoryLock(tx, fmt.Sprintf("layout:template:%s", id)); err != nil {
			return err
		}
		var existing []models.UserCaptionTemplateButton
		if err := tx.Where("owner_template_id = ?", id).Find(&existing).Error; err != nil {
			return err
		}
		cells := make(map[string][2]int, len(existing))
		for _, b := range existing {
			cells[b.ButtonID] = [2]int{b.PositionX, b.PositionY}
		}
		layoutPositions := make([]repositories.LayoutPosition, len(positions))
		for i, btn := range positions {
			layoutPositions[i] = repositories.LayoutPosition{ID: btn.ID, X: btn.X, Y: btn.Y}
		}
		return repositories.ApplyLayout(tx, &models.UserCaptionTemplateButton{}, "owner_template_id", id, layoutPositions, cells)
	})
	if err != nil {
		return layoutError(err)
	}
	return nil
}

func (s *UserCaptionTemplateService) Delete(ctx context.Context, id string, userID int64) error {
	tpl, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return errors.ErrNotFound
	}
	if tpl.UserID != userID {
		return errors.ErrNotFound // alheio = 404 (sem oráculo)
	}
	return s.repo.Delete(ctx, id, userID)
}

func (s *UserCaptionTemplateService) CreateButton(ctx context.Context, input types.UserCaptionTemplateButtonInput) (*models.UserCaptionTemplateButton, error) {
	input.ButtonURL = normalizeButtonURL(input.ButtonURL)
	if err := validateButtonFields(input.NameButton, input.ButtonURL, input.Style); err != nil {
		return nil, err
	}
	if err := validateButtonCell(input.PositionX, input.PositionY); err != nil {
		return nil, err
	}
	button := &models.UserCaptionTemplateButton{
		ButtonID:        input.ButtonID,
		NameButton:      input.NameButton,
		ButtonURL:       input.ButtonURL,
		Style:           input.Style,
		PositionX:       input.PositionX,
		PositionY:       input.PositionY,
		OwnerTemplateID: input.OwnerTemplateID,
	}
	err := s.repo.WithTransaction(ctx, func(tx *gorm.DB) error {
		if err := repositories.AdvisoryLock(tx, fmt.Sprintf("buttons:template:%s", input.OwnerTemplateID)); err != nil {
			return err
		}
		var existing []models.UserCaptionTemplateButton
		if err := tx.Where("owner_template_id = ?", input.OwnerTemplateID).Find(&existing).Error; err != nil {
			return err
		}
		if len(existing) >= maxButtonsPerTemplate {
			return errors.BadRequest("Limite de botões por template atingido")
		}
		// Célula duplicada quebrava a grade (dois botões na mesma
		// posição, um some na renderização): recusa dentro do
		// mesmo lock da criação.
		for _, other := range existing {
			if other.PositionX == input.PositionX && other.PositionY == input.PositionY {
				return errors.New(409, "Já existe botão nesta posição do template")
			}
		}
		return tx.Create(button).Error
	})
	if err != nil {
		return nil, appErrorOrInternal(err)
	}
	return button, nil
}

func (s *UserCaptionTemplateService) UpdateButton(ctx context.Context, templateID, buttonID, name, url, style string) error {
	url = normalizeButtonURL(url)
	if err := validateButtonFields(name, url, style); err != nil {
		return err
	}
	err := s.repo.WithTransaction(ctx, func(tx *gorm.DB) error {
		updates := map[string]interface{}{
			"name_button": name,
			"button_url":  url,
		}
		if style != "" {
			updates["style"] = style
		}
		res := tx.Model(&models.UserCaptionTemplateButton{}).
			Where("button_id = ? AND owner_template_id = ?", buttonID, templateID).
			Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return errors.ErrNotFound
		}
		return nil
	})
	if err != nil {
		return appErrorOrInternal(err)
	}
	return nil
}

func (s *UserCaptionTemplateService) DeleteButton(ctx context.Context, templateID, buttonID string) error {
	err := s.repo.WithTransaction(ctx, func(tx *gorm.DB) error {
		res := tx.Where("button_id = ? AND owner_template_id = ?", buttonID, templateID).
			Delete(&models.UserCaptionTemplateButton{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return errors.ErrNotFound
		}
		return nil
	})
	if err != nil {
		return appErrorOrInternal(err)
	}
	return nil
}
