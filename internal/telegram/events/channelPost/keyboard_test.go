package channelpost

import (
	"testing"

	dbmodels "github.com/leirbagxis/FreddyBot/internal/database/models"
)

// Tira de Reações/Vote posicionável: ReactionPosition é a linha da
// grade antes da qual a tira entra (topo/meio/baixo), igual ao
// preview da aba Botões.
func TestCreateInlineKeyboardVotePosition(t *testing.T) {
	buttons := []dbmodels.Button{
		{NameButton: "A", ButtonURL: "https://example.com/a", PositionX: 0, PositionY: 0},
		{NameButton: "B", ButtonURL: "https://example.com/b", PositionX: 0, PositionY: 1},
	}
	cases := []struct {
		name string
		pos  int
		want []string // primeiro botão de cada linha
	}{
		{"topo", 0, []string{"🔥", "A", "B"}},
		{"meio", 1, []string{"A", "🔥", "B"}},
		{"baixo", 2, []string{"A", "B", "🔥"}},
		{"alem da grade continua embaixo", 9, []string{"A", "B", "🔥"}},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			channel := &dbmodels.Channel{
				ID:               int64(-9000 - i),
				Reactions:        "🔥,❤️",
				ReactionPosition: tc.pos,
			}
			kb := CreateInlineKeyboardTelego(buttons, nil, channel, MessageTypeText)
			if kb == nil || len(kb.InlineKeyboard) != len(tc.want) {
				t.Fatalf("esperava %d linhas, veio %+v", len(tc.want), kb)
			}
			for row, want := range tc.want {
				if got := kb.InlineKeyboard[row][0].Text; got != want {
					t.Fatalf("linha %d = %q, quer %q (teclado %+v)", row, got, want, kb.InlineKeyboard)
				}
			}
		})
	}
}

// Sem botões, a tira sozinha continua virando teclado.
func TestCreateInlineKeyboardVoteSemBotoes(t *testing.T) {
	channel := &dbmodels.Channel{ID: -9010, Reactions: "🔥", ReactionPosition: 0}
	kb := CreateInlineKeyboardTelego(nil, nil, channel, MessageTypeText)
	if kb == nil || len(kb.InlineKeyboard) != 1 || kb.InlineKeyboard[0][0].CallbackData != "vote:🔥" {
		t.Fatalf("só a tira deveria entrar: %+v", kb)
	}
}
