package channelpost

import (
	"sort"
	"strings"

	"github.com/leirbagxis/FreddyBot/internal/cache"
	dbmodels "github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/utils"
	"github.com/mymmrac/telego"
)

// MaxReactionButtons é o teto da tira de Reações/Vote numa linha.
// Sem teto, reações salvas sem limite (ou emoji longo) geravam
// callback_data > 64 bytes e o Telegram recusava a edição inteira.
const MaxReactionButtons = utils.MaxReactionButtons

// ReactionRowButtons monta a linha vote: a partir da lista separada
// por vírgula, respeitando o teto de botões e os 64 bytes do
// callback_data ("vote:" + emoji). Emoji que não cabe é pulado,
// nunca quebra o teclado inteiro. Compartilhado por canal,
// template, PostBuilder e scheduler.
func ReactionRowButtons(reactions string) []telego.InlineKeyboardButton {
	var row []telego.InlineKeyboardButton
	for _, emoji := range utils.ReactionEmojis(reactions) {
		btn := telego.InlineKeyboardButton{Text: emoji, CallbackData: "vote:" + emoji}
		if strings.HasPrefix(emoji, "eid:") {
			btn.IconCustomEmojiID = strings.TrimPrefix(emoji, "eid:")
			btn.Text = " "
		}
		row = append(row, btn)
	}
	return row
}

// KeyboardOptions refina a montagem além do canal salvo: reações
// de template substituindo a tira do canal e o veto de reações do
// pipeline (links dinâmicos sem DLBotReactions), que antes era
// calculado no transform e ignorado aqui.
type KeyboardOptions struct {
	// ReactionsOverride, quando não-nil, substitui channel.Reactions
	// ("" = sem tira). ReactionPositionOverride idem para a posição.
	ReactionsOverride        *string
	ReactionPositionOverride *int
	// DisableReactions veta a tira mesmo com reações configuradas.
	DisableReactions bool
}

func CreateInlineKeyboardTelego(buttons []dbmodels.Button, customCaption *dbmodels.CustomCaption, channel *dbmodels.Channel, messageType MessageType) *telego.InlineKeyboardMarkup {
	return CreateInlineKeyboardWithOptions(buttons, customCaption, channel, messageType, KeyboardOptions{})
}

func CreateInlineKeyboardWithOptions(buttons []dbmodels.Button, customCaption *dbmodels.CustomCaption, channel *dbmodels.Channel, messageType MessageType, opts KeyboardOptions) *telego.InlineKeyboardMarkup {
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

	reactions := ""
	reactionPos := 0
	if channel != nil {
		reactions = channel.Reactions
		reactionPos = channel.ReactionPosition
	}
	if opts.ReactionsOverride != nil {
		reactions = *opts.ReactionsOverride
	}
	if opts.ReactionPositionOverride != nil {
		reactionPos = *opts.ReactionPositionOverride
	}
	if opts.DisableReactions {
		reactions = ""
	}

	if len(finalButtons) == 0 && reactions == "" {
		return nil
	}

	// Ordena por linha e, dentro da linha, por X: a ordem de
	// chegada (banco/cache) não é a ordem da grade.
	sorted := append([]dbmodels.Button(nil), finalButtons...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].PositionY != sorted[j].PositionY {
			return sorted[i].PositionY < sorted[j].PositionY
		}
		return sorted[i].PositionX < sorted[j].PositionX
	})

	rows := map[int][]telego.InlineKeyboardButton{}
	for _, b := range sorted {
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
	perms := pm.CheckPermissions(channel, messageType)
	if reactions != "" && perms.CanAddReactions {
		reactionRow = ReactionRowButtons(reactions)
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

// PostBuilderKeyboard monta o teclado de uma sessão do PostBuilder
// preservando linhas (ButtonRows), estilo dos botões e a posição
// da tira de reações (ReactionRow). É a montagem única do inline,
// do voto inline (reconstrução) e do scheduler — antes o voto
// reconstruía um botão por linha, sem estilo e com a tira embaixo.
func PostBuilderKeyboard(state *cache.PostBuilderState) *telego.InlineKeyboardMarkup {
	if state == nil || (len(state.Buttons) == 0 && state.Reactions == "") {
		return nil
	}
	reactionRow := ReactionRowButtons(state.Reactions)
	buttonRows := state.ButtonRows()
	reactionInsert := state.ReactionInsertIndex(len(buttonRows))

	ikb := &telego.InlineKeyboardMarkup{}
	for rowIndex, row := range buttonRows {
		if len(reactionRow) > 0 && rowIndex == reactionInsert {
			ikb.InlineKeyboard = append(ikb.InlineKeyboard, reactionRow)
		}
		line := make([]telego.InlineKeyboardButton, 0, len(row))
		for _, btn := range row {
			text := strings.TrimSpace(btn.Text)
			if text == "" {
				text = " "
			}
			line = append(line, telego.InlineKeyboardButton{
				Text: text, URL: btn.URL, Style: btn.Style,
			})
		}
		ikb.InlineKeyboard = append(ikb.InlineKeyboard, line)
	}
	if len(reactionRow) > 0 && reactionInsert >= len(buttonRows) {
		ikb.InlineKeyboard = append(ikb.InlineKeyboard, reactionRow)
	}
	if len(ikb.InlineKeyboard) == 0 {
		return nil
	}
	return ikb
}
