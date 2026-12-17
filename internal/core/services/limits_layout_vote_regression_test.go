package services

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/core/types"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func setupLimitsTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:limits-test-%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(
		&models.Channel{}, &models.Button{}, &models.CustomCaption{}, &models.CustomCaptionButton{},
		&models.UserCaptionTemplate{}, &models.UserCaptionTemplateButton{}, &models.Vote{},
	); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestValidateCodeHifenAcento(t *testing.T) {
	for _, ok := range []string{"meu-código", "AÇÃO", "codigo_2", "!promo"} {
		if err := validateCode(ok); err != nil {
			t.Errorf("validateCode(%q) recusado: %v", ok, err)
		}
	}
	for _, bad := range []string{"com espaço", "-comeca-hifen", "termina-", "com!exclamacao", ""} {
		if err := validateCode(bad); err == nil {
			t.Errorf("validateCode(%q) aceito", bad)
		}
	}
	if got := normalizeTriggerCode(" !Meu-Código "); got != "meu-código" {
		t.Fatalf("normalize = %q", got)
	}
}

func TestValidateReactionsListTeto(t *testing.T) {
	if _, err := validateReactionsList("🔥,❤️,👍,😂,🎉,😮,😢,👏,🚀"); err == nil {
		t.Fatal("9 reações aceitas")
	}
	if _, err := validateReactionsList(strings.Repeat("🔥", 30)); err == nil {
		t.Fatal("callback acima de 64B aceito")
	}
	canonical, err := validateReactionsList(" 🔥 , 🔥 ,❤️ ")
	if err != nil || canonical != "🔥,❤️" {
		t.Fatalf("canonical = %q err=%v", canonical, err)
	}
}

// Layout parcial movendo botão para a célula de um omitido é
// conflito (antes deixava célula duplicada); botão inexistente
// também (antes RowsAffected ignorado = sucesso parcial).
func TestUpdateButtonsLayoutConflitos(t *testing.T) {
	db := setupLimitsTestDB(t)
	ctx := context.Background()
	if err := db.Create(&models.Channel{ID: -1001, OwnerID: 42}).Error; err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{"b1", "b2"} {
		if err := db.Create(&models.Button{
			ButtonID: id, OwnerChannelID: -1001, NameButton: id,
			ButtonURL: "https://example.com", PositionX: i, PositionY: 0,
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	svc := NewButtonService(repositories.NewButtonRepository(db),
		repositories.NewChannelRepository(db), repositories.NewCustomCaptionRepository(db), &cache.Service{})

	x1 := 1
	_, err := svc.UpdateButtonsLayout(ctx, -1001, types.UpdateLayoutRequest{
		Layout: [][]types.ButtonLayoutItem{{{ID: "b1", PositionX: &x1}}},
	})
	if err == nil {
		t.Fatal("layout parcial colidindo com omitido aceito")
	}
	_, err = svc.UpdateButtonsLayout(ctx, -1001, types.UpdateLayoutRequest{
		Layout: [][]types.ButtonLayoutItem{{{ID: "fantasma"}}},
	})
	if err == nil {
		t.Fatal("layout com botão inexistente aceito")
	}
	// Layout completo válido continua salvando.
	if _, err := svc.UpdateButtonsLayout(ctx, -1001, types.UpdateLayoutRequest{
		Layout: [][]types.ButtonLayoutItem{{{ID: "b2"}, {ID: "b1"}}},
	}); err != nil {
		t.Fatalf("layout válido recusado: %v", err)
	}
	var b1 models.Button
	if err := db.Where("button_id = ?", "b1").First(&b1).Error; err != nil || b1.PositionX != 1 {
		t.Fatalf("b1 = %+v err=%v", b1, err)
	}
}

// Teto de botões: no limite, criar é recusado (count+create na
// mesma transação com lock; concorrência real é do Postgres).
func TestCreateButtonTeto(t *testing.T) {
	db := setupLimitsTestDB(t)
	ctx := context.Background()
	if err := db.Create(&models.Channel{ID: -1002, OwnerID: 42}).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxButtonsPerChannel; i++ {
		if err := db.Create(&models.Button{
			ButtonID: fmt.Sprintf("b%d", i), OwnerChannelID: -1002,
			NameButton: "x", ButtonURL: "https://example.com",
			PositionX: i % 3, PositionY: i / 3,
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	svc := NewButtonService(repositories.NewButtonRepository(db),
		repositories.NewChannelRepository(db), repositories.NewCustomCaptionRepository(db), &cache.Service{})
	if _, err := svc.CreateButton(ctx, -1002, types.ButtonCreateRequest{
		NameButton: "extra", ButtonURL: "https://example.com",
	}); err == nil {
		t.Fatal("botão acima do teto criado")
	}
}

// Template: código normalizado, duplicado case-insensitive
// recusado, reações validadas e busca por caixa diferente.
func TestUserCaptionTemplateCodigoEReacoes(t *testing.T) {
	db := setupLimitsTestDB(t)
	ctx := context.Background()
	svc := NewUserCaptionTemplateService(repositories.NewUserCaptionTemplateRepository(db))

	tpl, err := svc.Create(ctx, 42, "Meu-Código", "legenda", "🚀,💯")
	if err != nil {
		t.Fatal(err)
	}
	if tpl.Code != "meu-código" {
		t.Fatalf("code gravado = %q", tpl.Code)
	}
	if _, err := svc.Create(ctx, 42, "MEU-CÓDIGO", "outra", ""); err == nil {
		t.Fatal("duplicado case-insensitive aceito")
	}
	if _, err := svc.Create(ctx, 42, "outro", "legenda", "🔥,❤️,👍,😂,🎉,😮,😢,👏,🚀"); err == nil {
		t.Fatal("reações acima do teto aceitas no template")
	}
	found, err := svc.GetByUserAndCode(ctx, 42, "MEU-CÓDIGO")
	if err != nil || found == nil || found.ID != tpl.ID {
		t.Fatalf("busca case-insensitive = %+v err=%v", found, err)
	}
	// Botão inexistente no update/delete não é sucesso silencioso.
	if err := svc.UpdateButton(ctx, tpl.ID, "fantasma", "x", "https://example.com", ""); err == nil {
		t.Fatal("update de botão inexistente aceito")
	}
	if err := svc.DeleteButton(ctx, tpl.ID, "fantasma"); err == nil {
		t.Fatal("delete de botão inexistente aceito")
	}
}

// Voto: toggle devolve contagens consistentes da mesma transação.
func TestToggleVoteContagens(t *testing.T) {
	db := setupLimitsTestDB(t)
	ctx := context.Background()
	svc := NewVoteService(repositories.NewVoteRepository(db))

	added, count, counts, err := svc.ToggleVote(ctx, -1001, 7, "", 1, "🔥")
	if err != nil || !added || count != 1 || counts["🔥"] != 1 {
		t.Fatalf("voto1 = %v %d %v err=%v", added, count, counts, err)
	}
	if _, _, counts, err = svc.ToggleVote(ctx, -1001, 7, "", 2, "❤️"); err != nil || counts["🔥"] != 1 || counts["❤️"] != 1 {
		t.Fatalf("voto2 counts = %v err=%v", counts, err)
	}
	// Troca de emoji do mesmo usuário move a contagem.
	added, _, counts, err = svc.ToggleVote(ctx, -1001, 7, "", 1, "❤️")
	if err != nil || !added || counts["🔥"] != 0 || counts["❤️"] != 2 {
		t.Fatalf("troca = %v %v err=%v", added, counts, err)
	}
	// Toggle off.
	added, _, counts, err = svc.ToggleVote(ctx, -1001, 7, "", 1, "❤️")
	if err != nil || added || counts["❤️"] != 1 {
		t.Fatalf("toggle off = %v %v err=%v", added, counts, err)
	}
}
