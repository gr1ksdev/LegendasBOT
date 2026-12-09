package channelpost

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeChannels struct {
	channel *Channel
	err     error
}

func (f fakeChannels) GetChannel(context.Context, int64) (*Channel, error) {
	return f.channel, f.err
}

type fakeSettings struct{ maintenance bool }

func (f fakeSettings) Maintenance(context.Context) bool { return f.maintenance }

type fakeGuard struct{ recent bool }

func (f fakeGuard) RecentlySent(int64, time.Duration) bool { return f.recent }

func TestPreflight(t *testing.T) {
	base := func() *Context {
		return &Context{
			Ctx:  context.Background(),
			Post: Post{ChatID: -100123, MessageID: 1, Type: MessageTypeText},
		}
	}

	t.Run("caminho feliz", func(t *testing.T) {
		ctx := base()
		deps := PreflightDeps{
			BotID:    999,
			Channels: fakeChannels{channel: &Channel{ID: -100123}},
		}
		if err := PreflightStage(deps)(ctx); err != nil {
			t.Fatal(err)
		}
		if ctx.Stop || ctx.Channel == nil || ctx.Permissions == nil {
			t.Fatalf("ctx = %+v", ctx)
		}
	})

	t.Run("ignora mensagem do próprio bot", func(t *testing.T) {
		ctx := base()
		ctx.Post.SenderID = 999
		deps := PreflightDeps{BotID: 999, Channels: fakeChannels{channel: &Channel{}}}
		if err := PreflightStage(deps)(ctx); err != nil {
			t.Fatal(err)
		}
		if !ctx.Stop {
			t.Error("deveria parar")
		}
	})

	t.Run("ignora separador recente", func(t *testing.T) {
		ctx := base()
		deps := PreflightDeps{BotID: 999, Separators: fakeGuard{recent: true}, Channels: fakeChannels{channel: &Channel{}}}
		if err := PreflightStage(deps)(ctx); err != nil {
			t.Fatal(err)
		}
		if !ctx.Stop {
			t.Error("deveria parar")
		}
	})

	t.Run("para em manutenção", func(t *testing.T) {
		ctx := base()
		deps := PreflightDeps{BotID: 999, Settings: fakeSettings{maintenance: true}, Channels: fakeChannels{channel: &Channel{}}}
		if err := PreflightStage(deps)(ctx); err != nil {
			t.Fatal(err)
		}
		if !ctx.Stop {
			t.Error("deveria parar")
		}
	})

	t.Run("para sem canal cadastrado", func(t *testing.T) {
		ctx := base()
		deps := PreflightDeps{BotID: 999, Channels: fakeChannels{err: errors.New("not found")}}
		if err := PreflightStage(deps)(ctx); err != nil {
			t.Fatal(err)
		}
		if !ctx.Stop {
			t.Error("deveria parar")
		}
	})

	t.Run("para com dono na blacklist", func(t *testing.T) {
		ctx := base()
		deps := PreflightDeps{BotID: 999, Channels: fakeChannels{channel: &Channel{OwnerBlacklisted: true}}}
		if err := PreflightStage(deps)(ctx); err != nil {
			t.Fatal(err)
		}
		if !ctx.Stop {
			t.Error("deveria parar")
		}
	})

	t.Run("para sem permissões", func(t *testing.T) {
		ctx := base()
		ch := &Channel{
			MessagePermissions: &MessagePermissions{},
			ButtonPermissions:  &ButtonPermissions{},
		}
		deps := PreflightDeps{BotID: 999, Channels: fakeChannels{channel: ch}}
		if err := PreflightStage(deps)(ctx); err != nil {
			t.Fatal(err)
		}
		if !ctx.Stop {
			t.Error("deveria parar")
		}
	})
}
