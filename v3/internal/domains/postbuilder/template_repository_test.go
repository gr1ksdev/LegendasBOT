package postbuilder

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/leirbagxis/FreddyBot/v3/internal/platform/database"
)

// TestTemplateRepository roda contra Postgres real (DATABASE_TEST_DSN).
func TestTemplateRepository(t *testing.T) {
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

	if _, err := pool.Exec(ctx, "TRUNCATE users, post_templates CASCADE"); err != nil {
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

	repo := NewTemplateRepository(pool)

	saved, err := repo.Save(ctx, 123, &Template{ID: uuid.NewString(), Name: "Meu template", Post: Post{Title: "oi", Buttons: []Button{{Text: "abrir", URL: "https://x.com"}}}})
	if err != nil {
		t.Fatalf("Save: %v", err)
	}

	list, err := repo.List(ctx, 123)
	if err != nil || len(list) != 1 || list[0].Name != "Meu template" {
		t.Fatalf("List = %+v, %v", list, err)
	}
	if other, _ := repo.List(ctx, 456); len(other) != 0 {
		t.Errorf("outro usuário listou %+v", other)
	}

	got, err := repo.Get(ctx, saved.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || got.UserID != 123 || got.Post.Title != "oi" || len(got.Post.Buttons) != 1 {
		t.Fatalf("Get = %+v", got)
	}

	if ok, _ := repo.Delete(ctx, 456, saved.ID); ok {
		t.Error("outro usuário não deveria apagar")
	}
	if ok, err := repo.Delete(ctx, 123, saved.ID); err != nil || !ok {
		t.Fatalf("Delete = %v, %v", ok, err)
	}
	if got, _ := repo.Get(ctx, saved.ID); got != nil {
		t.Errorf("template deveria ter sido apagado: %+v", got)
	}
}
