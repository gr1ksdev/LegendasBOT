package channels

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/leirbagxis/FreddyBot/v3/internal/domains/channelpost"
	"github.com/leirbagxis/FreddyBot/v3/internal/platform/database"
)

// TestServiceLifecycle roda contra Postgres real (DATABASE_TEST_DSN).
func TestServiceLifecycle(t *testing.T) {
	dsn := os.Getenv("DATABASE_TEST_DSN")
	if dsn == "" {
		t.Skip("DATABASE_TEST_DSN não definido")
	}

	ctx := context.Background()
	if err := database.Migrate(dsn); err != nil {
		t.Fatalf("migrar: %v", err)
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	if _, err := pool.Exec(ctx, "TRUNCATE users, channels CASCADE"); err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{
		`INSERT INTO users (user_id, first_name) VALUES (123, 'Ana')`,
		`INSERT INTO users (user_id, first_name) VALUES (456, 'João')`,
	} {
		if _, err := pool.Exec(ctx, u); err != nil {
			t.Fatal(err)
		}
	}

	svc := NewService(pool)
	info := ChannelInfo{
		ID:             -100999,
		Title:          "Canal Teste",
		Username:       "canalteste",
		InviteURL:      "https://t.me/canalteste",
		DefaultCaption: "legenda padrão",
	}

	if err := svc.Create(ctx, info, 123); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := svc.Create(ctx, info, 123); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicado: esperava ErrConflict, obteve %v", err)
	}

	if n, err := svc.CountByOwner(ctx, 123); err != nil || n != 1 {
		t.Fatalf("CountByOwner = %d, %v", n, err)
	}

	// legenda e permissões criadas
	var captions, buttons, perms int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM captions WHERE channel_id = -100999 AND kind = 'default'").Scan(&captions); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM caption_buttons WHERE label = 'Canal Teste'").Scan(&buttons); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM message_permissions").Scan(&perms); err != nil {
		t.Fatal(err)
	}
	if captions != 1 || buttons != 1 || perms != 1 {
		t.Errorf("captions=%d buttons=%d perms=%d", captions, buttons, perms)
	}

	// não-dono não transfere
	if err := svc.Transfer(ctx, 456, -100999, 456, false); !errors.Is(err, ErrForbidden) {
		t.Fatalf("esperava ErrForbidden, obteve %v", err)
	}
	// dono transfere
	if err := svc.Transfer(ctx, 123, -100999, 456, false); err != nil {
		t.Fatalf("Transfer: %v", err)
	}
	// antigo dono não remove mais
	if err := svc.Delete(ctx, 123, -100999, false); !errors.Is(err, ErrForbidden) {
		t.Fatalf("esperava ErrForbidden, obteve %v", err)
	}
	// novo dono remove
	if err := svc.Delete(ctx, 456, -100999, false); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if n, _ := svc.CountByOwner(ctx, 456); n != 0 {
		t.Fatalf("canal deveria ter sido removido, restam %d", n)
	}

	// privilegiado opera canal de terceiro
	if err := svc.Create(ctx, ChannelInfo{ID: -100888, Title: "Outro", DefaultCaption: "x"}, 123); err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(ctx, 999, -100888, true); err != nil {
		t.Fatalf("delete privilegiado: %v", err)
	}
}

// TestServiceUpdateCaption roda contra Postgres real (DATABASE_TEST_DSN).
func TestServiceUpdateCaption(t *testing.T) {
	dsn := os.Getenv("DATABASE_TEST_DSN")
	if dsn == "" {
		t.Skip("DATABASE_TEST_DSN não definido")
	}

	ctx := context.Background()
	if err := database.Migrate(dsn); err != nil {
		t.Fatalf("migrar: %v", err)
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	if _, err := pool.Exec(ctx, "TRUNCATE users, channels CASCADE"); err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{
		`INSERT INTO users (user_id, first_name) VALUES (123, 'Ana')`,
		`INSERT INTO users (user_id, first_name) VALUES (456, 'João')`,
	} {
		if _, err := pool.Exec(ctx, u); err != nil {
			t.Fatal(err)
		}
	}

	svc := NewService(pool)
	if err := svc.Create(ctx, ChannelInfo{ID: -100777, Title: "Canal", DefaultCaption: "antiga"}, 123); err != nil {
		t.Fatalf("Create: %v", err)
	}

	if err := svc.UpdateCaption(ctx, 456, -100777, "hack", false); !errors.Is(err, ErrForbidden) {
		t.Fatalf("esperava ErrForbidden, obteve %v", err)
	}
	if err := svc.UpdateCaption(ctx, 123, -100404, "x", true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("esperava ErrNotFound, obteve %v", err)
	}
	if err := svc.UpdateCaption(ctx, 123, -100777, "nova legenda", false); err != nil {
		t.Fatalf("UpdateCaption: %v", err)
	}

	ch, err := svc.GetForOwner(ctx, 123, -100777)
	if err != nil {
		t.Fatal(err)
	}
	if ch.DefaultCaption == nil || ch.DefaultCaption.Text != "nova legenda" || ch.DefaultCaption.LinkPreview {
		t.Fatalf("caption = %+v", ch.DefaultCaption)
	}

	summaries, err := svc.ListSummaries(ctx, 123)
	if err != nil || len(summaries) != 1 || summaries[0].Title != "Canal" {
		t.Fatalf("summaries = %+v, %v", summaries, err)
	}
}

// TestServiceButtonsAndPermissions roda contra Postgres real (DATABASE_TEST_DSN).
func TestServiceButtonsAndPermissions(t *testing.T) {
	dsn := os.Getenv("DATABASE_TEST_DSN")
	if dsn == "" {
		t.Skip("DATABASE_TEST_DSN não definido")
	}

	ctx := context.Background()
	if err := database.Migrate(dsn); err != nil {
		t.Fatalf("migrar: %v", err)
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	if _, err := pool.Exec(ctx, "TRUNCATE users, channels CASCADE"); err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{
		`INSERT INTO users (user_id, first_name) VALUES (123, 'Ana')`,
		`INSERT INTO users (user_id, first_name) VALUES (456, 'João')`,
	} {
		if _, err := pool.Exec(ctx, u); err != nil {
			t.Fatal(err)
		}
	}

	svc := NewService(pool)
	if err := svc.Create(ctx, ChannelInfo{ID: -100777, Title: "Canal", InviteURL: "https://t.me/canal", DefaultCaption: "legenda"}, 123); err != nil {
		t.Fatalf("Create: %v", err)
	}

	// cria um botão extra
	if err := svc.CreateButton(ctx, 123, -100777, ButtonInput{Label: "Extra", URL: "@canal", Row: 1, Col: 0}); err != nil {
		t.Fatalf("CreateButton: %v", err)
	}
	if err := svc.CreateButton(ctx, 123, -100777, ButtonInput{Label: "", URL: "https://x.com"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("esperava ErrInvalidInput, obteve %v", err)
	}
	if err := svc.CreateButton(ctx, 456, -100777, ButtonInput{Label: "X", URL: "https://x.com"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("esperava ErrForbidden, obteve %v", err)
	}

	ch, err := svc.GetForOwner(ctx, 123, -100777)
	if err != nil {
		t.Fatal(err)
	}
	if len(ch.Buttons) != 2 {
		t.Fatalf("buttons = %+v", ch.Buttons)
	}
	var extraID string
	for _, b := range ch.Buttons {
		if b.Label == "Extra" {
			extraID = b.ID
		}
	}
	if extraID == "" {
		t.Fatalf("botão Extra não encontrado: %+v", ch.Buttons)
	}

	// atualiza rótulo/URL e reposiciona
	if err := svc.UpdateButton(ctx, 123, -100777, extraID, ButtonInput{Label: "Extra2", URL: "https://t.me/outro", Row: 2, Col: 1}); err != nil {
		t.Fatalf("UpdateButton: %v", err)
	}
	if err := svc.UpdateButtonsLayout(ctx, 123, -100777, []ButtonPosition{{ID: extraID, Row: 3, Col: 0}}); err != nil {
		t.Fatalf("UpdateButtonsLayout: %v", err)
	}

	ch, _ = svc.GetForOwner(ctx, 123, -100777)
	found := false
	for _, b := range ch.Buttons {
		if b.ID == extraID && b.Label == "Extra2" && b.Row == 3 {
			found = true
		}
	}
	if !found {
		t.Fatalf("botão atualizado não encontrado: %+v", ch.Buttons)
	}

	// permissões
	if err := svc.UpdateMessagePermissions(ctx, 123, -100777, channelpost.MessagePermissions{Message: true, Photo: false, GIF: true}); err != nil {
		t.Fatalf("UpdateMessagePermissions: %v", err)
	}
	if err := svc.UpdateButtonPermissions(ctx, 123, -100777, channelpost.ButtonPermissions{Message: true, Video: false}); err != nil {
		t.Fatalf("UpdateButtonPermissions: %v", err)
	}
	ch, _ = svc.GetForOwner(ctx, 123, -100777)
	if ch.MessagePermissions == nil || !ch.MessagePermissions.Message || ch.MessagePermissions.Photo || !ch.MessagePermissions.GIF {
		t.Fatalf("message perms = %+v", ch.MessagePermissions)
	}
	if ch.ButtonPermissions == nil || !ch.ButtonPermissions.Message || ch.ButtonPermissions.Video {
		t.Fatalf("button perms = %+v", ch.ButtonPermissions)
	}

	// remove o botão
	if err := svc.DeleteButton(ctx, 123, -100777, extraID); err != nil {
		t.Fatalf("DeleteButton: %v", err)
	}
	ch, _ = svc.GetForOwner(ctx, 123, -100777)
	if len(ch.Buttons) != 1 {
		t.Fatalf("buttons após delete = %+v", ch.Buttons)
	}
}
