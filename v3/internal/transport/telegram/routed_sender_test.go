package telegram

import (
	"context"
	"testing"
	"time"

	"github.com/leirbagxis/FreddyBot/v3/internal/domains/accounts/mtproto"
	"github.com/leirbagxis/FreddyBot/v3/internal/domains/channelpost"
)

// --- fakes ---

type fakeFallback struct {
	edits    []channelpost.EditMessageRequest
	captions []channelpost.EditCaptionRequest
	sends    []channelpost.MessageRequest
	reacts   []channelpost.ReactionRequest
}

func (f *fakeFallback) EditMessage(_ context.Context, req channelpost.EditMessageRequest) error {
	f.edits = append(f.edits, req)
	return nil
}
func (f *fakeFallback) EditCaption(_ context.Context, req channelpost.EditCaptionRequest) error {
	f.captions = append(f.captions, req)
	return nil
}
func (f *fakeFallback) EditReplyMarkup(context.Context, channelpost.EditMarkupRequest) error {
	return nil
}
func (f *fakeFallback) SetReaction(_ context.Context, req channelpost.ReactionRequest) error {
	f.reacts = append(f.reacts, req)
	return nil
}
func (f *fakeFallback) SendSeparator(context.Context, channelpost.SeparatorRequest) error { return nil }
func (f *fakeFallback) SendMedia(context.Context, channelpost.MediaMessageRequest) (int, error) {
	return 0, nil
}
func (f *fakeFallback) SendMessage(_ context.Context, req channelpost.MessageRequest) (int, error) {
	f.sends = append(f.sends, req)
	return 77, nil
}
func (f *fakeFallback) DeleteMessage(context.Context, int64, int) error { return nil }
func (f *fakeFallback) GetStickerSet(context.Context, string) (*channelpost.StickerSet, error) {
	return nil, nil
}
func (f *fakeFallback) RecentlySent(int64, time.Duration) bool { return true }

type fakeMTProto struct {
	userEdits   []int64
	adminEdits  int
	userSends   int
	adminReacts int
	userReacts  int
}

func (f *fakeMTProto) EditMessage(_ context.Context, userID int64, _ mtproto.EditRequest) error {
	f.userEdits = append(f.userEdits, userID)
	return nil
}
func (f *fakeMTProto) EditCaption(_ context.Context, userID int64, _ mtproto.EditRequest) error {
	f.userEdits = append(f.userEdits, userID)
	return nil
}
func (f *fakeMTProto) SendMessage(context.Context, int64, mtproto.SendRequest) error {
	f.userSends++
	return nil
}
func (f *fakeMTProto) EditReplyMarkup(context.Context, int64, int64, int, *mtproto.InlineKeyboardMarkup) error {
	return nil
}
func (f *fakeMTProto) SetReaction(context.Context, int64, int64, int, string) error {
	f.userReacts++
	return nil
}
func (f *fakeMTProto) EditMessageWithSession(context.Context, []byte, string, mtproto.EditRequest) error {
	f.adminEdits++
	return nil
}
func (f *fakeMTProto) EditCaptionWithSession(context.Context, []byte, string, mtproto.EditRequest) error {
	f.adminEdits++
	return nil
}
func (f *fakeMTProto) SendMessageWithSession(context.Context, []byte, string, mtproto.SendRequest) error {
	return nil
}
func (f *fakeMTProto) EditReplyMarkupWithSession(context.Context, []byte, string, int64, int, *mtproto.InlineKeyboardMarkup) error {
	return nil
}
func (f *fakeMTProto) SetReactionWithSession(context.Context, []byte, string, int64, int, string) error {
	f.adminReacts++
	return nil
}

type fakeOwners struct{ owner int64 }

func (f fakeOwners) GetOwnerID(context.Context, int64) (int64, bool, error) {
	return f.owner, f.owner != 0, nil
}

type fakeSessions struct{ active bool }

func (f fakeSessions) HasActiveAccount(context.Context, int64) bool { return f.active }

type fakeAdmin struct{}

func (fakeAdmin) AdminSession(context.Context) ([]byte, string, error) {
	return []byte("admin-session"), "admin-1", nil
}

func newRouted(t *testing.T, premium bool, connected bool) (*RoutedSender, *fakeFallback, *fakeMTProto) {
	t.Helper()
	fallback := &fakeFallback{}
	mt := &fakeMTProto{}

	sender := &RoutedSender{
		Fallback: fallback,
		MTProto:  mt,
		Owners:   fakeOwners{owner: 555},
		Sessions: fakeSessions{active: connected},
		Admin:    fakeAdmin{},
		Premium:  func(context.Context, int64) bool { return premium },
	}
	return sender, fallback, mt
}

func TestRoutedSenderUsesConnectedAccount(t *testing.T) {
	ctx := context.Background()
	sender, fallback, mt := newRouted(t, false, true)

	if err := sender.EditMessage(ctx, channelpost.EditMessageRequest{ChatID: -1001, MessageID: 1, Text: "oi"}); err != nil {
		t.Fatal(err)
	}
	if len(mt.userEdits) != 1 || mt.userEdits[0] != 555 {
		t.Fatalf("mtproto userEdits = %v", mt.userEdits)
	}
	if len(fallback.edits) != 0 {
		t.Fatal("fallback não deveria ser usado")
	}
}

func TestRoutedSenderUsesAdminForPremium(t *testing.T) {
	ctx := context.Background()
	sender, fallback, mt := newRouted(t, true, false)

	if err := sender.EditCaption(ctx, channelpost.EditCaptionRequest{ChatID: -1001, MessageID: 2, Caption: "legenda"}); err != nil {
		t.Fatal(err)
	}
	if mt.adminEdits != 1 {
		t.Fatalf("adminEdits = %d", mt.adminEdits)
	}
	if len(fallback.captions) != 0 {
		t.Fatal("fallback não deveria ser usado")
	}

	if err := sender.SetReaction(ctx, channelpost.ReactionRequest{ChatID: -1001, MessageID: 2, Emoji: "🔥"}); err != nil {
		t.Fatal(err)
	}
	if mt.adminReacts != 1 {
		t.Fatalf("adminReacts = %d", mt.adminReacts)
	}
}

func TestRoutedSenderFallsBackToBotAPI(t *testing.T) {
	ctx := context.Background()
	sender, fallback, mt := newRouted(t, false, false)

	if err := sender.EditMessage(ctx, channelpost.EditMessageRequest{ChatID: -1001, MessageID: 1, Text: "oi"}); err != nil {
		t.Fatal(err)
	}
	if len(fallback.edits) != 1 || len(mt.userEdits) != 0 {
		t.Fatalf("fallback = %+v mt = %+v", fallback.edits, mt.userEdits)
	}

	id, err := sender.SendMessage(ctx, channelpost.MessageRequest{ChatID: -1001, Text: "nova"})
	if err != nil || id != 77 {
		t.Fatalf("send = %d, %v", id, err)
	}
	if !sender.RecentlySent(-1001, time.Second) {
		t.Error("RecentlySent deveria delegar ao fallback")
	}
}
