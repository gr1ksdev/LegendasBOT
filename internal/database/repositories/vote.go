package repositories

import (
	"context"
	"errors"
	"fmt"

	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"gorm.io/gorm"
)

type VoteRepository struct {
	db *gorm.DB
}

func NewVoteRepository(db *gorm.DB) *VoteRepository {
	return &VoteRepository{db: db}
}

func voteMessageKey(chatID int64, messageID int, inlineMessageID string) string {
	if inlineMessageID != "" {
		return "vote:inline:" + inlineMessageID
	}
	return fmt.Sprintf("vote:%d:%d", chatID, messageID)
}

func voteScope(query *gorm.DB, chatID int64, messageID int, inlineMessageID string) *gorm.DB {
	if inlineMessageID != "" {
		return query.Where("inline_message_id = ?", inlineMessageID)
	}
	return query.Where("chat_id = ? AND message_id = ?", chatID, messageID)
}

// ToggleVote alterna o voto do usuário na mensagem (um emoji por
// usuário) e devolve as contagens de TODOS os emojis lidas na
// mesma transação. A transação é serializada por mensagem
// (advisory lock no Postgres): votos concorrentes do mesmo usuário
// não colidem mais no índice único nem leem contagem velha para
// regravar no teclado por cima de voto mais novo.
func (r *VoteRepository) ToggleVote(ctx context.Context, chatID int64, messageID int, inlineMessageID string, userID int64, emoji string) (bool, int64, map[string]int64, error) {
	var added bool
	var counts map[string]int64

	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := AdvisoryLock(tx, voteMessageKey(chatID, messageID, inlineMessageID)); err != nil {
			return err
		}
		var existingVote models.Vote
		query := voteScope(tx.Where("user_id = ?", userID), chatID, messageID, inlineMessageID)
		err := query.First(&existingVote).Error
		switch {
		case err == nil:
			if existingVote.Emoji == emoji {
				if err := tx.Delete(&existingVote).Error; err != nil {
					return err
				}
				added = false
			} else {
				existingVote.Emoji = emoji
				if err := tx.Save(&existingVote).Error; err != nil {
					return err
				}
				added = true
			}
		case errors.Is(err, gorm.ErrRecordNotFound):
			newVote := models.Vote{
				ChatID:          chatID,
				MessageID:       messageID,
				InlineMessageID: inlineMessageID,
				UserID:          userID,
				Emoji:           emoji,
			}
			if err := tx.Create(&newVote).Error; err != nil {
				return err
			}
			added = true
		default:
			return err
		}

		var results []struct {
			Emoji string
			Count int64
		}
		countQuery := voteScope(
			tx.Model(&models.Vote{}).Select("emoji, count(*) as count"),
			chatID, messageID, inlineMessageID)
		if err := countQuery.Group("emoji").Scan(&results).Error; err != nil {
			return err
		}
		counts = make(map[string]int64, len(results))
		for _, res := range results {
			counts[res.Emoji] = res.Count
		}
		return nil
	})
	if err != nil {
		return false, 0, nil, err
	}
	return added, counts[emoji], counts, nil
}

func (r *VoteRepository) GetVoteCounts(ctx context.Context, chatID int64, messageID int, inlineMessageID string) (map[string]int64, error) {
	type Result struct {
		Emoji string
		Count int64
	}
	var results []Result
	query := voteScope(
		r.db.WithContext(ctx).Model(&models.Vote{}).Select("emoji, count(*) as count"),
		chatID, messageID, inlineMessageID)

	if err := query.Group("emoji").Scan(&results).Error; err != nil {
		return nil, err
	}

	counts := make(map[string]int64)
	for _, res := range results {
		counts[res.Emoji] = res.Count
	}
	return counts, nil
}
