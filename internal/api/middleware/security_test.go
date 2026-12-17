package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func securityTestRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(SecurityHeaders())
	r.Use(CSRF([]string{"https://app.example.com"}))
	r.GET("/api/ping", func(c *gin.Context) { c.Status(http.StatusOK) })
	r.POST("/api/thing", func(c *gin.Context) { c.Status(http.StatusOK) })
	r.POST("/api/login", func(c *gin.Context) { c.Status(http.StatusOK) })
	return r
}

func TestSecurityHeadersPresent(t *testing.T) {
	r := securityTestRouter()
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/ping", nil))
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("nosniff ausente: %v", rec.Header())
	}
	csp := rec.Header().Get("Content-Security-Policy")
	if csp == "" {
		t.Fatal("CSP ausente")
	}
	// img/media restritos ao CDN do Telegram (sem https: genérico).
	for _, want := range []string{
		"img-src 'self' data: blob: https://t.me https://telegram.org https://*.telegram.org",
		"media-src 'self' blob: https://t.me https://telegram.org https://*.telegram.org",
	} {
		if !strings.Contains(csp, want) {
			t.Errorf("CSP sem %q: %s", want, csp)
		}
	}
	if strings.Contains(csp, "img-src 'self' data: blob: https:;") ||
		strings.Contains(csp, "media-src 'self' blob: https:;") {
		t.Errorf("CSP com https: genérico em img/media: %s", csp)
	}
	// Cookie CSRF emitido para o dashboard ler e devolver no header.
	found := false
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == CSRFCookieName && cookie.Value != "" && !cookie.HttpOnly {
			found = true
		}
	}
	if !found {
		t.Fatal("cookie csrf_token não emitido")
	}
}

func TestCSRFBlocksCookieMutationWithoutToken(t *testing.T) {
	r := securityTestRouter()
	req := httptest.NewRequest(http.MethodPost, "/api/thing", nil)
	req.AddCookie(&http.Cookie{Name: "token", Value: "jwt"})
	req.AddCookie(&http.Cookie{Name: CSRFCookieName, Value: "abc"})
	req.Header.Set("Origin", "https://evil.example.com")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("esperado 403, got %d", rec.Code)
	}
}

func TestCSRFAcceptsDoubleSubmitAndBearerAndSameOrigin(t *testing.T) {
	r := securityTestRouter()

	// Double-submit correto.
	req := httptest.NewRequest(http.MethodPost, "/api/thing", nil)
	req.AddCookie(&http.Cookie{Name: "token", Value: "jwt"})
	req.AddCookie(&http.Cookie{Name: CSRFCookieName, Value: "abc"})
	req.Header.Set(CSRFHeaderName, "abc")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("double-submit: esperado 200, got %d", rec.Code)
	}

	// Bearer é isento (não é credencial ambiente).
	req = httptest.NewRequest(http.MethodPost, "/api/thing", nil)
	req.Header.Set("Authorization", "Bearer jwt")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("bearer: esperado 200, got %d", rec.Code)
	}

	// Sessão pré-deploy sem cookie CSRF: Origin da allowlist passa.
	req = httptest.NewRequest(http.MethodPost, "/api/thing", nil)
	req.AddCookie(&http.Cookie{Name: "token", Value: "jwt"})
	req.Header.Set("Origin", "https://app.example.com")
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("origin allowlist: esperado 200, got %d", rec.Code)
	}

	// Login é isento.
	req = httptest.NewRequest(http.MethodPost, "/api/login", nil)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("login: esperado 200, got %d", rec.Code)
	}
}
