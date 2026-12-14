package suporte

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/utils"
	"github.com/leirbagxis/FreddyBot/pkg/config"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/leirbagxis/FreddyBot/pkg/parser"
	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
)

func HandlerTelego() telegohandler.Handler {
	return func(ctx *telegohandler.Context, update telego.Update) error {
		if update.Message == nil || update.Message.From == nil {
			return nil
		}

		bot := ctx.Bot()
		textInput := update.Message.Text
		command := "/ouvidoria"

		message := strings.TrimSpace(textInput[len(command):])

		if len(message) <= 0 {
			text, kb := parser.GetMessageTelego("support-usage", map[string]string{})
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID:      update.Message.Chat.ChatID(),
				Text:        text,
				ReplyMarkup: kb,
				ParseMode:   telego.ModeHTML,
				ReplyParameters: &telego.ReplyParameters{
					MessageID: update.Message.MessageID,
				},
			})
			return nil
		}

		if utf8.RuneCountInString(message) > 2000 {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "⚠️ Mensagem muito longa (máximo 2000 caracteres). Resuma e tente de novo.",
				ReplyParameters: &telego.ReplyParameters{
					MessageID: update.Message.MessageID,
				},
			})
			return nil
		}

		// Cooldown por usuário: ouvidoria não inunda o owner.
		if !claimOuvidoriaCooldown(ctx, update.Message.From.ID) {
			_, _ = bot.SendMessage(ctx, &telego.SendMessageParams{
				ChatID: update.Message.Chat.ChatID(),
				Text:   "⏳ Você já enviou uma mensagem recentemente. Aguarde alguns minutos para enviar outra.",
				ReplyParameters: &telego.ReplyParameters{
					MessageID: update.Message.MessageID,
				},
			})
			return nil
		}

		// Sem escape manual: o parser escapa as variáveis do template.
		firstName := utils.RemoveHTMLTags(update.Message.From.FirstName)
		safeMessage := message

		botInfo, _ := bot.GetMe(ctx)
		botID := int64(0)
		if botInfo != nil {
			botID = botInfo.ID
		}

		data := map[string]string{
			"firstName":   firstName,
			"userId":      fmt.Sprintf("%d", update.Message.From.ID),
			"botId":       fmt.Sprintf("%d", botID),
			"userMessage": safeMessage,
		}

		adminText, _ := parser.GetMessageTelego("support-msg-admin", data)
		_, err := bot.SendMessage(ctx, &telego.SendMessageParams{
			ChatID:    telego.ChatID{ID: config.OwnerID},
			Text:      adminText,
			ParseMode: telego.ModeHTML,
		})
		if err != nil {
			logger.ErrorCtx(ctx.Context(), "BOT", "Erro ao enviar mensagem de ouvidoria pro admin: %v", err)
		}

		text, kb := parser.GetMessageTelego("support-sent", data)
		params := &telego.SendMessageParams{
			ChatID:    update.Message.Chat.ChatID(),
			Text:      text,
			ParseMode: telego.ModeHTML,
			ReplyParameters: &telego.ReplyParameters{
				MessageID: update.Message.MessageID,
			},
		}
		if kb != nil {
			params.ReplyMarkup = kb
		}
		_, err = bot.SendMessage(ctx, params)
		if err != nil {
			logger.ErrorCtx(ctx.Context(), "BOT", "Erro ao enviar confirmação de ouvidoria pro usuário %d: %v", update.Message.From.ID, err)
		}

		return nil
	}
}

// Cooldown da ouvidoria: 1 mensagem a cada 5min por usuário, via
// claim no Redis (vale entre instâncias); Redis fora cai para mapa
// local com expiração (fail-safe local, não libera flood).
const ouvidoriaCooldown = 5 * time.Minute

var ouvidoriaLocalCooldown sync.Map // map[int64]time.Time (expiração)

func claimOuvidoriaCooldown(ctx context.Context, userID int64) bool {
	claimed, err := cache.TryClaimOnce(ctx, fmt.Sprintf("ouvidoria:cooldown:%d:v1", userID), ouvidoriaCooldown)
	if err == nil {
		return claimed
	}
	now := time.Now()
	if expiry, ok := ouvidoriaLocalCooldown.Load(userID); ok && now.Before(expiry.(time.Time)) {
		return false
	}
	ouvidoriaLocalCooldown.Store(userID, now.Add(ouvidoriaCooldown))
	ouvidoriaLocalCooldown.Range(func(key, value any) bool {
		if exp, ok := value.(time.Time); ok && now.After(exp) {
			ouvidoriaLocalCooldown.Delete(key)
		}
		return true
	})
	return true
}
