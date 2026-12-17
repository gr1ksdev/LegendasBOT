package channelpost

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/leirbagxis/FreddyBot/internal/core/services"
	dbmodels "github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
	"github.com/leirbagxis/FreddyBot/internal/utils"
	"github.com/mymmrac/telego"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestExtractPrefixInicioHifenAcentoCase(t *testing.T) {
	cases := map[string]string{
		"!meu-código texto":   "meu-código",
		"!AÇÃO texto":         "AÇÃO",
		"!codigo":             "codigo",
		"!codigo\ntexto":      "codigo",
		"<b>!codigo</b> oi":   "codigo",
		"texto !codigo meio":  "",
		"oi!codigo":           "",
		"! codigo":            "",
		"!codigo, texto":      "",
		"!meu_codigo-2 texto": "meu_codigo-2",
	}
	for in, want := range cases {
		if got := extractPrefix(in); got != want {
			t.Errorf("extractPrefix(%q) = %q, quer %q", in, got, want)
		}
	}
	if got := removePrefix("!meu-código texto", "meu-código"); got != "texto" {
		t.Errorf("removePrefix = %q", got)
	}
}

func transformContext(channel *dbmodels.Channel, msgType MessageType, text, caption string) *ProcessingContextTelego {
	return &ProcessingContextTelego{
		Ctx:         context.Background(),
		MessageType: msgType,
		Channel:     channel,
		Permissions: &PermissionCheckResult{CanEdit: true, CanAddButtons: true, CanAddReactions: true, CanUseLinkPreview: true},
		Update: telego.Update{ChannelPost: &telego.Message{
			MessageID: 1,
			Chat:      telego.Chat{ID: channel.ID},
			Text:      text,
			Caption:   caption,
		}},
	}
}

// A9: legenda longa em mídia não estoura mais o teto de 1024 —
// fallback preserva o post original sem a legenda.
func TestStageTransformFallbackLimiteMidia(t *testing.T) {
	channel := &dbmodels.Channel{
		ID: -9101, OwnerID: 42,
		DefaultCaption: &dbmodels.DefaultCaption{Caption: strings.Repeat("legenda ", 300)},
	}
	pCtx := transformContext(channel, MessageTypePhoto, "", "foto do dia")
	if err := StageTransformTelego(Deps{})(pCtx); err != nil {
		t.Fatal(err)
	}
	if pCtx.FormattedText != "foto do dia" {
		t.Fatalf("fallback deveria preservar o original, veio %d runes", utils.VisibleRunes(pCtx.FormattedText))
	}
	if !utils.FitsTelegramLimit(pCtx.FormattedText, true) {
		t.Fatal("texto final acima do teto de mídia")
	}
}

// Mídia sem texto original: legenda truncada no teto, não vazia.
func TestStageTransformFallbackSemTextoOriginal(t *testing.T) {
	channel := &dbmodels.Channel{
		ID: -9102, OwnerID: 42,
		DefaultCaption: &dbmodels.DefaultCaption{Caption: strings.Repeat("x", 3000)},
	}
	pCtx := transformContext(channel, MessageTypePhoto, "", "")
	if err := StageTransformTelego(Deps{})(pCtx); err != nil {
		t.Fatal(err)
	}
	if utils.VisibleRunes(pCtx.FormattedText) != utils.TelegramCaptionMaxRunes {
		t.Fatalf("legenda truncada = %d runes", utils.VisibleRunes(pCtx.FormattedText))
	}
}

// Texto: composto acima de 4096 cai para o original.
func TestStageTransformFallbackLimiteTexto(t *testing.T) {
	channel := &dbmodels.Channel{
		ID: -9103, OwnerID: 42,
		DefaultCaption: &dbmodels.DefaultCaption{Caption: strings.Repeat("y", 2000)},
	}
	original := strings.Repeat("a", 3000)
	pCtx := transformContext(channel, MessageTypeText, original, "")
	if err := StageTransformTelego(Deps{})(pCtx); err != nil {
		t.Fatal(err)
	}
	if pCtx.FormattedText != original {
		t.Fatalf("fallback texto = %d runes", utils.VisibleRunes(pCtx.FormattedText))
	}
}

// Template !codigo com hífen/acento/case dispara no início e as
// reações do template substituem a tira do canal.
func TestTemplateGatilhoEReacoesAplicadas(t *testing.T) {
	dsn := fmt.Sprintf("file:channelpost-template-%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&dbmodels.UserCaptionTemplate{}, &dbmodels.UserCaptionTemplateButton{}); err != nil {
		t.Fatal(err)
	}
	svc := services.NewUserCaptionTemplateService(repositories.NewUserCaptionTemplateRepository(db))
	ctx := context.Background()
	if _, err := svc.Create(ctx, 42, "Meu-Código", "legenda do template", "🚀,💯"); err != nil {
		t.Fatal(err)
	}

	channel := &dbmodels.Channel{
		ID: -9104, OwnerID: 42, Reactions: "🔥",
		DefaultCaption: &dbmodels.DefaultCaption{Caption: "legenda padrão"},
	}
	deps := Deps{UserCaptionTemplateService: svc}
	pCtx := transformContext(channel, MessageTypeText, "!MEU-CÓDIGO post de hoje", "")
	if err := StageTransformTelego(deps)(pCtx); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(pCtx.FormattedText, "post de hoje") || !strings.Contains(pCtx.FormattedText, "legenda do template") {
		t.Fatalf("template não aplicado: %q", pCtx.FormattedText)
	}
	if strings.Contains(pCtx.FormattedText, "MEU-CÓDIGO") {
		t.Fatalf("gatilho ficou no texto: %q", pCtx.FormattedText)
	}
	if err := StageDecorateTelego(deps)(pCtx); err != nil {
		t.Fatal(err)
	}
	if pCtx.FinalKeyboard == nil {
		t.Fatal("teclado deveria ter a tira do template")
	}
	var callbacks []string
	for _, row := range pCtx.FinalKeyboard.InlineKeyboard {
		for _, btn := range row {
			callbacks = append(callbacks, btn.CallbackData)
		}
	}
	joined := strings.Join(callbacks, " ")
	if !strings.Contains(joined, "vote:🚀") || strings.Contains(joined, "vote:🔥") {
		t.Fatalf("reações do template não substituíram a tira: %v", callbacks)
	}

	// Gatilho no meio da frase não dispara nem some.
	pCtx2 := transformContext(channel, MessageTypeText, "post !meu-código de hoje", "")
	if err := StageTransformTelego(deps)(pCtx2); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(pCtx2.FormattedText, "!meu-código") || strings.Contains(pCtx2.FormattedText, "legenda do template") {
		t.Fatalf("gatilho no meio disparou: %q", pCtx2.FormattedText)
	}
}

// Tira: ordenação por X dentro da linha e teto de reações/callback.
func TestKeyboardOrdenaXELimitaReacoes(t *testing.T) {
	buttons := []dbmodels.Button{
		{NameButton: "C", ButtonURL: "https://example.com/c", PositionX: 2, PositionY: 0},
		{NameButton: "A", ButtonURL: "https://example.com/a", PositionX: 0, PositionY: 0},
		{NameButton: "B", ButtonURL: "https://example.com/b", PositionX: 1, PositionY: 0},
	}
	channel := &dbmodels.Channel{
		ID: -9105, ReactionPosition: 1,
		Reactions: "🔥,❤️,👍,😂,🎉,😮,😢,👏,🚀,💯," + strings.Repeat("🔥", 30),
	}
	kb := CreateInlineKeyboardTelego(buttons, nil, channel, MessageTypeText)
	if kb == nil || len(kb.InlineKeyboard) != 2 {
		t.Fatalf("teclado = %+v", kb)
	}
	var order []string
	for _, btn := range kb.InlineKeyboard[0] {
		order = append(order, btn.Text)
	}
	if strings.Join(order, "") != "ABC" {
		t.Fatalf("ordem da linha = %v", order)
	}
	if len(kb.InlineKeyboard[1]) != MaxReactionButtons {
		t.Fatalf("tira com %d botões, teto %d", len(kb.InlineKeyboard[1]), MaxReactionButtons)
	}
	for _, btn := range kb.InlineKeyboard[1] {
		if len(btn.CallbackData) > 64 {
			t.Fatalf("callback acima de 64B: %q", btn.CallbackData)
		}
	}
}

// Dashboard-backend: teto conta visível, não tags.
func TestValidatePublishTextLengthVisivel(t *testing.T) {
	text := "<b>" + strings.Repeat("a", 1024) + "</b>"
	if err := ValidatePublishTextLength(text, true); err != nil {
		t.Fatalf("1024 visíveis com tags recusado: %v", err)
	}
	if err := ValidatePublishTextLength(strings.Repeat("a", 1025), true); err == nil {
		t.Fatal("1025 visíveis aceito em mídia")
	}
}

// Goroutine de limpeza do media group para no shutdown.
func TestMediaGroupCleanupStop(t *testing.T) {
	mgm := &MediaGroupManagerTelego{done: make(chan struct{})}
	done := make(chan struct{})
	go func() {
		mgm.cleanupRoutine()
		close(done)
	}()
	mgm.Stop()
	mgm.Stop() // idempotente
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("cleanupRoutine não parou")
	}
}
