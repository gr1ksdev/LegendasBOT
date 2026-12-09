package users

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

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
	if _, err := pool.Exec(ctx, "TRUNCATE users CASCADE"); err != nil {
		t.Fatal(err)
	}

	repo := New(pool)

	missing, err := repo.Get(ctx, 123)
	if err != nil || missing != nil {
		t.Fatalf("Get inexistente = %v, %v", missing, err)
	}

	created, err := repo.Upsert(ctx, TelegramProfile{ID: 123, FirstName: "Ana", Username: "aninha", LanguageCode: "pt-br"})
	if err != nil {
		t.Fatalf("Upsert: %v", err)
	}
	if created.FirstName != "Ana" || created.Username != "aninha" || created.IsAdmin {
		t.Errorf("created = %+v", created)
	}

	// upsert não duplica e não apaga flags
	if err := repo.SetAdmin(ctx, 123, true); err != nil {
		t.Fatal(err)
	}
	updated, err := repo.Upsert(ctx, TelegramProfile{ID: 123, FirstName: "Ana Maria", Username: "ana"})
	if err != nil {
		t.Fatalf("Upsert 2: %v", err)
	}
	if updated.FirstName != "Ana Maria" || updated.Username != "ana" {
		t.Errorf("updated = %+v", updated)
	}
	if !updated.IsAdmin {
		t.Error("flag de admin deveria ser preservada no upsert")
	}

	if err := repo.SetBlacklisted(ctx, 123, true); err != nil {
		t.Fatal(err)
	}
	final, err := repo.Get(ctx, 123)
	if err != nil {
		t.Fatal(err)
	}
	if !final.IsBlacklisted {
		t.Errorf("final = %+v", final)
	}
}
