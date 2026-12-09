package channelpost

import (
	"context"
	"testing"
)

type fakeSender struct {
	edits   []EditMessageRequest
	caption []EditCaptionRequest
	markup  []EditMarkupRequest
	reacts  []ReactionRequest
}

func (f *fakeSender) EditMessage(_ context.Context, req EditMessageRequest) error {
	f.edits = append(f.edits, req)
	return nil
}
func (f *fakeSender) EditCaption(_ context.Context, req EditCaptionRequest) error {
	f.caption = append(f.caption, req)
	return nil
}
func (f *fakeSender) EditReplyMarkup(_ context.Context, req EditMarkupRequest) error {
	f.markup = append(f.markup, req)
	return nil
}
func (f *fakeSender) SetReaction(_ context.Context, req ReactionRequest) error {
	f.reacts = append(f.reacts, req)
	return nil
}
func (f *fakeSender) SendSeparator(context.Context, SeparatorRequest) error { return nil }
func (f *fakeSender) SendMedia(context.Context, MediaMessageRequest) (int, error) {
	return 0, nil
}

func sendCtx(mt MessageType) *Context {
	return &Context{
		Ctx:           context.Background(),
		Post:          Post{ChatID: -1001, MessageID: 42, Type: mt},
		Permissions:   &PermissionResult{CanEdit: true, CanAddButtons: true},
		FormattedText: "texto final",
	}
}

func TestSendStageRoutesByType(t *testing.T) {
	sender := &fakeSender{}

	if err := SendStage(sender)(sendCtx(MessageTypeText)); err != nil {
		t.Fatal(err)
	}
	if len(sender.edits) != 1 || sender.edits[0].MessageID != 42 || sender.edits[0].Text != "texto final" {
		t.Fatalf("edits = %+v", sender.edits)
	}

	if err := SendStage(sender)(sendCtx(MessageTypePhoto)); err != nil {
		t.Fatal(err)
	}
	if len(sender.caption) != 1 || sender.caption[0].Caption != "texto final" {
		t.Fatalf("caption = %+v", sender.caption)
	}

	if err := SendStage(sender)(sendCtx(MessageTypeSticker)); err != nil {
		t.Fatal(err)
	}
	if len(sender.markup) != 1 {
		t.Fatalf("markup = %+v", sender.markup)
	}
}

func TestSendStageSkipsWithoutPermission(t *testing.T) {
	sender := &fakeSender{}
	ctx := sendCtx(MessageTypeText)
	ctx.Permissions = &PermissionResult{}

	if err := SendStage(sender)(ctx); err != nil {
		t.Fatal(err)
	}
	if len(sender.edits) != 0 {
		t.Fatalf("edits = %+v", sender.edits)
	}
}

func TestNativeReactionStage(t *testing.T) {
	sender := &fakeSender{}
	ctx := sendCtx(MessageTypeText)
	ctx.Channel = &Channel{NativeReactionsEnabled: true, NativeReactions: []string{"🔥", "❤️"}}
	ctx.Permissions.CanAddReactions = true

	pickLast := func(list []string) string { return list[len(list)-1] }
	if err := NativeReactionStage(sender, pickLast)(ctx); err != nil {
		t.Fatal(err)
	}
	if len(sender.reacts) != 1 || sender.reacts[0].Emoji != "❤️" {
		t.Fatalf("reactions = %+v", sender.reacts)
	}

	ctx.Channel.NativeReactionsEnabled = false
	if err := NativeReactionStage(sender, pickLast)(ctx); err != nil {
		t.Fatal(err)
	}
	if len(sender.reacts) != 1 {
		t.Fatalf("não deveria reagir desabilitado: %+v", sender.reacts)
	}
}
