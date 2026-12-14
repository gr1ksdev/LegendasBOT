package middleware

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/leirbagxis/FreddyBot/internal/api/types"
	"github.com/leirbagxis/FreddyBot/pkg/errors"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
)

// genericInternalMessage é a única mensagem de erro 5xx que o cliente
// vê (auditoria S3). O detalhe real vai só para o log, com request-id.
const genericInternalMessage = "Erro interno do servidor"

// ErrorHandler traduz o último erro do contexto Gin em resposta JSON.
// Erros 4xx mantêm a mensagem (são para o cliente agir); erros 5xx e
// erros crus viram mensagem genérica, com o detalhe logado com o
// request-id para correlação.
func ErrorHandler() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Next()

		if len(c.Errors) == 0 || c.Writer.Written() {
			return
		}
		err := c.Errors.Last().Err

		if appErr, ok := err.(*errors.AppError); ok {
			if appErr.Code >= http.StatusInternalServerError {
				logger.ErrorCtx(c.Request.Context(), "API",
					"Erro interno em %s %s: %v", c.Request.Method, c.FullPath(), err)
				c.JSON(appErr.Code, types.NewErrorResponse(genericInternalMessage))
				return
			}
			c.JSON(appErr.Code, types.APIResponse[any]{
				Success: false,
				Message: appErr.Message,
			})
			return
		}

		// Erro cru (não-AppError): nunca vaza a mensagem ao cliente.
		logger.ErrorCtx(c.Request.Context(), "API",
			"Erro interno em %s %s: %v", c.Request.Method, c.FullPath(), err)
		c.JSON(http.StatusInternalServerError, types.NewErrorResponse(genericInternalMessage))
	}
}
