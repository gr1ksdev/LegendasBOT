package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/leirbagxis/FreddyBot/internal/api/types"
	"github.com/leirbagxis/FreddyBot/internal/core/services"
	"github.com/leirbagxis/FreddyBot/internal/metrics"
	"github.com/leirbagxis/FreddyBot/pkg/config"
)

func AuthMiddlewareJWT(v Deps, tokens *TokenService) gin.HandlerFunc {
	return func(c *gin.Context) {
		// Bearer tem prioridade: cookie velho/expirado não pode
		// sombrear um Bearer válido (auditoria Pacote 2).
		tokenStr := ""
		if authHeader := c.GetHeader("Authorization"); strings.HasPrefix(authHeader, "Bearer ") {
			tokenStr = strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
		}
		if tokenStr == "" {
			cookieToken, err := c.Cookie("token")
			if err != nil || cookieToken == "" {
				metrics.RecordAuthFailure("jwt", "missing_token")
				c.AbortWithStatusJSON(http.StatusUnauthorized, types.NewErrorResponse("Acesso não autorizado"))
				return
			}
			tokenStr = cookieToken
		}

		claims, err := tokens.ValidateToken(tokenStr)
		if err != nil {
			metrics.RecordAuthFailure("jwt", "invalid_token")
			c.AbortWithStatusJSON(http.StatusUnauthorized, types.NewErrorResponse("Sessão expirada ou inválida"))
			return
		}

		// Verificar Status Real no banco para garantir efeito imediato de Admin/Blacklist
		user, err := v.UserService.GetUserByID(c.Request.Context(), claims.UserID)
		if err != nil {
			if !services.IsNotFound(err) {
				// Banco fora não é sessão inválida: 500 para o
				// cliente tentar de novo, sem derrubar o login.
				metrics.RecordAuthFailure("jwt", "user_lookup_error")
				c.AbortWithStatusJSON(http.StatusInternalServerError, types.NewErrorResponse("Erro interno do servidor"))
				return
			}
			// Se o usuário não existir no banco, invalidamos o acesso
			metrics.RecordAuthFailure("jwt", "user_not_found")
			c.AbortWithStatusJSON(http.StatusUnauthorized, types.NewErrorResponse("Usuário não encontrado ou inativo"))
			return
		}

		if user.IsBlacklisted {
			metrics.RecordAuthFailure("jwt", "blacklisted")
			c.AbortWithStatusJSON(http.StatusForbidden, types.NewErrorResponse("Você está na blacklist e seu acesso foi bloqueado."))
			return
		}

		// Revogação: o `tv` do token precisa ser a versão atual do
		// usuário. Logout, blacklist e toggle de admin incrementam a
		// versão no banco e derrubam todos os tokens anteriores.
		currentTV := user.TokenVersion
		if currentTV <= 0 {
			currentTV = 1 // legado pré-0004
		}
		if claims.TV != currentTV {
			metrics.RecordAuthFailure("jwt", "revoked_token")
			c.AbortWithStatusJSON(http.StatusUnauthorized, types.NewErrorResponse("Sessão expirada ou inválida"))
			return
		}

		// Determinar Role atual baseada no Banco de Dados (sobrescreve o que está no Token)
		role := RoleUser
		if user.UserId == config.OwnerID {
			role = RoleOwner
		} else if user.IsAdmin {
			role = RoleAdmin
		}

		// Resposta autenticada não vai para cache compartilhado/
		// disco do navegador. Handler de mídia que quer cache
		// privado sobrescreve explicitamente.
		c.Header("Cache-Control", "no-store")

		// Injetar dados ATUALIZADOS no contexto para uso nos controllers
		c.Set("userID", claims.UserID)
		c.Set("role", role)
		c.Next()
	}
}

// RequireRole garante que o usuário tenha um dos cargos permitidos
func RequireRole(roles ...Role) gin.HandlerFunc {
	return func(c *gin.Context) {
		userRole, exists := c.Get("role")
		if !exists {
			metrics.RecordAuthFailure("role", "missing_role")
			c.AbortWithStatusJSON(http.StatusUnauthorized, types.NewErrorResponse("Cargo não identificado"))
			return
		}

		role, ok := userRole.(Role)
		if !ok {
			metrics.RecordAuthFailure("role", "invalid_role")
			c.AbortWithStatusJSON(http.StatusUnauthorized, types.NewErrorResponse("Cargo com formato inválido"))
			return
		}

		for _, r := range roles {
			if role == r {
				c.Next()
				return
			}
		}

		// Owner sempre tem acesso a tudo
		if role == RoleOwner {
			c.Next()
			return
		}

		metrics.RecordAuthFailure("role", "forbidden")
		c.AbortWithStatusJSON(http.StatusForbidden, types.NewErrorResponse("Você não tem permissão para esta ação"))
	}
}

// AuthorizeChannel garante que o usuário tenha permissão sobre o canal especificado na URL
func AuthorizeChannel(v Deps) gin.HandlerFunc {
	return func(c *gin.Context) {
		channelIdStr := c.Param("channelId")
		if channelIdStr == "" {
			c.Next()
			return
		}

		channelId, err := strconv.ParseInt(channelIdStr, 10, 64)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusBadRequest, types.NewErrorResponse("ID do canal inválido"))
			return
		}

		ctxUserID, userExists := c.Get("userID")
		ctxRole, roleExists := c.Get("role")
		if !userExists || !roleExists {
			c.AbortWithStatusJSON(http.StatusUnauthorized, types.NewErrorResponse("Usuário não autenticado"))
			return
		}

		userID, okUser := ctxUserID.(int64)
		role, okRole := ctxRole.(Role)
		if !okUser || !okRole {
			c.AbortWithStatusJSON(http.StatusUnauthorized, types.NewErrorResponse("Dados de autenticação inválidos"))
			return
		}

		c.Set("channelID", channelId)

		// Tier (A12): admin comum mantém o suporte em canal alheio
		// (ler/editar/publicar/agendar), mas ação destrutiva —
		// desconectar o canal (DELETE /api/channel/:id) — exige
		// ser o dono do canal ou o owner do bot. Transferir tem a
		// mesma regra no handler (POST /api/channel/transfer).
		destructive := isDestructiveChannelRequest(c)
		if (role == RoleOwner || role == RoleAdmin) && !destructive {
			c.Next()
			return
		}
		if role == RoleOwner {
			c.Next()
			return
		}

		ownerID, err := v.ChannelService.GetChannelOwnerID(c.Request.Context(), channelId)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusNotFound, types.NewErrorResponse("Canal não encontrado"))
			return
		}
		if ownerID != userID {
			if destructive && role == RoleAdmin {
				// Admin já enxerga o canal no suporte: existência
				// não é segredo e o 403 explica o tier destrutivo.
				metrics.RecordAuthFailure("channel", "destructive_forbidden")
				c.AbortWithStatusJSON(http.StatusForbidden, types.NewErrorResponse("Apenas o dono do canal ou o dono do bot pode desconectar este canal"))
				return
			}
			// Usuário comum em canal alheio: mesmo 404 de canal
			// inexistente, sem oráculo de existência por ID.
			metrics.RecordAuthFailure("channel", "forbidden")
			c.AbortWithStatusJSON(http.StatusNotFound, types.NewErrorResponse("Canal não encontrado"))
			return
		}

		c.Next()
	}
}

func ValidateTelegramInitData(initData string, secondsToExpire int64) types.ValidateResult {
	params, err := url.ParseQuery(initData)
	if err != nil {
		return types.ValidateResult{IsValid: false}
	}

	data := make(map[string]string)
	var hash string

	for key, val := range params {
		if key == "hash" {
			hash = val[0]
			continue
		}
		data[key] = val[0]
	}

	// ordenar keys
	keys := make([]string, 0, len(data))
	for k := range data {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var parts []string
	for _, k := range keys {
		parts = append(parts, k+"="+data[k])
	}
	dataCheckString := strings.Join(parts, "\n")

	// gerar secret
	step1 := hmac.New(sha256.New, []byte("WebAppData"))
	step1.Write([]byte(config.TelegramBotToken))
	secretKey := step1.Sum(nil)

	h := hmac.New(sha256.New, secretKey)
	h.Write([]byte(dataCheckString))
	expectedHash := hex.EncodeToString(h.Sum(nil))

	if !hmac.Equal([]byte(expectedHash), []byte(hash)) {
		return types.ValidateResult{IsValid: false, Data: data}
	}

	authUnix, err := strconv.ParseInt(data["auth_date"], 10, 64)
	if err != nil {
		return types.ValidateResult{IsValid: false, Data: data}
	}

	// auth_date no futuro (além do skew de relógio) nunca expirava:
	// initData forjado/adiantado valia para sempre.
	if authUnix > time.Now().Unix()+300 {
		return types.ValidateResult{IsValid: false, Data: data}
	}
	if secondsToExpire != 0 {
		if time.Now().Unix()-authUnix > secondsToExpire {
			return types.ValidateResult{IsValid: false, Data: data}
		}
	}

	return types.ValidateResult{IsValid: true, Data: data}
}

// isDestructiveChannelRequest reconhece o DELETE do canal em si
// (DELETE /api/channel/<id>), não os DELETE de sub-recurso
// (botões, custom captions, separator — suporte continua podendo).
func isDestructiveChannelRequest(c *gin.Context) bool {
	if c.Request.Method != http.MethodDelete {
		return false
	}
	parts := strings.Split(strings.Trim(c.Request.URL.Path, "/"), "/")
	return len(parts) == 3 && parts[0] == "api" && parts[1] == "channel"
}
