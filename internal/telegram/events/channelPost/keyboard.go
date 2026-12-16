package channelpost

import (
	"sort"
	"strings"

	dbmodels "github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/utils"
	"github.com/mymmrac/telego"
)

func CreateInlineKeyboardTelego(buttons []dbmodels.Button, customCaption *dbmodels.CustomCaption, channel *dbmodels.Channel, messageType MessageType) *telego.InlineKeyboardMarkup {
	var finalButtons []dbmodels.Button
	pm := GetPermissionManager()

	if customCaption != nil && len(customCaption.Buttons) > 0 {
		for _, cb := range customCaption.Buttons {
			finalButtons = append(finalButtons, dbmodels.Button{
				NameButton: cb.NameButton,
				ButtonURL:  cb.ButtonURL,
				Style:      cb.Style,
				PositionY:  cb.PositionY,
				PositionX:  cb.PositionX,
			})
		}
	} else {
		perms := pm.CheckPermissions(channel, messageType)
		if !perms.CanAddButtons {
			return nil
		}
		finalButtons = buttons
	}

	if len(finalButtons) == 0 && (channel == nil || channel.Reactions == "") {
		return nil
	}

	rows := map[int][]telego.InlineKeyboardButton{}

	for _, b := range finalButtons {
		buttonURL := utils.NormalizeTelegramURL(b.ButtonURL)
		if b.NameButton == "" || buttonURL == "" || !utils.IsValidButtonURL(buttonURL) {
			continue
		}
		row := b.PositionY
		if row < 0 {
			row = 0
		}
		btn := telego.InlineKeyboardButton{Text: b.NameButton, URL: buttonURL, Style: b.Style}
		rows[row] = append(rows[row], btn)
	}

	// Linha de Reações/Vote: ReactionPosition é a linha da grade
	// ANTES da qual a tira entra (0 = topo, entre linhas, ou depois
	// da última) — a tira arrastável da aba Botões. Não é mais uma
	// linha reservada: colidir com linha de botões coloca a tira
	// logo acima dela. Canais antigos com colisão (comportamento
	// antigo: vote embaixo de tudo) foram saneados pela migration
	// 0011 para depois da última linha.
	var reactionRow []telego.InlineKeyboardButton
	reactionPos := 0
	perms := pm.CheckPermissions(channel, messageType)
	if channel != nil && channel.Reactions != "" && perms.CanAddReactions {
		for _, r := range strings.Split(channel.Reactions, ",") {
			emoji := strings.TrimSpace(r)
			if emoji != "" {
				reactionRow = append(reactionRow, telego.InlineKeyboardButton{
					Text:         emoji,
					CallbackData: "vote:" + emoji,
				})
			}
		}
		reactionPos = channel.ReactionPosition
		if reactionPos < 0 {
			reactionPos = 0
		}
	}

	rowKeys := make([]int, 0, len(rows))
	for r := range rows {
		rowKeys = append(rowKeys, r)
	}
	sort.Ints(rowKeys)

	keyboard := make([][]telego.InlineKeyboardButton, 0, len(rowKeys)+1)
	voteInserted := false
	for _, r := range rowKeys {
		if len(reactionRow) > 0 && !voteInserted && r >= reactionPos {
			keyboard = append(keyboard, reactionRow)
			voteInserted = true
		}
		if line := rows[r]; len(line) > 0 {
			keyboard = append(keyboard, line)
		}
	}
	if len(reactionRow) > 0 && !voteInserted {
		keyboard = append(keyboard, reactionRow)
	}

	if len(keyboard) == 0 {
		return nil
	}
	return &telego.InlineKeyboardMarkup{InlineKeyboard: keyboard}
}
