package auth

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// Chaves usadas no contexto do Gin.
const (
	ContextUserID = "auth.user_id"
	ContextRole   = "auth.role"
)

// Middleware exige o header Authorization: Bearer <jwt> e injeta as claims
// no contexto.
func (i *Issuer) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		header := c.GetHeader("Authorization")
		token, ok := strings.CutPrefix(header, "Bearer ")
		if !ok || token == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "token ausente"})
			return
		}

		claims, err := i.Verify(token)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "token inválido"})
			return
		}

		c.Set(ContextUserID, claims.UserID)
		c.Set(ContextRole, string(claims.Role))
		c.Next()
	}
}
