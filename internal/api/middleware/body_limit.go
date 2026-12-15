package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/leirbagxis/FreddyBot/internal/api/types"
)

const MaxAPIRequestBodyBytes int64 = 1 << 20

// MaxPublishRequestBodyBytes é o teto do upload da janela do "+"
// (POST /api/channel/:channelId/post): mídia de até 50 MB (limite do
// Bot API) + payload e overhead do multipart.
const MaxPublishRequestBodyBytes int64 = 52 << 20

// BodyLimit limita leituras de JSON e evita que endpoints ShouldBindJSON
// aceitem corpos ilimitados em memoria. A única exceção é a
// publicação com upload de mídia, com teto próprio.
func BodyLimit(maxBytes int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		limit := maxBytes
		if isPublishPostRequest(c) {
			limit = MaxPublishRequestBodyBytes
		}
		if c.Request.ContentLength > limit {
			c.AbortWithStatusJSON(http.StatusRequestEntityTooLarge, types.NewErrorResponse("Corpo da requisição muito grande"))
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
		c.Next()
	}
}

// isPublishPostRequest reconhece POST /api/channel/<id>/post e os
// irmãos /post/postbuilder e /post/schedule (mesmo upload de mídia)
// sem depender do parâmetro de rota (o middleware roda antes do
// match de handler registrar os params no contexto).
func isPublishPostRequest(c *gin.Context) bool {
	if c.Request.Method != http.MethodPost {
		return false
	}
	parts := strings.Split(strings.Trim(c.Request.URL.Path, "/"), "/")
	if len(parts) != 4 && len(parts) != 5 {
		return false
	}
	if parts[0] != "api" || parts[1] != "channel" || parts[3] != "post" {
		return false
	}
	return len(parts) == 4 || parts[4] == "postbuilder" || parts[4] == "schedule"
}
