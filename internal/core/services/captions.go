package services

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/core/types"
	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
	"github.com/leirbagxis/FreddyBot/pkg/errors"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
)

type CaptionService struct {
	channelRepo *repositories.ChannelRepository
	buttonRepo  *repositories.ButtonRepository
	cache       *cache.Service
}

func NewCaptionService(channelRepo *repositories.ChannelRepository, buttonRepo *repositories.ButtonRepository, cache *cache.Service) *CaptionService {
	return &CaptionService{
		channelRepo: channelRepo,
		buttonRepo:  buttonRepo,
		cache:       cache,
	}
}

func (s *CaptionService) isEmoji(s_str string) bool {
	for _, r := range s_str {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

func (s *CaptionService) UpdateDefaultCaption(ctx context.Context, channelID int64, captionData types.CaptionDefaultUpdateRequest) (int64, error) {
	if utf8.RuneCountInString(captionData.Caption) > maxCaptionRunes {
		return 0, errors.BadRequest("Caption muito longa (máximo 4096 caracteres)")
	}

	rowsAffected, err := s.channelRepo.UpdateDefaultCaption(ctx, channelID, captionData.Caption)
	if err != nil {
		return 0, errors.Internal(err)
	}

	s.cache.InvalidateChannel(ctx, channelID)
	logger.BotCtx(ctx, "✅ Legenda padrão atualizada com sucesso (Canal: %d)", channelID)

	return rowsAffected, nil
}

func (s *CaptionService) SaveEntitiesCaption(ctx context.Context, channelID int64, text string, entitiesJSON string) error {
	if utf8.RuneCountInString(text) > maxCaptionRunes {
		return errors.BadRequest("Caption muito longa (máximo 4096 caracteres)")
	}
	_, err := s.channelRepo.UpdateDefaultCaptionEntities(ctx, channelID, text, entitiesJSON)
	if err != nil {
		return errors.Internal(err)
	}
	s.cache.InvalidateChannel(ctx, channelID)
	logger.BotCtx(ctx, "✅ Legenda com entities salva (Canal: %d, entities: %d bytes)", channelID, len(entitiesJSON))
	return nil
}

func (s *CaptionService) UpdateNewPackCaption(ctx context.Context, channelID int64, captionData types.NewPackCaptionUpdateRequest) (int64, error) {
	caption := captionData.Text()
	if strings.TrimSpace(caption) == "" {
		return 0, errors.BadRequest("Caption obrigatória")
	}
	if utf8.RuneCountInString(caption) > maxCaptionRunes {
		return 0, errors.BadRequest("Caption muito longa (máximo 4096 caracteres)")
	}

	if captionData.NewPackMessagePosition != nil {
		position := strings.TrimSpace(*captionData.NewPackMessagePosition)
		if position != "above" && position != "below" {
			return 0, errors.BadRequest("Posição da mensagem do New Pack inválida")
		}
		*captionData.NewPackMessagePosition = position
	}

	rowsAffected, err := s.channelRepo.UpdateNewPackSettings(ctx, channelID, caption, captionData.NewPackMessageButtons, captionData.NewPackStickerButtons, captionData.NewPackMessagePosition, captionData.NewPackReplyToSticker)
	if err != nil {
		return 0, errors.Internal(err)
	}

	s.cache.InvalidateChannel(ctx, channelID)
	logger.BotCtx(ctx, "✅ NewPackCaption atualizada com sucesso (Canal: %d)", channelID)

	return rowsAffected, nil
}

func (s *CaptionService) UpdateReactions(ctx context.Context, channelID int64, reactionsData types.ReactionsUpdateRequest) (int64, error) {
	// Teto da tira + callback de 64B validados na escrita; sem
	// isso a edição do post inteiro era recusada pelo Telegram.
	canonical, err := validateReactionsList(reactionsData.Reactions)
	if err != nil {
		return 0, err
	}

	rowsAffected, err := s.channelRepo.UpdateReactions(ctx, channelID, canonical)
	if err != nil {
		return 0, errors.Internal(err)
	}

	s.cache.InvalidateChannel(ctx, channelID)

	return rowsAffected, nil
}

// UpdateReactionPosition salva a linha da tira de Reações/Vote na
// grade de botões: a tira entra ANTES dessa linha (0 = topo; igual
// ao número de linhas = embaixo de tudo). Colidir com linha de
// botões é o uso normal (tira logo acima dela), não erro.
func (s *CaptionService) UpdateReactionPosition(ctx context.Context, channelID int64, posData types.ReactionPositionUpdateRequest) (int64, error) {
	if posData.ReactionPosition < 0 || posData.ReactionPosition > 12 {
		return 0, errors.BadRequest("posição das reações inválida")
	}

	rowsAffected, err := s.channelRepo.UpdateReactionPosition(ctx, channelID, posData.ReactionPosition)
	if err != nil {
		return 0, errors.Internal(err)
	}

	s.cache.InvalidateChannel(ctx, channelID)

	return rowsAffected, nil
}

func (s *CaptionService) UpdateNativeReactions(ctx context.Context, channelID int64, emojis string) error {
	if emojis != "" {
		parts := strings.Split(emojis, ",")
		for _, p := range parts {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			if !s.isEmoji(p) {
				return errors.BadRequest("apenas emojis são permitidos para reações nativas")
			}
		}
	}

	if err := s.channelRepo.UpdateNativeReactions(ctx, channelID, emojis); err != nil {
		return errors.Internal(err)
	}

	s.cache.InvalidateChannel(ctx, channelID)
	return nil
}

func (s *CaptionService) UpdateNativeReactionMode(ctx context.Context, channelID int64, mode string) error {
	if mode != "fixed" && mode != "random" {
		return errors.BadRequest("modo deve ser 'fixed' ou 'random'")
	}

	if err := s.channelRepo.UpdateNativeReactionMode(ctx, channelID, mode); err != nil {
		return errors.Internal(err)
	}

	s.cache.InvalidateChannel(ctx, channelID)
	return nil
}

func (s *CaptionService) UpdateNativeReactionsEnabled(ctx context.Context, channelID int64, enabled bool) error {
	if err := s.channelRepo.UpdateNativeReactionsEnabled(ctx, channelID, enabled); err != nil {
		return errors.Internal(err)
	}

	s.cache.InvalidateChannel(ctx, channelID)
	return nil
}
