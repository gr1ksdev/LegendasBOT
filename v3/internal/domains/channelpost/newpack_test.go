package channelpost

import (
	"context"
	"strings"
	"testing"
)

type fakeNewPackSender struct {
	edited     []EditMessageRequest
	sent       []MessageRequest
	deleted    []int
	markups    []EditMarkupRequest
	separators []SeparatorRequest
	stickerSet map[string]*StickerSet
}

func (f *fakeNewPackSender) EditMessage(_ context.Context, req EditMessageRequest) error {
	f.edited = append(f.edited, req)
	return nil
}
func (f *fakeNewPackSender) EditCaption(context.Context, EditCaptionRequest) error { return nil }
func (f *fakeNewPackSender) EditReplyMarkup(_ context.Context, req EditMarkupRequest) error {
	f.markups = append(f.markups, req)
	return nil
}
func (f *fakeNewPackSender) SetReaction(context.Context, ReactionRequest) error { return nil }
func (f *fakeNewPackSender) SendMedia(context.Context, MediaMessageRequest) (int, error) {
	return 0, nil
}
func (f *fakeNewPackSender) SendSeparator(_ context.Context, req SeparatorRequest) error {
	f.separators = append(f.separators, req)
	return nil
}
func (f *fakeNewPackSender) SendMessage(_ context.Context, req MessageRequest) (int, error) {
	f.sent = append(f.sent, req)
	return 555, nil
}
func (f *fakeNewPackSender) DeleteMessage(_ context.Context, _ int64, messageID int) error {
	f.deleted = append(f.deleted, messageID)
	return nil
}
func (f *fakeNewPackSender) GetStickerSet(_ context.Context, name string) (*StickerSet, error) {
	return f.stickerSet[name], nil
}

func newPackCtx(post Post, ch *Channel) *Context {
	return &Context{
		Ctx:         context.Background(),
		Post:        post,
		Channel:     ch,
		Permissions: &PermissionResult{CanEdit: true, CanAddButtons: true, CanAddReactions: true, CanUseLinkPreview: true},
	}
}

func TestNewPackCommand(t *testing.T) {
	sender := &fakeNewPackSender{}
	state := NewNewPackState()
	ctx := newPackCtx(Post{ChatID: -100, MessageID: 10, Type: MessageTypeText, Text: "!newpack"}, &Channel{})

	if err := SpecialFlowsStage(sender, state)(ctx); err != nil {
		t.Fatal(err)
	}
	if !ctx.Stop || ctx.StopReason != "newpack" {
		t.Fatalf("ctx Stop=%v reason=%q", ctx.Stop, ctx.StopReason)
	}
	if len(sender.edited) != 1 || !strings.Contains(sender.edited[0].Text, "Envie-me um sticker") {
		t.Fatalf("edited = %+v", sender.edited)
	}

	if _, ok := state.take(-100); !ok {
		t.Fatal("estado de espera não registrado")
	}
}

func TestNewPackStickerAbove(t *testing.T) {
	sender := &fakeNewPackSender{stickerSet: map[string]*StickerSet{
		"meu_pack": {Name: "meu_pack", Title: "Meu Pack", Count: 5},
	}}
	state := NewNewPackState()

	// comando primeiro
	if err := SpecialFlowsStage(sender, state)(newPackCtx(Post{ChatID: -100, MessageID: 10, Type: MessageTypeText, Text: "/newpack"}, &Channel{})); err != nil {
		t.Fatal(err)
	}

	ch := &Channel{
		NewPackCaption:        "$titulo | $count | $link",
		NewPackButtons:        true,
		NewPackStickerButtons: true,
		NewPackPosition:       "above",
		Separator:             &Separator{Type: "sticker", StickerFileID: "sep-file"},
	}
	ctx := newPackCtx(Post{ChatID: -100, MessageID: 11, Type: MessageTypeSticker, StickerSetName: "meu_pack"}, ch)
	if err := SpecialFlowsStage(sender, state)(ctx); err != nil {
		t.Fatal(err)
	}

	if len(sender.edited) != 2 {
		t.Fatalf("edited = %+v", sender.edited)
	}
	final := sender.edited[1]
	if !strings.Contains(final.Text, "Meu Pack | 5 | https://t.me/addstickers/meu_pack") {
		t.Errorf("texto final = %q", final.Text)
	}
	if final.Keyboard == nil || len(final.Keyboard.Rows) != 1 || final.Keyboard.Rows[0][0].URL != "https://t.me/addstickers/meu_pack" {
		t.Errorf("keyboard = %+v", final.Keyboard)
	}
	if len(sender.markups) != 1 || sender.markups[0].MessageID != 11 {
		t.Errorf("markups = %+v", sender.markups)
	}
	if len(sender.separators) != 1 {
		t.Errorf("separators = %+v", sender.separators)
	}
	if len(sender.sent) != 0 {
		t.Errorf("não deveria enviar mensagem nova: %+v", sender.sent)
	}
}

func TestNewPackStickerBelow(t *testing.T) {
	sender := &fakeNewPackSender{stickerSet: map[string]*StickerSet{
		"meu_pack": {Name: "meu_pack", Title: "Meu Pack", Count: 2},
	}}
	state := NewNewPackState()

	_ = SpecialFlowsStage(sender, state)(newPackCtx(Post{ChatID: -100, MessageID: 10, Type: MessageTypeText, Text: "!newpack"}, &Channel{}))

	ch := &Channel{
		NewPackCaption:        "$titulo",
		NewPackButtons:        true,
		NewPackPosition:       "below",
		NewPackReplyToSticker: true,
	}
	ctx := newPackCtx(Post{ChatID: -100, MessageID: 11, Type: MessageTypeSticker, StickerSetName: "meu_pack"}, ch)
	if err := SpecialFlowsStage(sender, state)(ctx); err != nil {
		t.Fatal(err)
	}

	if len(sender.sent) != 1 {
		t.Fatalf("sent = %+v", sender.sent)
	}
	if sender.sent[0].ReplyToMessageID != 11 {
		t.Errorf("replyTo = %d, quer 11", sender.sent[0].ReplyToMessageID)
	}
	if len(sender.deleted) != 1 || sender.deleted[0] != 10 {
		t.Errorf("deleted = %+v, quer [10]", sender.deleted)
	}
}

func TestNewPackStickerWithoutSetName(t *testing.T) {
	sender := &fakeNewPackSender{}
	state := NewNewPackState()
	_ = SpecialFlowsStage(sender, state)(newPackCtx(Post{ChatID: -100, MessageID: 10, Type: MessageTypeText, Text: "!newpack"}, &Channel{}))

	ctx := newPackCtx(Post{ChatID: -100, MessageID: 11, Type: MessageTypeSticker}, &Channel{})
	if err := SpecialFlowsStage(sender, state)(ctx); err != nil {
		t.Fatal(err)
	}
	if len(sender.sent) != 1 || !strings.Contains(sender.sent[0].Text, "não faz parte de um pack público") {
		t.Fatalf("sent = %+v", sender.sent)
	}
}

func TestNewPackStickerWithoutWaitingState(t *testing.T) {
	sender := &fakeNewPackSender{}
	ctx := newPackCtx(Post{ChatID: -100, MessageID: 11, Type: MessageTypeSticker, StickerSetName: "x"}, &Channel{})
	if err := SpecialFlowsStage(sender, NewNewPackState())(ctx); err != nil {
		t.Fatal(err)
	}
	if ctx.Stop {
		t.Fatal("não deveria tratar sticker sem estado de espera")
	}
}

func TestRenderNewPackHTML(t *testing.T) {
	got := RenderNewPackHTML("*Pack* novo\n[clique](t.me/addstickers/x)\n`código` <tag>")
	want := "<b>Pack</b> novo\n<a href=\"https://t.me/addstickers/x\">clique</a>\n<code>código</code> &lt;tag&gt;"
	if got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}
