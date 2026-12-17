package cache

type ChannelPayload struct {
	ChannelID  int64  `json:"channel_id"`
	Title      string `json:"title,omitempty"`
	OwnerID    int64  `json:"owner_id"`
	NewOwnerID int64  `json:"new_owner_id,omitempty"`
}

type Session struct {
	Key     string         `json:"key"`
	Payload ChannelPayload `json:"payload"`
}

type PostBuilderButton struct {
	Text          string `json:"text"`
	URL           string `json:"url"`
	Style         string `json:"style,omitempty"`
	CustomEmojiID string `json:"custom_emoji_id,omitempty"`
	// Row é a linha do teclado (0-based). Ponteiro de propósito:
	// sessão antiga sem row (nil em todos) monta um botão por
	// linha, como sempre; row=0 explícito em todos é uma linha
	// só com vários botões lado a lado. Com omitempty, sessão
	// antiga serializa byte-idêntica.
	Row *int `json:"row,omitempty"`
}

type PostBuilderState struct {
	MediaType       string `json:"media_type"`
	MediaFileID     string `json:"media_file_id"`
	MenuMessageID   int    `json:"menu_message_id"`
	PromptMessageID int    `json:"prompt_message_id"`
	Title           string `json:"title"`
	Body            string `json:"body"`
	Footer          string `json:"footer"`
	Reactions       string `json:"reactions"`
	// ReactionRow é o índice da linha de botões ANTES da qual a
	// tira de reações entra (0 = topo), nas linhas comprimidas de
	// ButtonRows. Nil (sessão antiga ou post sem botões do canal)
	// = reações embaixo de tudo, como sempre.
	ReactionRow       *int                `json:"reaction_row,omitempty"`
	Buttons           []PostBuilderButton `json:"buttons"`
	Step              string              `json:"step"`
	TemplateSessionID string              `json:"template_session_id,omitempty"`
	AutoDeleteMin     int                 `json:"auto_delete_min,omitempty"`
	// OwnerID/ChannelID vinculam a sessão a quem gerou o código:
	// inline de outro usuário com o código não envia o post
	// (bearer sem dono). Zero = sessão legada/fixa, sem vínculo.
	OwnerID   int64 `json:"owner_id,omitempty"`
	ChannelID int64 `json:"channel_id,omitempty"`
}

type ScheduleState struct {
	SessionID    string `json:"session_id"`
	ChannelID    string `json:"channel_id"`
	ScheduleType string `json:"schedule_type"`
}

// ButtonRows agrupa os botões do estado em linhas do teclado:
// ordena por Row (dentro da linha, ordem do array) quando algum
// botão tem Row; botão sem Row ganha linha própria depois da maior
// linha explícita. Sem nenhum Row (sessão antiga), um por linha.
func (s PostBuilderState) ButtonRows() [][]PostBuilderButton {
	if len(s.Buttons) == 0 {
		return nil
	}
	hasRow := false
	maxRow := -1
	for _, b := range s.Buttons {
		if b.Row != nil {
			hasRow = true
			if row := max(*b.Row, 0); row > maxRow {
				maxRow = row
			}
		}
	}
	if !hasRow {
		rows := make([][]PostBuilderButton, len(s.Buttons))
		for i, b := range s.Buttons {
			rows[i] = []PostBuilderButton{b}
		}
		return rows
	}
	byRow := map[int][]PostBuilderButton{}
	nextOwnRow := maxRow + 1
	for _, b := range s.Buttons {
		row := nextOwnRow
		if b.Row != nil {
			row = *b.Row
			if row < 0 {
				row = 0
			}
		} else {
			nextOwnRow++
		}
		byRow[row] = append(byRow[row], b)
	}
	rows := make([][]PostBuilderButton, 0, len(byRow))
	for row := 0; row < nextOwnRow; row++ {
		if line, ok := byRow[row]; ok && len(line) > 0 {
			rows = append(rows, line)
		}
	}
	return rows
}

// ReactionInsertIndex devolve em que posição das linhas de
// ButtonRows a tira de reações entra: ReactionRow limitado a
// [0, rowCount]; nil entra depois da última linha.
func (s PostBuilderState) ReactionInsertIndex(rowCount int) int {
	if s.ReactionRow == nil {
		return rowCount
	}
	if *s.ReactionRow < 0 {
		return 0
	}
	if *s.ReactionRow > rowCount {
		return rowCount
	}
	return *s.ReactionRow
}
