package channelpost

import (
	"testing"
	"time"
)

func TestMediaGroupCollector(t *testing.T) {
	emitted := make(chan *Context, 1)
	collector := NewMediaGroupCollector(
		func(int) time.Duration { return time.Millisecond },
		func(ctx *Context) { emitted <- ctx },
	)

	if collector.Add(&Context{Post: Post{ChatID: -1, MessageID: 10}}) {
		t.Fatal("post sem media_group_id não deveria ser absorvido")
	}

	first := &Context{Post: Post{ChatID: -1, MessageID: 10, MediaGroupID: "g1", Type: MessageTypePhoto, MediaFileID: "f1", Caption: "legenda", CaptionEntities: []Entity{{Type: "bold", Offset: 0, Length: 3}}}}
	second := &Context{Post: Post{ChatID: -1, MessageID: 11, MediaGroupID: "g1", Type: MessageTypePhoto, MediaFileID: "f2"}}

	if !collector.Add(first) || !collector.Add(second) {
		t.Fatal("mensagens de álbum deveriam ser absorvidas")
	}

	var ctx *Context
	select {
	case ctx = <-emitted:
	case <-time.After(2 * time.Second):
		t.Fatal("timeout esperando emissão do álbum")
	}

	if len(ctx.Post.GroupMessages) != 2 {
		t.Fatalf("GroupMessages = %d, quer 2", len(ctx.Post.GroupMessages))
	}
	if ctx.Post.MessageID != 10 {
		t.Errorf("MessageID = %d, quer 10 (primeira mensagem)", ctx.Post.MessageID)
	}
	if ctx.Post.MediaGroupID != "g1" {
		t.Errorf("MediaGroupID = %q", ctx.Post.MediaGroupID)
	}
	if !ctx.Post.GroupMessages[0].HasCaption {
		t.Error("primeiro item deveria ter legenda")
	}

	// Mensagens tardias do mesmo grupo são descartadas.
	if !collector.Add(&Context{Post: Post{ChatID: -1, MessageID: 12, MediaGroupID: "g1"}}) {
		t.Fatal("mensagem tardia deveria ser absorvida (e descartada)")
	}
	select {
	case <-emitted:
		t.Fatal("não deveria emitir duas vezes")
	case <-time.After(20 * time.Millisecond):
	}
}
