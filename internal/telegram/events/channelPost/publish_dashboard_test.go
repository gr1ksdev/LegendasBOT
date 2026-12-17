package channelpost

import (
	"context"
	"strings"
	"testing"

	coretypes "github.com/leirbagxis/FreddyBot/internal/core/types"
	dbmodels "github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/mymmrac/telego"
)

func rowPtr(row int) *int { return &row }

func TestBuildPublishMessageExtrasAgrupadosPorLinha(t *testing.T) {
	_, keyboard := BuildPublishMessage(publishTestChannel(), PublishInput{
		Text:                     "Oi",
		UseChannelCaptionButtons: true,
		ExtraButtons: []dbmodels.Button{
			{NameButton: "C", ButtonURL: "https://example.com/c", PositionY: 1},
			{NameButton: "A", ButtonURL: "https://example.com/a", PositionY: 0},
			{NameButton: "B", ButtonURL: "https://example.com/b", PositionY: 0},
			{NameButton: "Solo", ButtonURL: "https://example.com/solo", PositionY: -1},
		},
		ReactionsEnabled: true,
		Reactions:        []string{"🔥"},
	})
	if keyboard == nil || len(keyboard.InlineKeyboard) != 5 {
		t.Fatalf("esperava canal + reações + 2 linhas de extras + solo: %+v", keyboard)
	}
	// Linha dos extras row=0 lado a lado, na ordem do array (A, B),
	// mesmo com C (row=1) vindo antes no array.
	if row := keyboard.InlineKeyboard[1]; len(row) != 1 || row[0].CallbackData != "vote:🔥" {
		t.Fatalf("tira de reações logo abaixo da linha do canal: %+v", row)
	}
	row := keyboard.InlineKeyboard[2]
	if len(row) != 2 || row[0].Text != "A" || row[1].Text != "B" {
		t.Fatalf("linha row=0 inesperada: %+v", row)
	}
	if row := keyboard.InlineKeyboard[3]; len(row) != 1 || row[0].Text != "C" {
		t.Fatalf("linha row=1 inesperada: %+v", row)
	}
	if row := keyboard.InlineKeyboard[4]; len(row) != 1 || row[0].Text != "Solo" {
		t.Fatalf("extra sem row deveria ter linha própria depois: %+v", row)
	}
}

func TestBuildPublishMessageExtrasSemRowUmPorLinha(t *testing.T) {
	_, keyboard := BuildPublishMessage(publishTestChannel(), PublishInput{
		Text: "Oi",
		ExtraButtons: []dbmodels.Button{
			{NameButton: "A", ButtonURL: "https://example.com/a", PositionY: -1},
			{NameButton: "B", ButtonURL: "https://example.com/b", PositionY: -1},
		},
	})
	if keyboard == nil || len(keyboard.InlineKeyboard) != 2 {
		t.Fatalf("sem row é um por linha (compat): %+v", keyboard)
	}
}

func TestValidatePublishInputExtraUsername(t *testing.T) {
	input := PublishInput{
		Text: "Oi",
		ExtraButtons: []dbmodels.Button{
			{NameButton: "Grupo", ButtonURL: "@grupo", PositionY: 0},
		},
	}
	if err := ValidatePublishInput(input); err != nil {
		t.Fatalf("@username válido deveria passar: %v", err)
	}
	if input.ExtraButtons[0].ButtonURL != "https://t.me/grupo" {
		t.Fatalf("@username deveria normalizar para t.me: %q", input.ExtraButtons[0].ButtonURL)
	}
	input.ExtraButtons[0].ButtonURL = "@abc"
	if err := ValidatePublishInput(input); err == nil {
		t.Fatal("@username curto deveria ser recusado")
	}
}

func TestDeterministicPostBuilderSessionID(t *testing.T) {
	req := coretypes.PublishPostRequest{
		Text:                     "Oi",
		UseChannelCaptionButtons: true,
		ExtraButtons: []coretypes.ExtraButtonRequest{
			{NameButton: "A", ButtonURL: "https://example.com", Row: rowPtr(0)},
		},
	}
	id1 := DeterministicPostBuilderSessionID(42, -100, req, "photo", "hash1", "material")
	id2 := DeterministicPostBuilderSessionID(42, -100, req, "photo", "hash1", "material")
	if id1 != id2 {
		t.Fatalf("mesmo post deveria gerar o mesmo código: %s vs %s", id1, id2)
	}
	if len(id1) != 17 || !strings.HasPrefix(id1, "d") {
		t.Fatalf("formato do id inesperado: %q", id1)
	}

	changed := req
	changed.Text = "Oi!"
	if DeterministicPostBuilderSessionID(42, -100, changed, "photo", "hash1", "material") == id1 {
		t.Fatal("texto alterado deveria gerar código novo")
	}
	changed = req
	changed.ExtraButtons = []coretypes.ExtraButtonRequest{
		{NameButton: "A", ButtonURL: "https://example.com", Row: rowPtr(1)},
	}
	if DeterministicPostBuilderSessionID(42, -100, changed, "photo", "hash1", "material") == id1 {
		t.Fatal("linha do botão alterada deveria gerar código novo")
	}
	if DeterministicPostBuilderSessionID(43, -100, req, "photo", "hash1", "material") == id1 {
		t.Fatal("outro usuário deveria gerar código diferente")
	}
	if DeterministicPostBuilderSessionID(42, -100, req, "photo", "hash2", "material") == id1 {
		t.Fatal("outra mídia deveria gerar código diferente")
	}
	if DeterministicPostBuilderSessionID(42, -100, req, "photo", "hash1", "outra-legenda") == id1 {
		t.Fatal("legenda/botões do canal alterados deveriam gerar código novo")
	}
	// Flag combinado vs separados resolvidos: mesmo código.
	separated := req
	separated.UseChannelCaptionButtons = false
	yes := true
	separated.UseChannelCaption = &yes
	separated.UseChannelButtons = &yes
	if DeterministicPostBuilderSessionID(42, -100, separated, "photo", "hash1", "material") != id1 {
		t.Fatal("combinado vs separados equivalentes deveriam gerar o mesmo código")
	}
}

func TestBuildPostBuilderStateCongelaPost(t *testing.T) {
	channel := publishTestChannel()
	req := coretypes.PublishPostRequest{
		Text:                     "Saiu vídeo novo",
		UseChannelCaptionButtons: true,
		ExtraButtons: []coretypes.ExtraButtonRequest{
			{NameButton: "Baixar", ButtonURL: "https://example.com/b", Style: "danger", Row: rowPtr(0)},
			{NameButton: "Assistir", ButtonURL: "https://example.com/a", Row: rowPtr(0)},
		},
		ReactionsEnabled: true,
		Reactions:        []string{"🔥", "❤️"},
	}
	state := BuildPostBuilderState(channel, req, "photo", "fid123")
	if state.Body != "Saiu vídeo novo" || state.Footer != channel.DefaultCaption.Caption {
		t.Fatalf("body/footer inesperados: %+v", state)
	}
	if state.MediaType != "photo" || state.MediaFileID != "fid123" || state.Reactions != "🔥,❤️" {
		t.Fatalf("mídia/reações inesperadas: %+v", state)
	}
	rows := state.ButtonRows()
	// Canal (Site, Grupo na grade) + extras lado a lado.
	if len(rows) != 2 || len(rows[0]) != 2 || len(rows[1]) != 2 {
		t.Fatalf("linhas inesperadas: %+v", rows)
	}
	if rows[0][0].Text != "Site" || rows[0][1].Text != "Grupo" {
		t.Fatalf("botões do canal fora de ordem: %+v", rows[0])
	}
	if rows[1][0].Text != "Baixar" || rows[1][0].Style != "danger" || rows[1][1].Text != "Assistir" {
		t.Fatalf("extras inesperados: %+v", rows[1])
	}
}

func TestPublishDashboardSnapshotFiel(t *testing.T) {
	channel := publishTestChannel()
	snap := coretypes.DashboardPostSnapshot{
		Kind:    coretypes.DashboardPostSnapshotKind,
		Version: coretypes.DashboardPostSnapshotVersion,
		PublishPostRequest: coretypes.PublishPostRequest{
			Text:                     "Agendado",
			UseChannelCaptionButtons: true,
			ExtraButtons: []coretypes.ExtraButtonRequest{
				{NameButton: "A", ButtonURL: "https://example.com/a", Row: rowPtr(0)},
				{NameButton: "B", ButtonURL: "https://example.com/b", Row: rowPtr(0)},
			},
			ReactionsEnabled: true,
			Reactions:        []string{"🔥"},
		},
		MediaFileID: "fid-foto",
		MediaType:   "photo",
	}
	sender := &fakePostSender{}
	id, err := PublishDashboardSnapshot(context.Background(), sender, channel, snap)
	if err != nil || id != 11 {
		t.Fatalf("snapshot deveria publicar como foto: id=%d err=%v", id, err)
	}
	if sender.photo == nil || sender.photo.Photo.FileID != "fid-foto" {
		t.Fatalf("file_id congelado deveria ir no envio: %+v", sender.photo)
	}
	// Legenda do canal resolvida na hora (a atual do canal).
	if !strings.Contains(sender.photo.Caption, "Agendado") ||
		!strings.Contains(sender.photo.Caption, channel.DefaultCaption.Caption) {
		t.Fatalf("caption inesperada: %q", sender.photo.Caption)
	}
	kb, ok := sender.photo.ReplyMarkup.(*telego.InlineKeyboardMarkup)
	if !ok || kb == nil || len(kb.InlineKeyboard) != 3 {
		t.Fatalf("teclado inesperado: %+v", sender.photo.ReplyMarkup)
	}
	// Tira na posição do canal (abaixo da linha dele), extras depois.
	if row := kb.InlineKeyboard[1]; len(row) != 1 || row[0].CallbackData != "vote:🔥" {
		t.Fatalf("tira de reações do snapshot fora da posição: %+v", row)
	}
	if row := kb.InlineKeyboard[2]; len(row) != 2 || row[0].Text != "A" || row[1].Text != "B" {
		t.Fatalf("extras do snapshot deveriam ficar lado a lado: %+v", row)
	}
}

// A sessão do PostBuilder congela a posição da tira entre as
// linhas do canal (índice comprimido); sem botões do canal, nil
// mantém as reações embaixo de tudo.
func TestBuildPostBuilderStateReactionRow(t *testing.T) {
	channel := publishTestChannel() // 1 linha de botões (Y=0)
	channel.Buttons = append(channel.Buttons, dbmodels.Button{
		NameButton: "VIP", ButtonURL: "https://example.com/vip", PositionX: 0, PositionY: 2,
	})
	req := coretypes.PublishPostRequest{
		Text:                     "Oi",
		UseChannelCaptionButtons: true,
		ReactionsEnabled:         true,
		Reactions:                []string{"🔥"},
	}
	for pos, want := range map[int]int{0: 0, 1: 1, 2: 1, 3: 2, 9: 2} {
		channel.ReactionPosition = pos
		state := BuildPostBuilderState(channel, req, "", "")
		if state.ReactionRow == nil || *state.ReactionRow != want {
			t.Fatalf("pos %d: ReactionRow = %v, quer %d", pos, state.ReactionRow, want)
		}
	}
	req.UseChannelCaptionButtons = false
	channel.ReactionPosition = 0
	if state := BuildPostBuilderState(channel, req, "", ""); state.ReactionRow != nil {
		t.Fatalf("sem botões do canal ReactionRow deveria ser nil: %v", *state.ReactionRow)
	}
}

// Sessão existente só é renovada se o conteúdo confere com o post
// esperado (colisão/adulteração não devolve código de outro post).
func TestPostBuilderStateMatches(t *testing.T) {
	channel := publishTestChannel()
	req := coretypes.PublishPostRequest{Text: "Oi", UseChannelCaptionButtons: true}
	expected := BuildPostBuilderState(channel, req, "photo", "")
	expected.OwnerID = 42
	expected.ChannelID = channel.ID

	existing := expected
	existing.MediaFileID = "file-id-do-staging"
	if !PostBuilderStateMatches(&existing, expected) {
		t.Fatal("sessão igual com file_id deveria conferir")
	}
	adulterada := existing
	adulterada.Body = "outro post"
	if PostBuilderStateMatches(&adulterada, expected) {
		t.Fatal("sessão com corpo diferente conferiu")
	}
	semMidia := existing
	semMidia.MediaFileID = ""
	if PostBuilderStateMatches(&semMidia, expected) {
		t.Fatal("sessão sem file_id de mídia conferiu")
	}
	outroDono := existing
	outroDono.OwnerID = 99
	if PostBuilderStateMatches(&outroDono, expected) {
		t.Fatal("sessão de outro dono conferiu")
	}
}
