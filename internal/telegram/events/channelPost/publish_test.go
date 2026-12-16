package channelpost

import (
	"context"
	"strings"
	"testing"

	dbmodels "github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/mymmrac/telego"
)

func publishTestChannel() *dbmodels.Channel {
	return &dbmodels.Channel{
		ID:      -100123,
		Title:   "Teste",
		OwnerID: 42,
		DefaultCaption: &dbmodels.DefaultCaption{
			Caption: "🔥 Acompanhe a gente: @teste",
			// Permissões desligadas de propósito: a publicação direta
			// é escolha explícita do dono e não pode ser barrada.
			MessagePermission: &dbmodels.MessagePermission{Reactions: false},
			ButtonsPermission: &dbmodels.ButtonsPermission{},
		},
		Buttons: []dbmodels.Button{
			{NameButton: "Grupo", ButtonURL: "https://t.me/grupo", Style: "success", PositionX: 1, PositionY: 0},
			{NameButton: "Site", ButtonURL: "https://example.com", Style: "primary", PositionX: 0, PositionY: 0},
		},
		Reactions:        "😍,🎉",
		ReactionPosition: 1, // tira logo abaixo da linha do canal, antes dos extras
	}
}

func TestEnsureCanPublish(t *testing.T) {
	channel := publishTestChannel()
	if err := EnsureCanPublish(channel, 42, false); err != nil {
		t.Fatalf("dono deveria poder publicar: %v", err)
	}
	if err := EnsureCanPublish(channel, 7, false); err == nil {
		t.Fatal("não-dono não deveria poder publicar")
	}
	if err := EnsureCanPublish(channel, 7, true); err != nil {
		t.Fatalf("admin/owner deveria poder publicar: %v", err)
	}
	if err := EnsureCanPublish(nil, 42, true); err == nil {
		t.Fatal("canal nulo deveria falhar")
	}
}

func TestBuildPublishMessageComLegendaBotoesExtrasEReacoes(t *testing.T) {
	text, keyboard := BuildPublishMessage(publishTestChannel(), PublishInput{
		Text:                     "Saiu vídeo novo no canal, corre pra ver!",
		UseChannelCaptionButtons: true,
		ExtraButtons: []dbmodels.Button{
			{NameButton: "Baixar agora", ButtonURL: "https://example.com/baixar", Style: "danger"},
		},
		ReactionsEnabled: true,
		Reactions:        []string{"❤️", "🔥", "👍", "😂"},
	})

	// Texto, linha em branco e só o conteúdo da legenda (sem rótulo).
	want := "Saiu vídeo novo no canal, corre pra ver!\n\n🔥 Acompanhe a gente: @teste"
	if text != want {
		t.Fatalf("texto inesperado:\n got: %q\nwant: %q", text, want)
	}
	if keyboard == nil || len(keyboard.InlineKeyboard) != 3 {
		t.Fatalf("esperava 3 linhas de teclado, veio %+v", keyboard)
	}
	// Linha 1: botões do canal na grade (x ordena), com cores.
	row := keyboard.InlineKeyboard[0]
	if len(row) != 2 || row[0].Text != "Site" || row[0].Style != "primary" ||
		row[1].Text != "Grupo" || row[1].Style != "success" {
		t.Fatalf("linha dos botões do canal inesperada: %+v", row)
	}
	// Linha 3: extra sozinho, com a cor dele (depois da tira).
	row = keyboard.InlineKeyboard[2]
	if len(row) != 1 || row[0].Text != "Baixar agora" || row[0].Style != "danger" {
		t.Fatalf("linha do botão extra inesperada: %+v", row)
	}
	// Linha 2: reações escolhidas (não as salvas do canal) na
	// posição da tira do canal (abaixo da linha dele), vote:.
	row = keyboard.InlineKeyboard[1]
	if len(row) != 4 {
		t.Fatalf("esperava 4 reações, veio %+v", row)
	}
	for i, emoji := range []string{"❤️", "🔥", "👍", "😂"} {
		if row[i].Text != emoji || row[i].CallbackData != "vote:"+emoji {
			t.Fatalf("reação %d inesperada: %+v", i, row[i])
		}
	}
}

func TestBuildPublishMessageSemLegendaDoCanal(t *testing.T) {
	text, keyboard := BuildPublishMessage(publishTestChannel(), PublishInput{
		Text:                     "Post cru",
		UseChannelCaptionButtons: false,
		ExtraButtons: []dbmodels.Button{
			{NameButton: "Abrir", ButtonURL: "https://example.com"},
		},
		ReactionsEnabled: false,
		Reactions:        []string{"❤️"},
	})

	if text != "Post cru" {
		t.Fatalf("sem legenda do canal o texto é só o do usuário: %q", text)
	}
	if keyboard == nil || len(keyboard.InlineKeyboard) != 1 ||
		len(keyboard.InlineKeyboard[0]) != 1 || keyboard.InlineKeyboard[0][0].Text != "Abrir" {
		t.Fatalf("só o botão extra deveria entrar: %+v", keyboard)
	}
}

func TestBuildPublishMessageSemNada(t *testing.T) {
	text, keyboard := BuildPublishMessage(publishTestChannel(), PublishInput{
		Text:                     "Só texto",
		UseChannelCaptionButtons: false,
	})
	if text != "Só texto" || keyboard != nil {
		t.Fatalf("post cru sem extras não tem teclado: %q %+v", text, keyboard)
	}
}

type fakePostSender struct {
	message  *telego.SendMessageParams
	photo    *telego.SendPhotoParams
	video    *telego.SendVideoParams
	document *telego.SendDocumentParams
}

func (f *fakePostSender) SendMessage(_ context.Context, p *telego.SendMessageParams) (*telego.Message, error) {
	f.message = p
	return &telego.Message{MessageID: 10}, nil
}
func (f *fakePostSender) SendPhoto(_ context.Context, p *telego.SendPhotoParams) (*telego.Message, error) {
	f.photo = p
	return &telego.Message{MessageID: 11}, nil
}
func (f *fakePostSender) SendVideo(_ context.Context, p *telego.SendVideoParams) (*telego.Message, error) {
	f.video = p
	return &telego.Message{MessageID: 12}, nil
}
func (f *fakePostSender) SendDocument(_ context.Context, p *telego.SendDocumentParams) (*telego.Message, error) {
	f.document = p
	return &telego.Message{MessageID: 13}, nil
}

func TestPublishTextoEMidia(t *testing.T) {
	channel := publishTestChannel()

	sender := &fakePostSender{}
	id, err := Publish(context.Background(), sender, channel, PublishInput{
		Text: "Oi", UseChannelCaptionButtons: true,
	})
	if err != nil || id != 10 || sender.message == nil || sender.message.ChatID.ID != channel.ID {
		t.Fatalf("publicação de texto falhou: id=%d err=%v params=%+v", id, err, sender.message)
	}
	if !strings.Contains(sender.message.Text, "@teste") {
		t.Fatalf("legenda do canal deveria ir junto: %q", sender.message.Text)
	}

	for kind, wantID := range map[string]int{"photo": 11, "video": 12, "document": 13} {
		sender := &fakePostSender{}
		id, err := Publish(context.Background(), sender, channel, PublishInput{
			Text:  "Legenda do post",
			Media: &PublishMedia{Kind: kind, Filename: "arquivo.bin", Reader: strings.NewReader("dados")},
		})
		if err != nil || id != wantID {
			t.Fatalf("publicação de %s falhou: id=%d err=%v", kind, id, err)
		}
		if kind == "document" && (sender.document == nil || sender.document.Caption != "Legenda do post") {
			t.Fatalf("caption da mídia inesperada: %+v", sender.document)
		}
	}
}

func TestValidatePublishInput(t *testing.T) {
	cases := []struct {
		name  string
		input PublishInput
	}{
		{"vazio", PublishInput{}},
		{"extra sem nome", PublishInput{Text: "x", ExtraButtons: []dbmodels.Button{{ButtonURL: "https://example.com"}}}},
		{"extra URL inválida", PublishInput{Text: "x", ExtraButtons: []dbmodels.Button{{NameButton: "A", ButtonURL: "não é url"}}}},
		{"extra cor inválida", PublishInput{Text: "x", ExtraButtons: []dbmodels.Button{{NameButton: "A", ButtonURL: "https://example.com", Style: "rainbow"}}}},
		{"reações demais", PublishInput{Text: "x", ReactionsEnabled: true, Reactions: []string{"❤️", "🔥", "👍", "😂", "🎉", "💯"}}},
		{"mídia tipo inválido", PublishInput{Media: &PublishMedia{Kind: "sticker", Reader: strings.NewReader("x")}}},
	}
	for _, tc := range cases {
		if err := ValidatePublishInput(tc.input); err == nil {
			t.Errorf("%s: deveria ser recusado", tc.name)
		}
	}
	if err := ValidatePublishInput(PublishInput{Text: "ok"}); err != nil {
		t.Errorf("post simples deveria passar: %v", err)
	}
}

func TestPublishTextoLongoDemais(t *testing.T) {
	sender := &fakePostSender{}
	_, err := Publish(context.Background(), sender, publishTestChannel(), PublishInput{
		Text:  strings.Repeat("a", 2000),
		Media: &PublishMedia{Kind: "photo", Filename: "foto.jpg", Reader: strings.NewReader("x")},
	})
	if err == nil {
		t.Fatal("caption de mídia acima de 1024 deveria ser recusada antes de enviar")
	}
	if sender.photo != nil {
		t.Fatal("nada deveria ter sido enviado")
	}
}
