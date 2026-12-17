package services

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/core/types"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
	"github.com/leirbagxis/FreddyBot/pkg/errors"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"gorm.io/gorm"
)

type CustomCaptionService struct {
	customCaptionRepo *repositories.CustomCaptionRepository
	channelRepo       *repositories.ChannelRepository
	cache             *cache.Service
}

func NewCustomCaptionService(customCaptionRepo *repositories.CustomCaptionRepository, channelRepo *repositories.ChannelRepository, cache *cache.Service) *CustomCaptionService {
	return &CustomCaptionService{
		customCaptionRepo: customCaptionRepo,
		channelRepo:       channelRepo,
		cache:             cache,
	}
}

func (s *CustomCaptionService) CreateCustomCaption(ctx context.Context, channelID int64, body types.CreateCustomCaptionRequest) (*models.CustomCaption, error) {
	if err := validateCode(body.Code); err != nil {
		return nil, err
	}
	if err := validateCaptionText(body.Caption); err != nil {
		return nil, err
	}
	if _, err := s.channelRepo.GetChannelByIDLight(ctx, channelID); err != nil {
		return nil, errors.ErrNotFound
	}
	newCaption := &models.CustomCaption{
		CaptionID:      uuid.NewString(),
		Code:           normalizeTriggerCode(body.Code),
		Caption:        body.Caption,
		LinkPreview:    body.LinkPreview,
		OwnerChannelID: channelID,
	}
	// Teto + código duplicado (case-insensitive) + criação na
	// mesma transação com lock por canal.
	err := s.customCaptionRepo.WithTransaction(ctx, func(tx *gorm.DB) error {
		if err := repositories.AdvisoryLock(tx, fmt.Sprintf("custom-captions:channel:%d", channelID)); err != nil {
			return err
		}
		var existing []models.CustomCaption
		if err := tx.Where("owner_channel_id = ?", channelID).Find(&existing).Error; err != nil {
			return err
		}
		if len(existing) >= maxCustomCaptionsPerChannel {
			return errors.BadRequest("Limite de legendas customizadas por canal atingido")
		}
		for _, cc := range existing {
			if strings.EqualFold(cc.Code, newCaption.Code) {
				return errors.BadRequest("Já existe legenda customizada com esse código neste canal")
			}
		}
		return tx.Create(newCaption).Error
	})
	if err != nil {
		return nil, appErrorOrInternal(err)
	}

	s.cache.InvalidateChannel(ctx, channelID)
	return newCaption, nil
}

func (s *CustomCaptionService) UpdateCustomCaption(ctx context.Context, channelID int64, captionID string, body types.CreateCustomCaptionRequest) (int64, error) {
	if err := validateCode(body.Code); err != nil {
		return 0, err
	}
	if err := validateCaptionText(body.Caption); err != nil {
		return 0, err
	}
	code := normalizeTriggerCode(body.Code)
	updates := map[string]interface{}{
		"code":         code,
		"caption":      body.Caption,
		"link_preview": body.LinkPreview,
		"updated_at":   time.Now(),
	}

	var rowsAffected int64
	err := s.customCaptionRepo.WithTransaction(ctx, func(tx *gorm.DB) error {
		if err := repositories.AdvisoryLock(tx, fmt.Sprintf("custom-captions:channel:%d", channelID)); err != nil {
			return err
		}
		var existing []models.CustomCaption
		if err := tx.Where("owner_channel_id = ? AND caption_id <> ?", channelID, captionID).Find(&existing).Error; err != nil {
			return err
		}
		for _, cc := range existing {
			if strings.EqualFold(cc.Code, code) {
				return errors.BadRequest("Já existe legenda customizada com esse código neste canal")
			}
		}
		res := tx.Model(&models.CustomCaption{}).
			Where("caption_id = ? AND owner_channel_id = ?", captionID, channelID).
			Updates(updates)
		rowsAffected = res.RowsAffected
		return res.Error
	})
	if err != nil {
		return 0, appErrorOrInternal(err)
	}

	if rowsAffected == 0 {
		return 0, errors.ErrNotFound
	}

	s.cache.InvalidateChannel(ctx, channelID)
	logger.BotCtx(ctx, "✅ Legenda customizada atualizada com sucesso: %s (Canal: %d)", captionID, channelID)

	return rowsAffected, nil
}

func (s *CustomCaptionService) ReplaceCustomCaptionsForChannel(ctx context.Context, channelID int64, captions []types.CustomCaptionSnapshot) error {
	if len(captions) > maxCustomCaptionsPerChannel {
		return errors.BadRequest("Limite de legendas customizadas por canal atingido")
	}
	seenCodes := map[string]bool{}
	for i := range captions {
		snap := &captions[i]
		if err := validateCode(snap.Code); err != nil {
			return err
		}
		snap.Code = normalizeTriggerCode(snap.Code)
		if seenCodes[snap.Code] {
			return errors.BadRequest("Código de legenda customizada repetido no snapshot")
		}
		seenCodes[snap.Code] = true
		if err := validateCaptionText(snap.Caption); err != nil {
			return err
		}
		if len(snap.Buttons) > maxButtonsPerCaption {
			return errors.BadRequest("Limite de botões por legenda atingido")
		}
		seenCells := map[[2]int]bool{}
		for j := range snap.Buttons {
			snap.Buttons[j].ButtonURL = normalizeButtonURL(snap.Buttons[j].ButtonURL)
			btn := snap.Buttons[j]
			if err := validateButtonFields(btn.NameButton, btn.ButtonURL, btn.Style); err != nil {
				return err
			}
			if btn.PositionX != nil && btn.PositionY != nil {
				if err := validateButtonCell(*btn.PositionX, *btn.PositionY); err != nil {
					return err
				}
				cell := [2]int{*btn.PositionX, *btn.PositionY}
				if seenCells[cell] {
					return errors.BadRequest("Dois botões na mesma posição da legenda")
				}
				seenCells[cell] = true
			}
		}
	}
	if err := s.customCaptionRepo.WithTransaction(ctx, func(tx *gorm.DB) error {
		if err := repositories.AdvisoryLock(tx, fmt.Sprintf("custom-captions:channel:%d", channelID)); err != nil {
			return err
		}
		if err := tx.Where("owner_caption_id IN (SELECT caption_id FROM custom_captions WHERE owner_channel_id = ?)", channelID).
			Delete(&models.CustomCaptionButton{}).Error; err != nil {
			return err
		}
		if err := tx.Where("owner_channel_id = ?", channelID).
			Delete(&models.CustomCaption{}).Error; err != nil {
			return err
		}
		for _, snap := range captions {
			captionID := uuid.NewString()
			caption := &models.CustomCaption{
				CaptionID:      captionID,
				Code:           snap.Code,
				Caption:        snap.Caption,
				LinkPreview:    snap.LinkPreview,
				OwnerChannelID: channelID,
			}
			if err := tx.Create(caption).Error; err != nil {
				return err
			}
			for i, btn := range snap.Buttons {
				// Grade do snapshot preservada; legado sem posição
				// cai na ordem sequencial (um por linha).
				posX, posY := 0, i
				if btn.PositionX != nil && btn.PositionY != nil {
					posX, posY = *btn.PositionX, *btn.PositionY
				}
				button := &models.CustomCaptionButton{
					ButtonID:       uuid.NewString(),
					NameButton:     btn.NameButton,
					ButtonURL:      btn.ButtonURL,
					Style:          btn.Style,
					PositionX:      posX,
					PositionY:      posY,
					OwnerCaptionID: captionID,
				}
				if err := tx.Create(button).Error; err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		return errors.Internal(err)
	}

	s.cache.InvalidateChannel(ctx, channelID)
	return nil
}

func (s *CustomCaptionService) DeleteCustomCaption(ctx context.Context, channelID int64, captionID string) error {
	rowsAffected, err := s.customCaptionRepo.DeleteCustomCaption(ctx, channelID, captionID)
	if err != nil {
		return errors.Internal(err)
	}

	if rowsAffected == 0 {
		return errors.ErrNotFound
	}

	s.cache.InvalidateChannel(ctx, channelID)
	return nil
}
