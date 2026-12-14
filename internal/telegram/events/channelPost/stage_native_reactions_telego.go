package channelpost

import (
	"context"
	"math/rand"
	"strings"
	"time"

	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/mymmrac/telego"
)

var AllowedTelegramReactionEmojis = []string{
	"👍", "👎", "❤️", "🔥", "🥰", "👏", "😁", "🤔", "🤯", "😱",
	"🤬", "😢", "🎉", "🤩", "🤮", "💩", "🙏", "👌", "🕊", "🤡",
	"🥱", "🥴", "😍", "🐳", "❤️‍🔥", "🌚", "🌭", "💯", "🤣", "⚡",
	"🍌", "🏆", "💔", "🤨", "😐", "🍓", "🍾", "💋", "😈", "😴",
	"😭", "🤓", "👻", "👨‍💻", "👀", "🎃", "🙈", "😇", "😨", "🤝",
	"✍️", "🤗", "🫡", "🎅", "🎄", "☃️", "💅", "🤪", "🗿", "🆒",
	"💘", "🙉", "🦄", "😘", "💊", "🙊", "😎", "👾", "😡",
}

func StageNativeReactionsTelego(c Deps) StageTelego {
	return func(pCtx *ProcessingContextTelego) error {
		// 1. Verificar se native reactions está habilitado no canal
		if pCtx.Channel == nil || !pCtx.Channel.NativeReactionsEnabled {
			return nil
		}

		// 2. Determinar qual mensagem reagir
		chatID := pCtx.Update.ChannelPost.Chat.ID
		messageID := pCtx.Update.ChannelPost.MessageID

		// Para media groups: já tratado pelo pipeline, a mensagem principal está em ChannelPost
		if messageID == 0 {
			return nil
		}

		// 3. Selecionar emoji baseado no modo
		var selectedEmoji string
		mode := pCtx.Channel.NativeReactionMode

		if mode == "fixed" && pCtx.Channel.NativeReactions != "" {
			// Modo fixo: usar o primeiro emoji da lista
			parts := strings.Split(pCtx.Channel.NativeReactions, ",")
			for _, p := range parts {
				p = strings.TrimSpace(p)
				if p != "" {
					selectedEmoji = p
					break
				}
			}
		}

		if mode == "random" || selectedEmoji == "" {
			// Modo aleatório: sortear da lista global
			idx := rand.Intn(len(AllowedTelegramReactionEmojis))
			selectedEmoji = AllowedTelegramReactionEmojis[idx]
		}

		if selectedEmoji == "" {
			return nil
		}

		// 4. Delay natural (500ms-2s) + chamada FORA do job: dormir
		// aqui segurava o lock do canal e atrasava o próximo post em
		// até ~2s + RTT. A goroutine mantém o delay e a tolerância a
		// falha; o job libera o canal na hora. Contexto desacoplado
		// com prazo próprio (delay + chamada).
		delay := time.Duration(500+rand.Intn(1500)) * time.Millisecond
		bot, baseCtx := pCtx.Bot, pCtx.Ctx
		go func() {
			defer func() {
				if r := recover(); r != nil {
					logger.ErrorCtx(baseCtx, "NATIVE_REACTIONS", "Panic recuperado ao reagir à mensagem %d: %v", messageID, r)
				}
			}()
			ctx, cancel := context.WithTimeout(context.WithoutCancel(baseCtx), delay+15*time.Second)
			defer cancel()

			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}

			err := bot.SetMessageReaction(ctx, &telego.SetMessageReactionParams{
				ChatID:    telego.ChatID{ID: chatID},
				MessageID: messageID,
				Reaction: []telego.ReactionType{&telego.ReactionTypeEmoji{
					Type:  telego.ReactionEmoji,
					Emoji: selectedEmoji,
				}},
				IsBig: false,
			})
			if err != nil {
				logger.WarnCtx(ctx, "NATIVE_REACTIONS", "Erro ao reagir à mensagem %d: %v", messageID, err)
				return // tolerante a falha
			}
			logger.BotCtx(ctx, "🎯 Reação nativa aplicada: %s na mensagem %d (modo: %s)", selectedEmoji, messageID, mode)
		}()
		return nil
	}
}
