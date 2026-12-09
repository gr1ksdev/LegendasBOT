package events

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/leirbagxis/FreddyBot/v3/internal/platform/database"
)

// TestRepositoryRecordAndPurge roda contra Postgres real (DATABASE_TEST_DSN).
func TestRepositoryRecordAndPurge(t *testing.T) {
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
	if _, err := pool.Exec(ctx, "TRUNCATE channel_events"); err != nil {
		t.Fatal(err)
	}

	repo := New(pool)
	err = repo.Record(ctx, Event{
		ChannelID:         -100123,
		ChannelTitle:      "Anime Legends",
		OwnerID:           123,
		Source:            "channel_post",
		Type:              "post_processed",
		Status:            "success",
		MessageType:       "photo",
		TelegramMessageID: 42,
		Metadata:          map[string]any{"duration_ms": 312},
	})
	if err != nil {
		t.Fatalf("Record: %v", err)
	}

	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM channel_events WHERE channel_id = -100123").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("count = %d, quer 1", count)
	}

	var meta string
	if err := pool.QueryRow(ctx, "SELECT metadata::text FROM channel_events LIMIT 1").Scan(&meta); err != nil {
		t.Fatal(err)
	}
	if meta != `{"duration_ms": 312}` {
		t.Errorf("metadata = %s", meta)
	}

	// retenção: corte no futuro apaga tudo
	if err := repo.PurgeOlderThan(ctx, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM channel_events").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("após purge count = %d, quer 0", count)
	}
}
