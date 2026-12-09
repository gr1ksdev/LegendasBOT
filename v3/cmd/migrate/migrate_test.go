package main

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/leirbagxis/FreddyBot/v3/internal/platform/database"
)

// TestMigrateEndToEnd roda a migração de um SQLite sintético da v2 para um
// Postgres real da v3. É pulado quando MIGRATE_TEST_TARGET_DSN não está setado
// (CI hermético), e executado manualmente contra um container Postgres.
func TestMigrateEndToEnd(t *testing.T) {
	targetDSN := os.Getenv("MIGRATE_TEST_TARGET_DSN")
	if targetDSN == "" {
		t.Skip("MIGRATE_TEST_TARGET_DSN não definido")
	}

	ctx := context.Background()
	if err := database.Migrate(targetDSN); err != nil {
		t.Fatalf("preparar schema da v3: %v", err)
	}

	dst, err := sql.Open("pgx", targetDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	if _, err := dst.ExecContext(ctx, `TRUNCATE users, channels, captions, message_permissions,
		caption_buttons, subscriptions, premium_features, server_settings CASCADE`); err != nil {
		t.Fatalf("limpar destino: %v", err)
	}

	srcPath := filepath.Join(t.TempDir(), "v2.db")
	src, err := sql.Open("sqlite", srcPath)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	if err := seedV2Source(ctx, src); err != nil {
		t.Fatalf("preparar origem: %v", err)
	}

	// dry-run: não pode deixar nada no destino
	rep, err := execute(ctx, src, dst, true, false)
	if err != nil {
		t.Fatalf("dry-run: %v", err)
	}
	if rep.tables["users"].migrated != 2 {
		t.Fatalf("dry-run migrou %d usuários, quer 2", rep.tables["users"].migrated)
	}
	if n := targetCount(t, dst, "users"); n != 0 {
		t.Fatalf("dry-run deixou %d usuários no destino, quer 0", n)
	}

	// migração real
	rep, err = execute(ctx, src, dst, false, false)
	if err != nil {
		t.Fatalf("migração: %v", err)
	}
	if s := rep.print(os.Stdout); s.errors != 0 {
		t.Fatalf("relatório com %d erro(s)", s.errors)
	}

	assertCount(t, dst, "users", 2)
	assertCount(t, dst, "channels", 1)
	assertCount(t, dst, "captions", 1)
	assertCount(t, dst, "message_permissions", 1)
	assertCount(t, dst, "caption_buttons", 1)
	assertCount(t, dst, "subscriptions", 1) // duas linhas na origem, dedupe por user_id
	assertCount(t, dst, "premium_features", 1)
	assertCount(t, dst, "server_settings", 7)

	// idempotência: rodar de novo não duplica
	if _, err := execute(ctx, src, dst, false, false); err != nil {
		t.Fatalf("segunda execução: %v", err)
	}
	assertCount(t, dst, "users", 2)
	assertCount(t, dst, "caption_buttons", 1)
}

func seedV2Source(ctx context.Context, db *sql.DB) error {
	stmts := []string{
		`CREATE TABLE users (user_id INTEGER PRIMARY KEY, first_name TEXT, username TEXT, is_admin INTEGER,
			is_blacklisted INTEGER, is_contribute INTEGER, features TEXT, created_at DATETIME, updated_at DATETIME)`,
		`INSERT INTO users VALUES
			(123456789, 'Ana', 'aninha', 1, 0, 1, '{"customEmojis":true}', '2026-01-15 10:22:00+00:00', '2026-12-01 08:10:00+00:00'),
			(987654321, 'João', 'joao', 0, 0, 0, '', '2026-02-01 00:00:00+00:00', '2026-02-01 00:00:00+00:00')`,
		`CREATE TABLE channels (id INTEGER PRIMARY KEY, title TEXT, invite_url TEXT, owner_id INTEGER,
			token_version INTEGER, new_pack_caption TEXT, new_pack_message_buttons INTEGER, new_pack_sticker_buttons INTEGER,
			new_pack_message_position TEXT, new_pack_reply_to_sticker INTEGER, reactions TEXT, reaction_position INTEGER,
			dynamic_links INTEGER, dl_bot_buttons INTEGER, dl_bot_captions INTEGER, dl_bot_reactions INTEGER,
			native_reactions_enabled INTEGER, native_reactions TEXT, native_reaction_mode TEXT,
			created_at DATETIME, updated_at DATETIME)`,
		`INSERT INTO channels VALUES
			(-1001234567890, 'Anime Legends', 'https://t.me/+AbCdEf', 123456789, 3, 'pack novo', 1, 1,
			'above', 0, '', 0, 1, 1, 1, 1, 1, '["🔥"]', 'random', '2026-02-10 14:00:00+00:00', '2026-12-05 19:30:00+00:00')`,
		`CREATE TABLE default_captions (caption_id TEXT PRIMARY KEY, caption TEXT, entities TEXT, use_entities INTEGER,
			owner_channel_id INTEGER, created_at DATETIME, updated_at DATETIME)`,
		`INSERT INTO default_captions VALUES
			('7f3a1c2e-9b4d-4c8a-b1e2-0d5e6f7a8b9c', 'legenda padrão', NULL, 0, -1001234567890,
			'2026-03-01 12:10:00+00:00', '2026-12-05 19:30:00+00:00')`,
		`CREATE TABLE message_permissions (message_permission_id TEXT PRIMARY KEY, link_preview INTEGER,
			message INTEGER, audio INTEGER, video INTEGER, photo INTEGER, document INTEGER, sticker INTEGER,
			gif INTEGER, reactions INTEGER, owner_caption_id TEXT)`,
		`INSERT INTO message_permissions VALUES
			('p1', 1, 1, 1, 1, 1, 1, 1, 1, 1, '7f3a1c2e-9b4d-4c8a-b1e2-0d5e6f7a8b9c')`,
		`CREATE TABLE buttons (button_id TEXT PRIMARY KEY, name_button TEXT, button_url TEXT, style TEXT,
			position_x INTEGER, position_y INTEGER, owner_channel_id INTEGER, created_at DATETIME, updated_at DATETIME)`,
		`INSERT INTO buttons VALUES
			('b2c3d4e5-f6a7-4b8c-9d0e-1f2a3b4c5d6e', 'Assistir', 'https://t.me/animelegends', '', 0, 0,
			-1001234567890, '2026-03-01 12:12:00+00:00', '2026-03-01 12:12:00+00:00')`,
		`CREATE TABLE subscriptions (id TEXT PRIMARY KEY, user_id INTEGER, status TEXT,
			current_period_start DATETIME, current_period_end DATETIME, extra_channels INTEGER,
			cancel_at_period_end INTEGER, telegram_payment_id TEXT, extra_channel_payments TEXT,
			created_at DATETIME, updated_at DATETIME)`,
		`INSERT INTO subscriptions VALUES
			('a1b2c3d4-e5f6-4a7b-8c9d-0e1f2a3b4c5d', 123456789, 'expired', '2026-10-15 00:00:00+00:00', '2026-11-15 00:00:00+00:00', 0, 0, '', '', '2026-10-15 00:00:00+00:00', '2026-11-15 00:00:00+00:00'),
			('b2c3d4e5-f6a7-4b8c-9d0e-1f2a3b4c5d6e', 123456789, 'active', '2026-11-15 00:00:00+00:00', '2026-12-15 00:00:00+00:00', 0, 0, '', '', '2026-11-15 00:00:00+00:00', '2026-11-15 00:00:00+00:00')`,
		`CREATE TABLE premium_features (key TEXT PRIMARY KEY, name TEXT, description TEXT, enabled INTEGER,
			price INTEGER, created_at DATETIME, updated_at DATETIME)`,
		`INSERT INTO premium_features VALUES
			('managed_premium_account', 'Conta Gerenciada', 'desc', 1, 80, '2026-01-01 00:00:00+00:00', '2026-12-01 00:00:00+00:00')`,
		`CREATE TABLE server_configs (id INTEGER PRIMARY KEY, maintence INTEGER, force_join INTEGER,
			global_default_caption TEXT, global_new_pack_caption TEXT, fixed_post_builder_enabled INTEGER,
			fixed_post_builder_key TEXT, fixed_post_builder_payload TEXT, log_retention_days INTEGER,
			logs_enabled INTEGER, created_at DATETIME, updated_at DATETIME)`,
		`INSERT INTO server_configs VALUES
			(1, 0, 0, 'legenda global', 'pack global', 1, 'legendasbot', '{"title":"x"}', 30, 1,
			'2026-01-01 00:00:00+00:00', '2026-01-01 00:00:00+00:00')`,
	}

	for _, stmt := range stmts {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}

func targetCount(t *testing.T, db *sql.DB, table string) int {
	t.Helper()
	var n int
	if err := db.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil {
		t.Fatalf("contar %s: %v", table, err)
	}
	return n
}

func assertCount(t *testing.T, db *sql.DB, table string, want int) {
	t.Helper()
	if got := targetCount(t, db, table); got != want {
		t.Errorf("%s: %d linhas, quer %d", table, got, want)
	}
}
