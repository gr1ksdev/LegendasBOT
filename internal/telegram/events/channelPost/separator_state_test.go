package channelpost

import (
	"testing"
	"time"

	dbmodels "github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/mymmrac/telego"
)

func TestIsBotSeparatorPostByIDAndContent(t *testing.T) {
	now := time.Now()
	channelID := int64(-100999001)
	recordSeparatorSent(channelID, 777, now)

	// O próprio separador (ID rastreado) é reconhecido.
	own := &telego.Message{MessageID: 777, Chat: telego.Chat{ID: channelID}}
	if !isBotSeparatorPost(own, nil, now) {
		t.Fatal("separador por ID não reconhecido")
	}

	// Post legítimo logo depois (outro ID, outro conteúdo) NÃO é
	// descartado — era o bug do anti-loop por janela cega.
	channel := &dbmodels.Channel{Separator: &dbmodels.Separator{Type: "custom_emoji", EmojiText: "✨✨✨"}}
	legit := &telego.Message{MessageID: 778, Chat: telego.Chat{ID: channelID}, Text: "post novo do canal"}
	if isBotSeparatorPost(legit, channel, now.Add(time.Second)) {
		t.Fatal("post legítimo tratado como separador")
	}

	// Mesmo conteúdo do separador dentro da janela: é eco do bot.
	echo := &telego.Message{MessageID: 779, Chat: telego.Chat{ID: channelID}, Text: "✨✨✨"}
	if !isBotSeparatorPost(echo, channel, now.Add(time.Second)) {
		t.Fatal("eco do separador por conteúdo não reconhecido")
	}

	// Fora da janela, mesmo conteúdo é post do usuário.
	if isBotSeparatorPost(echo, channel, now.Add(time.Hour)) {
		t.Fatal("conteúdo igual fora da janela não é separador do bot")
	}
}
