package middleware

import (
	"fmt"
	"runtime/debug"

	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
)

// RecoverMiddlewareTelego é o primeiro middleware do dispatcher
// (auditoria B7): um panic em qualquer handler vira erro logado com
// stack, em vez de derrubar bot+API+workers do mesmo processo.
func RecoverMiddlewareTelego() telegohandler.Handler {
	return func(ctx *telegohandler.Context, update telego.Update) (err error) {
		defer func() {
			if r := recover(); r != nil {
				logger.ErrorCtx(ctx.Context(), "BOT", "Panic recuperado no dispatcher (update %d): %v\n%s",
					update.UpdateID, r, debug.Stack())
				err = fmt.Errorf("panic no handler do update %d: %v", update.UpdateID, r)
			}
		}()
		return ctx.Next(update)
	}
}
