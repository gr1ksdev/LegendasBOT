package services

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/core/types"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
	"github.com/leirbagxis/FreddyBot/internal/utils"
	"github.com/leirbagxis/FreddyBot/pkg/errors"
	"gorm.io/gorm"
)

type ButtonService struct {
	buttonRepo        *repositories.ButtonRepository
	channelRepo       *repositories.ChannelRepository
	customCaptionRepo *repositories.CustomCaptionRepository
	cache             *cache.Service
}

func NewButtonService(
	buttonRepo *repositories.ButtonRepository,
	channelRepo *repositories.ChannelRepository,
	customCaptionRepo *repositories.CustomCaptionRepository,
	cache *cache.Service,
) *ButtonService {
	return &ButtonService{
		buttonRepo:        buttonRepo,
		channelRepo:       channelRepo,
		customCaptionRepo: customCaptionRepo,
		cache:             cache,
	}
}

// --- BOTÕES DE CANAL (DEFAULT) ---

func (s *ButtonService) CreateButton(ctx context.Context, channelID int64, buttonData types.ButtonCreateRequest) (*models.Button, error) {
	buttonData.ButtonURL = normalizeButtonURL(buttonData.ButtonURL)
	if err := s.validateButtonData(buttonData); err != nil {
		return nil, err
	}

	if _, err := s.channelRepo.GetChannelByIDLight(ctx, channelID); err != nil {
		return nil, errors.ErrNotFound
	}
	// Teto + posição + criação na mesma transação com lock por
	// canal: count-then-create solto estourava o teto e duplicava
	// célula sob concorrência.
	newButton := &models.Button{
		ButtonID:       uuid.NewString(),
		OwnerChannelID: channelID,
		NameButton:     buttonData.NameButton,
		ButtonURL:      buttonData.ButtonURL,
		Style:          buttonData.Style,
	}
	err := s.buttonRepo.WithTransaction(ctx, func(tx *gorm.DB) error {
		if err := repositories.AdvisoryLock(tx, fmt.Sprintf("buttons:channel:%d", channelID)); err != nil {
			return err
		}
		var existing []models.Button
		if err := tx.Where("owner_channel_id = ?", channelID).Find(&existing).Error; err != nil {
			return err
		}
		if len(existing) >= maxButtonsPerChannel {
			return errors.BadRequest("Limite de botões por canal atingido")
		}
		position := s.getGridPosition(existing, -1)
		newButton.PositionX = position.X
		newButton.PositionY = position.Y
		return tx.Create(newButton).Error
	})
	if err != nil {
		return nil, appErrorOrInternal(err)
	}

	s.cache.InvalidateChannel(ctx, channelID)
	return newButton, nil
}

func (s *ButtonService) UpdateButton(ctx context.Context, channelID int64, buttonID string, buttonData types.ButtonCreateRequest) (int64, error) {
	buttonData.ButtonURL = normalizeButtonURL(buttonData.ButtonURL)
	if err := s.validateButtonData(buttonData); err != nil {
		return 0, err
	}

	rowsAffected, err := s.buttonRepo.UpdateButton(ctx, channelID, buttonID, buttonData.NameButton, buttonData.ButtonURL, buttonData.Style)
	if err != nil {
		return 0, errors.Internal(err)
	}

	if rowsAffected > 0 {
		s.cache.InvalidateChannel(ctx, channelID)
	}

	return rowsAffected, nil
}

func (s *ButtonService) DeleteButton(ctx context.Context, channelID int64, buttonID string) (int64, error) {
	rowsAffected, err := s.buttonRepo.DeleteButton(ctx, channelID, buttonID)
	if err != nil {
		return 0, errors.Internal(err)
	}

	if rowsAffected > 0 {
		s.cache.InvalidateChannel(ctx, channelID)
	}

	return rowsAffected, nil
}

func (s *ButtonService) UpdateButtonsLayout(ctx context.Context, channelID int64, layoutData types.UpdateLayoutRequest) (int, error) {
	if layoutButtonCount(layoutData.Layout) > maxButtonsPerChannel {
		return 0, errors.BadRequest("Layout com botões demais")
	}
	channel, err := s.channelRepo.GetChannelByIDLight(ctx, channelID)
	if err != nil {
		return 0, errors.ErrNotFound
	}

	buttonsToUpdate, err := layoutPositions(layoutData.Layout)
	if err != nil {
		return 0, err
	}

	err = s.buttonRepo.UpdateButtonsLayout(ctx, channelID, buttonsToUpdate, channel.ReactionPosition)
	if err != nil {
		return 0, layoutError(err)
	}

	s.cache.InvalidateChannel(ctx, channelID)
	return len(buttonsToUpdate), nil
}

// --- BOTÕES DE LEGENDA CUSTOMIZADA ---

func (s *ButtonService) CreateCustomCaptionButton(ctx context.Context, channelID int64, captionID string, body types.ButtonCreateRequest) (*models.CustomCaptionButton, error) {
	body.ButtonURL = normalizeButtonURL(body.ButtonURL)
	if err := s.validateButtonData(body); err != nil {
		return nil, err
	}

	// Verificar se a legenda pertence ao canal
	if _, err := s.customCaptionRepo.GetCustomCaptionByID(ctx, channelID, captionID); err != nil {
		return nil, errors.ErrNotFound
	}

	newButton := &models.CustomCaptionButton{
		ButtonID:       uuid.NewString(),
		NameButton:     body.NameButton,
		ButtonURL:      body.ButtonURL,
		Style:          body.Style,
		OwnerCaptionID: captionID,
	}
	// Teto + posição + criação atômicos com lock por legenda.
	err := s.customCaptionRepo.WithTransaction(ctx, func(tx *gorm.DB) error {
		if err := repositories.AdvisoryLock(tx, fmt.Sprintf("buttons:caption:%s", captionID)); err != nil {
			return err
		}
		var existing []models.CustomCaptionButton
		if err := tx.Where("owner_caption_id = ?", captionID).Find(&existing).Error; err != nil {
			return err
		}
		if len(existing) >= maxButtonsPerCaption {
			return errors.BadRequest("Limite de botões por legenda atingido")
		}
		position := s.getGridPositionGeneric(existing, -1)
		newButton.PositionX = position.X
		newButton.PositionY = position.Y
		return tx.Create(newButton).Error
	})
	if err != nil {
		return nil, appErrorOrInternal(err)
	}

	s.cache.InvalidateChannel(ctx, channelID)
	return newButton, nil
}

func (s *ButtonService) UpdateCustomCaptionButton(ctx context.Context, channelID int64, captionID, buttonID string, body types.ButtonCreateRequest) (int64, error) {
	body.ButtonURL = normalizeButtonURL(body.ButtonURL)
	if err := s.validateButtonData(body); err != nil {
		return 0, err
	}

	_, err := s.customCaptionRepo.GetCustomCaptionByID(ctx, channelID, captionID)
	if err != nil {
		return 0, errors.ErrNotFound
	}

	updates := map[string]interface{}{
		"name_button": body.NameButton,
		"button_url":  body.ButtonURL,
		"style":       body.Style,
	}

	rowsAffected, err := s.customCaptionRepo.UpdateCustomCaptionButton(ctx, captionID, buttonID, updates)
	if err != nil {
		return 0, errors.Internal(err)
	}

	if rowsAffected > 0 {
		s.cache.InvalidateChannel(ctx, channelID)
	}

	return rowsAffected, nil
}

func (s *ButtonService) DeleteCustomCaptionButton(ctx context.Context, channelID int64, captionID, buttonID string) (int64, error) {
	_, err := s.customCaptionRepo.GetCustomCaptionByID(ctx, channelID, captionID)
	if err != nil {
		return 0, errors.ErrNotFound
	}

	rowsAffected, err := s.customCaptionRepo.DeleteCustomCaptionButton(ctx, captionID, buttonID)
	if err != nil {
		return 0, errors.Internal(err)
	}

	if rowsAffected > 0 {
		s.cache.InvalidateChannel(ctx, channelID)
	}

	return rowsAffected, nil
}

func (s *ButtonService) UpdateCustomCaptionLayout(ctx context.Context, channelID int64, captionID string, layoutData types.UpdateCustomCaptionLayoutRequest) (int, error) {
	// Verificar se a legenda pertence ao canal
	_, err := s.customCaptionRepo.GetCustomCaptionByID(ctx, channelID, captionID)
	if err != nil {
		return 0, errors.ErrNotFound
	}

	layout := make([][]types.ButtonLayoutItem, len(layoutData.Layout))
	for y, row := range layoutData.Layout {
		for _, item := range row {
			layout[y] = append(layout[y], types.ButtonLayoutItem{ID: item.ID, PositionX: item.PositionX, PositionY: item.PositionY})
		}
	}
	if layoutButtonCount(layout) > maxButtonsPerCaption {
		return 0, errors.BadRequest("Layout com botões demais")
	}
	buttonsToUpdate, err := layoutPositions(layout)
	if err != nil {
		return 0, err
	}

	err = s.customCaptionRepo.UpdateCustomCaptionLayout(ctx, captionID, buttonsToUpdate)
	if err != nil {
		return 0, layoutError(err)
	}

	s.cache.InvalidateChannel(ctx, channelID)
	return len(buttonsToUpdate), nil
}

// layoutPositions resolve a posição de cada botão do layout: x/y
// explícitos do item quando presentes (preserva buracos da grade),
// senão os índices da grade (clientes antigos). Recusa posição
// negativa/absurda, botão repetido e dois botões na mesma célula.
func layoutPositions(layout [][]types.ButtonLayoutItem) ([]struct {
	ID string
	X  int
	Y  int
}, error) {
	var positions []struct {
		ID string
		X  int
		Y  int
	}
	seenIDs := map[string]bool{}
	seenCells := map[[2]int]bool{}
	for y, row := range layout {
		for x, button := range row {
			posX, posY := x, y
			if button.PositionX != nil {
				posX = *button.PositionX
			}
			if button.PositionY != nil {
				posY = *button.PositionY
			}
			if err := validateButtonCell(posX, posY); err != nil {
				return nil, err
			}
			if seenIDs[button.ID] {
				return nil, errors.BadRequest("Botão repetido no layout")
			}
			cell := [2]int{posX, posY}
			if seenCells[cell] {
				return nil, errors.BadRequest("Dois botões na mesma posição")
			}
			seenIDs[button.ID] = true
			seenCells[cell] = true
			positions = append(positions, struct {
				ID string
				X  int
				Y  int
			}{ID: button.ID, X: posX, Y: posY})
		}
	}
	return positions, nil
}

// --- AUXILIARES ---

// nextFreeCell devolve a primeira célula livre da grade (linhas de
// até 3, como o arrasto da dashboard). Contar botões da última
// linha como X colidia quando a grade tinha buraco/duplicada.
func nextFreeCell(cells map[[2]int]bool) *types.ButtonPosition {
	for y := 0; ; y++ {
		for x := 0; x < 3; x++ {
			if !cells[[2]int{x, y}] {
				return &types.ButtonPosition{X: x, Y: y}
			}
		}
	}
}

func (s *ButtonService) getGridPosition(buttons []models.Button, skipY int) *types.ButtonPosition {
	cells := make(map[[2]int]bool, len(buttons))
	for _, b := range buttons {
		cells[[2]int{b.PositionX, b.PositionY}] = true
	}
	return nextFreeCell(cells)
}

func (s *ButtonService) getGridPositionGeneric(buttons []models.CustomCaptionButton, skipY int) *types.ButtonPosition {
	cells := make(map[[2]int]bool, len(buttons))
	for _, b := range buttons {
		cells[[2]int{b.PositionX, b.PositionY}] = true
	}
	return nextFreeCell(cells)
}

func (s *ButtonService) validateButtonData(data types.ButtonCreateRequest) error {
	if err := validateButtonFields(data.NameButton, data.ButtonURL, data.Style); err != nil {
		return err
	}
	if !utils.IsValidButtonURL(data.ButtonURL) {
		return errors.BadRequest("URL inválida")
	}
	return nil
}

// normalizeButtonURL converte @username válido para
// https://t.me/username (utils.NormalizeButtonURL); inválido volta
// cru para validateButtonData recusar com 400.
func normalizeButtonURL(raw string) string {
	if normalized, ok := utils.NormalizeButtonURL(raw); ok {
		return normalized
	}
	return raw
}
