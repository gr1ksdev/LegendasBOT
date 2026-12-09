package accounts

import (
	"bytes"
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/leirbagxis/FreddyBot/v3/internal/platform/crypto"
	"github.com/leirbagxis/FreddyBot/v3/internal/platform/database"
)

// TestRepository roda contra Postgres real (DATABASE_TEST_DSN).
func TestRepository(t *testing.T) {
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

	if _, err := pool.Exec(ctx, "TRUNCATE users, connected_accounts, admin_mtproto_accounts CASCADE"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO users (user_id, first_name) VALUES (123, 'Ana')"); err != nil {
		t.Fatal(err)
	}

	c, err := crypto.New("segredo-de-teste-para-sessao")
	if err != nil {
		t.Fatal(err)
	}
	repo, err := NewRepository(pool, c)
	if err != nil {
		t.Fatal(err)
	}

	// conta do usuário
	session := []byte("sessão-mtproto-binária")
	if _, err := repo.SaveSession(ctx, ConnectedAccount{UserID: 123, TelegramUserID: 555, Username: "ana"}, session); err != nil {
		t.Fatalf("SaveSession: %v", err)
	}

	// o banco guarda cifrado, nunca o valor original
	var stored []byte
	if err := pool.QueryRow(ctx, "SELECT session FROM connected_accounts WHERE user_id = 123").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(stored, session) {
		t.Fatal("sessão gravada em claro")
	}

	loaded, acc, err := repo.LoadSession(ctx, 123)
	if err != nil {
		t.Fatalf("LoadSession: %v", err)
	}
	if !bytes.Equal(loaded, session) || acc == nil || acc.TelegramUserID != 555 {
		t.Fatalf("loaded = %q, acc = %+v", loaded, acc)
	}

	if ok, err := repo.Delete(ctx, 123); err != nil || !ok {
		t.Fatalf("Delete = %v, %v", ok, err)
	}
	if session, acc, _ := repo.LoadSession(ctx, 123); session != nil || acc != nil {
		t.Fatal("conta deveria ter sido removida")
	}

	// conta admin
	saved, err := repo.SaveAdminSession(ctx, AdminAccount{TelegramUserID: 999, Username: "admin", Phone: "+55"}, []byte("admin-session"))
	if err != nil {
		t.Fatalf("SaveAdminSession: %v", err)
	}

	adminSession, adminID, err := repo.AdminSession(ctx)
	if err != nil || adminID != saved.ID || !bytes.Equal(adminSession, []byte("admin-session")) {
		t.Fatalf("AdminSession = %q, %q, %v", adminSession, adminID, err)
	}

	if err := repo.ToggleAdminAccount(ctx, saved.ID); err != nil {
		t.Fatal(err)
	}
	if session, _, _ := repo.AdminSession(ctx); session != nil {
		t.Error("conta desabilitada não deveria retornar sessão")
	}

	list, err := repo.ListAdminAccounts(ctx)
	if err != nil || len(list) != 1 || list[0].Enabled {
		t.Fatalf("list = %+v, %v", list, err)
	}
}
