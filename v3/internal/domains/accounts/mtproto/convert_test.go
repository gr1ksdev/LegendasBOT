package mtproto

import (
	"testing"

	"github.com/gotd/td/tg"
)

func TestBotAPIToMTProtoChannelID(t *testing.T) {
	cases := map[int64]int64{
		-1001234567890: 1234567890,
		-1009999999999: 9999999999,
		123456789:      123456789,
		-100123:        -100123,
	}
	for in, want := range cases {
		if got := botAPIToMTProtoChannelID(in); got != want {
			t.Errorf("botAPIToMTProtoChannelID(%d) = %d, quer %d", in, got, want)
		}
	}
}

func TestConvertKeyboard(t *testing.T) {
	if got := convertKeyboard(nil); got != nil {
		t.Errorf("nil deveria virar nil, obteve %T", got)
	}

	kb := &InlineKeyboardMarkup{InlineKeyboard: [][]InlineKeyboardButton{
		{{Text: "Site", URL: "https://x.com"}, {Text: "Votar", CallbackData: "vote:🔥"}},
		{{Text: "Simples"}},
	}}
	got, ok := convertKeyboard(kb).(*tg.ReplyInlineMarkup)
	if !ok {
		t.Fatalf("tipo = %T", convertKeyboard(kb))
	}
	if len(got.Rows) != 2 || len(got.Rows[0].Buttons) != 2 {
		t.Fatalf("rows = %+v", got.Rows)
	}
	if _, ok := got.Rows[0].Buttons[0].(*tg.KeyboardButtonURL); !ok {
		t.Errorf("primeiro botão = %T, quer *tg.KeyboardButtonURL", got.Rows[0].Buttons[0])
	}
	if _, ok := got.Rows[0].Buttons[1].(*tg.KeyboardButtonCallback); !ok {
		t.Errorf("segundo botão = %T, quer *tg.KeyboardButtonCallback", got.Rows[0].Buttons[1])
	}
}

func TestEntitiesJSONToGotd(t *testing.T) {
	raw := `[
		{"type":"bold","offset":0,"length":3},
		{"type":"italic","offset":4,"length":2},
		{"type":"text_link","offset":7,"length":4,"url":"https://x.com"},
		{"type":"pre","offset":12,"length":3,"language":"go"},
		{"type":"custom_emoji","offset":16,"length":2,"customEmojiId":"5372981976804366741"},
		{"type":"desconhecida","offset":19,"length":1}
	]`

	entities, err := entitiesJSONToGotd(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(entities) != 6 {
		t.Fatalf("len = %d", len(entities))
	}

	if _, ok := entities[0].(*tg.MessageEntityBold); !ok {
		t.Errorf("0 = %T", entities[0])
	}
	if link, ok := entities[2].(*tg.MessageEntityTextURL); !ok || link.URL != "https://x.com" {
		t.Errorf("2 = %+v", entities[2])
	}
	if pre, ok := entities[3].(*tg.MessageEntityPre); !ok || pre.Language != "go" {
		t.Errorf("3 = %+v", entities[3])
	}
	if emoji, ok := entities[4].(*tg.MessageEntityCustomEmoji); !ok || emoji.DocumentID != 5372981976804366741 {
		t.Errorf("4 = %+v", entities[4])
	}
	if _, ok := entities[5].(*tg.MessageEntityUnknown); !ok {
		t.Errorf("5 = %T, quer *tg.MessageEntityUnknown", entities[5])
	}

	if _, err := entitiesJSONToGotd(`{"a":`); err == nil {
		t.Error("esperava erro para JSON inválido")
	}
}
