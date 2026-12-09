package channelpost

import (
	"strings"
)

// KeyboardButton é um botão inline pronto para envio.
type KeyboardButton struct {
	Label        string
	URL          string
	CallbackData string
	Style        string
}

// Keyboard é o teclado inline final (linhas de botões).
type Keyboard struct {
	Rows [][]KeyboardButton
}

// BuildKeyboard monta o teclado inline do post: botões do canal (ou da
// legenda customizada/template, que ignoram a permissão) + reações em linha
// própria. Portado da v2.
func BuildKeyboard(buttons []Button, perms *PermissionResult, customButtons bool, reactions []string, reactionPosition int) *Keyboard {
	if !customButtons && perms != nil && !perms.CanAddButtons {
		return nil
	}

	rows := map[int][]KeyboardButton{}
	for _, b := range buttons {
		buttonURL := NormalizeTelegramURL(b.URL)
		if b.Label == "" || buttonURL == "" || !IsValidButtonURL(buttonURL) {
			continue
		}
		row := b.Row
		if row < 0 {
			row = 0
		}
		rows[row] = append(rows[row], KeyboardButton{Label: b.Label, URL: buttonURL, Style: b.Style})
	}

	if perms != nil && perms.CanAddReactions && len(reactions) > 0 {
		var reactionRow []KeyboardButton
		for _, r := range reactions {
			emoji := strings.TrimSpace(r)
			if emoji != "" {
				reactionRow = append(reactionRow, KeyboardButton{Label: emoji, CallbackData: "vote:" + emoji})
			}
		}
		if len(reactionRow) > 0 {
			row := reactionPosition
			if row < 0 {
				row = 0
			}
			if _, conflict := rows[row]; conflict {
				maxRow := -1
				for r := range rows {
					if r > maxRow {
						maxRow = r
					}
				}
				row = maxRow + 1
			}
			rows[row] = append(rows[row], reactionRow...)
		}
	}

	maxRow := -1
	for r := range rows {
		if r > maxRow {
			maxRow = r
		}
	}
	var kb Keyboard
	for r := 0; r <= maxRow; r++ {
		if line := rows[r]; len(line) > 0 {
			kb.Rows = append(kb.Rows, line)
		}
	}

	if len(kb.Rows) == 0 {
		return nil
	}
	return &kb
}

// DecorateStage constrói o teclado final do post.
func DecorateStage() Stage {
	return func(ctx *Context) error {
		ch := ctx.Channel
		var reactions []string
		var reactionPosition int
		if ch != nil {
			reactions = ch.Reactions
			reactionPosition = ch.ReactionPosition
		}
		ctx.Keyboard = BuildKeyboard(ctx.FinalButtons, ctx.Permissions, ctx.CustomButtonsApplied, reactions, reactionPosition)
		return nil
	}
}
