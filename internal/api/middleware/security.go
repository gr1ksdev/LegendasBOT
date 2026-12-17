package middleware

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/leirbagxis/FreddyBot/internal/api/types"
	"github.com/leirbagxis/FreddyBot/pkg/config"
)

// SecurityHeaders aplica os headers de segurança em toda resposta
// (API, dashboard e binários). A CSP é compatível com o Mini App:
// script do telegram.org, fontes do Google e frame-ancestors do
// Telegram (o dashboard roda em iframe do web.telegram.org).
func SecurityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.Writer.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.Set("Content-Security-Policy", strings.Join([]string{
			"default-src 'self'",
			"script-src 'self' https://telegram.org",
			"style-src 'self' 'unsafe-inline' https://fonts.googleapis.com",
			"font-src 'self' data: https://fonts.gstatic.com",
			// img/media só self/blob/data + CDN do Telegram (foto de
			// perfil t.me/*.telegram.org): https: genérico deixava
			// qualquer origem externa carregar/exfiltrar via <img>.
			"img-src 'self' data: blob: https://t.me https://telegram.org https://*.telegram.org",
			"media-src 'self' blob: https://t.me https://telegram.org https://*.telegram.org",
			"connect-src 'self' https: wss:",
			"object-src 'none'",
			"base-uri 'self'",
			"form-action 'self'",
			"frame-ancestors 'self' https://web.telegram.org https://*.telegram.org",
		}, "; "))
		if config.AppEnv != "dev" || c.GetHeader("X-Forwarded-Proto") == "https" || c.Request.TLS != nil {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		c.Next()
	}
}

const (
	CSRFCookieName = "csrf_token"
	CSRFHeaderName = "X-CSRF-Token"
)

// SetCSRFCookie emite o cookie do double-submit (legível pelo JS do
// dashboard de propósito; o segredo é a igualdade cookie==header, que
// um site cross-origin não consegue produzir).
func SetCSRFCookie(c *gin.Context) string {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return ""
	}
	token := hex.EncodeToString(raw)
	sameSite := http.SameSiteLaxMode
	if config.AppEnv != "dev" {
		sameSite = http.SameSiteNoneMode
	}
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     CSRFCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   43200,
		HttpOnly: false,
		Secure:   config.AppEnv != "dev",
		SameSite: sameSite,
	})
	return token
}

// CSRF protege mutações autenticadas por cookie (SameSite=None no Mini
// App não basta). Bearer não é credencial ambiente: passa direto.
// Aceita header == cookie (double-submit) ou Origin/Referer da própria
// origem / allowlist CORS — o segundo caminho cobre sessões emitidas
// antes deste middleware (sem cookie csrf) sem abrir cross-site: um
// POST forjado de outro site traz Origin estrangeiro e não lê o cookie.
func CSRF(allowOrigins []string) gin.HandlerFunc {
	allowed := make(map[string]bool, len(allowOrigins))
	for _, o := range allowOrigins {
		allowed[strings.TrimSuffix(o, "/")] = true
	}
	return func(c *gin.Context) {
		// Garante o cookie para o dashboard poder mandar o header.
		if _, err := c.Cookie(CSRFCookieName); err != nil {
			SetCSRFCookie(c)
		}

		switch c.Request.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			c.Next()
			return
		}
		path := c.Request.URL.Path
		if path == "/api/login" || path == "/api/log/client-error" || path == "/webhook" {
			c.Next()
			return
		}
		if strings.HasPrefix(c.GetHeader("Authorization"), "Bearer ") {
			c.Next()
			return
		}
		if _, err := c.Cookie("token"); err != nil {
			c.Next() // sem credencial ambiente; o JWT barra se precisar
			return
		}

		cookieToken, _ := c.Cookie(CSRFCookieName)
		headerToken := c.GetHeader(CSRFHeaderName)
		if cookieToken != "" && headerToken != "" &&
			subtle.ConstantTimeCompare([]byte(cookieToken), []byte(headerToken)) == 1 {
			c.Next()
			return
		}
		if originAllowed(c, allowed) {
			c.Next()
			return
		}
		c.AbortWithStatusJSON(http.StatusForbidden, types.NewErrorResponse("CSRF token inválido ou ausente"))
	}
}

func originAllowed(c *gin.Context, allowed map[string]bool) bool {
	origin := c.GetHeader("Origin")
	if origin == "" {
		if ref := c.GetHeader("Referer"); ref != "" {
			if u, err := url.Parse(ref); err == nil && u.Scheme != "" && u.Host != "" {
				origin = u.Scheme + "://" + u.Host
			}
		}
	}
	if origin == "" {
		return false
	}
	origin = strings.TrimSuffix(origin, "/")
	if allowed[origin] {
		return true
	}
	// Mesma origem do Host da request (dashboard servido pelo processo).
	if u, err := url.Parse(origin); err == nil {
		return u.Host == c.Request.Host
	}
	return false
}
