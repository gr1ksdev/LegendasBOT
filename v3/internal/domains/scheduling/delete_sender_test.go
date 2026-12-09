package scheduling

import (
	"context"
	"errors"
	"testing"
)

type fakeDeleter struct {
	calls []struct {
		chatID    int64
		messageID int
	}
	err error
}

func (f *fakeDeleter) DeleteMessage(_ context.Context, chatID int64, messageID int) error {
	f.calls = append(f.calls, struct {
		chatID    int64
		messageID int
	}{chatID, messageID})
	return f.err
}

func TestDeleteSender(t *testing.T) {
	deleter := &fakeDeleter{}
	sender := NewDeleteSender(deleter)

	if err := sender.Send(context.Background(), Job{ChannelID: -1001, MessageID: 42}); err != nil {
		t.Fatal(err)
	}
	if len(deleter.calls) != 1 || deleter.calls[0].chatID != -1001 || deleter.calls[0].messageID != 42 {
		t.Fatalf("calls = %+v", deleter.calls)
	}

	deleter.err = errors.New("message not found")
	if err := sender.Send(context.Background(), Job{ChannelID: -1001, MessageID: 43}); err == nil {
		t.Fatal("esperava erro do deleter")
	}
}
