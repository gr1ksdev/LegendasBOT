package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func bodyLimitStatus(t *testing.T, method, path string, size int) int {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(BodyLimit(MaxAPIRequestBodyBytes))
	r.Handle(method, "/api/channel/:channelId/post", func(c *gin.Context) { c.Status(http.StatusOK) })
	r.Handle(method, "/api/channel/:channelId/caption", func(c *gin.Context) { c.Status(http.StatusOK) })

	req := httptest.NewRequest(method, path, strings.NewReader(strings.Repeat("a", size)))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec.Code
}

func TestBodyLimitExcecaoUploadPublicacao(t *testing.T) {
	// Acima de 1 MiB: rota comum barra, publicação com mídia passa.
	if code := bodyLimitStatus(t, http.MethodPost, "/api/channel/-1001/caption", 2<<20); code != http.StatusRequestEntityTooLarge {
		t.Fatalf("rota comum acima de 1 MiB deveria dar 413, veio %d", code)
	}
	if code := bodyLimitStatus(t, http.MethodPost, "/api/channel/-1001/post", 2<<20); code != http.StatusOK {
		t.Fatalf("upload de publicação acima de 1 MiB deveria passar, veio %d", code)
	}
	// Acima do teto próprio da publicação, barra também.
	if code := bodyLimitStatus(t, http.MethodPost, "/api/channel/-1001/post", int(MaxPublishRequestBodyBytes)+1); code != http.StatusRequestEntityTooLarge {
		t.Fatalf("upload acima do teto deveria dar 413, veio %d", code)
	}
}
