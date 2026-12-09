package channels

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/leirbagxis/FreddyBot/v3/internal/platform/database"
)

// TestRepositoryGetChannel roda contra um Postgres real. Sem DATABASE_TEST_DSN
// é pulado (CI hermético).
func TestRepositoryGetChannel(t *testing.T) {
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
		t.Fatalf("limpar: %v", err)
	}

	seed := []string{
		`INSERT INTO users (user_id, first_name, username) VALUES (123456789, 'Ana', 'aninha')`,
		`INSERT INTO channels (id, title, owner_id) VALUES (-1001234567890, 'Anime Legends', 123456789)`,
		`INSERT INTO channel_settings (channel_id, dynamic_links, dl_bot_buttons, dl_bot_captions, dl_bot_reactions,
			native_reactions_enabled, native_reactions, native_reaction_mode, bot_reactions, bot_reactions_position)
		 VALUES (-1001234567890, true, true, true, true, true, '["🔥","❤️"]', 'random', '["👍","👀"]', 1)`,
		`INSERT INTO captions (id, channel_id, kind, text, use_entities, link_preview)
		 VALUES ('7f3a1c2e-9b4d-4c8a-b1e2-0d5e6f7a8b9c', -1001234567890, 'default', 'legenda padrão', false, true)`,
		`INSERT INTO captions (id, channel_id, kind, code, text, link_preview)
		 VALUES ('8a4b2d3f-0c5e-4d9b-a2f3-1e6f7a8b9c0d', -1001234567890, 'custom', 'anime', 'legenda anime', false)`,
		`INSERT INTO message_permissions (caption_id, link_preview, message, audio, video, photo, document, sticker, gif, reactions)
		 VALUES ('7f3a1c2e-9b4d-4c8a-b1e2-0d5e6f7a8b9c', false, true, true, true, true, true, true, true, true)`,
		`INSERT INTO button_permissions (caption_id, message, audio, video, photo, document, sticker, gif)
		 VALUES ('7f3a1c2e-9b4d-4c8a-b1e2-0d5e6f7a8b9c', true, false, true, true, false, false, true)`,
		`INSERT INTO caption_buttons (id, caption_id, label, url, style, row, col)
		 VALUES ('b2c3d4e5-f6a7-4b8c-9d0e-1f2a3b4c5d6e', '7f3a1c2e-9b4d-4c8a-b1e2-0d5e6f7a8b9c', 'Assistir', 'https://t.me/animelegends', 'primary', 0, 0)`,
		`INSERT INTO caption_buttons (id, caption_id, label, url, row, col)
		 VALUES ('b3c4d5e6-a7b8-4c9d-8e0f-2a3b4c5d6e7f', '8a4b2d3f-0c5e-4d9b-a2f3-1e6f7a8b9c0d', 'Episódio', 'https://t.me/animelegends/42', 0, 0)`,
		`INSERT INTO separators (channel_id, type, emoji_text, emoji_id) VALUES (-1001234567890, 'custom_emoji', '✨', '5372981976804366741')`,
	}
	for _, stmt := range seed {
		if _, err := pool.Exec(ctx, stmt); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}

	repo := New(pool)
	ch, err := repo.GetChannel(ctx, -1001234567890)
	if err != nil {
		t.Fatalf("GetChannel: %v", err)
	}
	if ch == nil {
		t.Fatal("canal não encontrado")
	}

	if ch.Title != "Anime Legends" || ch.OwnerID != 123456789 {
		t.Errorf("canal = %+v", ch)
	}
	if !ch.DynamicLinks || !ch.DLBotButtons || !ch.NativeReactionsEnabled {
		t.Errorf("settings = %+v", ch)
	}
	if len(ch.Reactions) != 2 || ch.Reactions[0] != "👍" || ch.ReactionPosition != 1 {
		t.Errorf("reações do bot = %v pos %d", ch.Reactions, ch.ReactionPosition)
	}
	if len(ch.NativeReactions) != 2 || ch.NativeReactions[0] != "🔥" {
		t.Errorf("reações nativas = %v", ch.NativeReactions)
	}
	if ch.DefaultCaption == nil || ch.DefaultCaption.Text != "legenda padrão" {
		t.Fatalf("legenda default = %+v", ch.DefaultCaption)
	}
	if ch.MessagePermissions == nil || ch.MessagePermissions.LinkPreview {
		t.Errorf("message permissions = %+v", ch.MessagePermissions)
	}
	if ch.ButtonPermissions == nil || ch.ButtonPermissions.Audio {
		t.Errorf("button permissions = %+v", ch.ButtonPermissions)
	}
	if len(ch.Buttons) != 1 || ch.Buttons[0].Label != "Assistir" || ch.Buttons[0].Style != "primary" {
		t.Errorf("botões default = %+v", ch.Buttons)
	}
	if len(ch.CustomCaptions) != 1 || ch.CustomCaptions[0].Code != "anime" {
		t.Fatalf("custom captions = %+v", ch.CustomCaptions)
	}
	if len(ch.CustomCaptions[0].Buttons) != 1 || ch.CustomCaptions[0].Buttons[0].Label != "Episódio" {
		t.Errorf("botões custom = %+v", ch.CustomCaptions[0].Buttons)
	}
	if ch.Separator == nil || ch.Separator.EmojiID != "5372981976804366741" {
		t.Errorf("separador = %+v", ch.Separator)
	}

	missing, err := repo.GetChannel(ctx, -1)
	if err != nil || missing != nil {
		t.Errorf("canal inexistente: %v %v", missing, err)
	}
}
