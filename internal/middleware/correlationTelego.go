package middleware

import (
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
)

// CorrelationMiddlewareTelego injeta o update_id no ctx (Camada 7) para
// handlers e pipeline poderem logar com logger.*Ctx prefixando
// [upd=<id>]. Deve ser o primeiro middleware registrado. Só loga em
// erro do handler seguinte, para não gerar um log por update.
func CorrelationMiddlewareTelego() telegohandler.Handler {
	return func(ctx *telegohandler.Context, update telego.Update) error {
		ctx = ctx.WithContext(logger.WithUpdateID(ctx.Context(), int64(update.UpdateID)))
		if err := ctx.Next(update); err != nil {
			logger.ErrorCtx(ctx.Context(), "BOT", "Erro ao processar update: %v", err)
			return err
		}
		return nil
	}
}
