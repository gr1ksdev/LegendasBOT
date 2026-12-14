package middleware

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	apperrors "github.com/leirbagxis/FreddyBot/pkg/errors"
)

func errorHandlerRouter(handler gin.HandlerFunc) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RequestID())
	r.Use(ErrorHandler())
	r.GET("/x", handler)
	return r
}

// S3: erro interno (AppError 500 ou erro cru) vira mensagem genérica.
func TestErrorHandlerGenericInternal(t *testing.T) {
	cases := map[string]gin.HandlerFunc{
		"appError500": func(c *gin.Context) {
			c.Error(apperrors.Internal(errors.New("redis: dial tcp 10.0.0.5:6379 refused")))
		},
		"rawError": func(c *gin.Context) {
			c.Error(errors.New("gorm: relation \"users\" does not exist"))
		},
		"appError500Custom": func(c *gin.Context) {
			c.Error(apperrors.New(http.StatusInternalServerError, "Erro ao buscar configurações: pq: segredo"))
		},
	}
	for name, handler := range cases {
		t.Run(name, func(t *testing.T) {
			w := httptest.NewRecorder()
			errorHandlerRouter(handler).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/x", nil))
			if w.Code != http.StatusInternalServerError {
				t.Fatalf("status = %d, esperado 500", w.Code)
			}
			body := w.Body.String()
			for _, leak := range []string{"redis", "10.0.0.5", "gorm", "pq:", "segredo"} {
				if strings.Contains(body, leak) {
					t.Fatalf("resposta vazou %q: %s", leak, body)
				}
			}
			if !strings.Contains(body, "Erro interno do servidor") {
				t.Fatalf("esperava mensagem genérica: %s", body)
			}
			if w.Header().Get(RequestIDHeader) == "" {
				t.Fatal("resposta sem X-Request-ID para correlação com o log")
			}
		})
	}
}

// Erro 4xx mantém a mensagem (o cliente precisa agir sobre ela).
func TestErrorHandlerKeepsClientErrorMessage(t *testing.T) {
	w := httptest.NewRecorder()
	r := errorHandlerRouter(func(c *gin.Context) {
		c.Error(apperrors.BadRequest("target inválido"))
	})
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/x", nil))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, esperado 400", w.Code)
	}
	if !strings.Contains(w.Body.String(), "target inválido") {
		t.Fatalf("mensagem 4xx deveria ser mantida: %s", w.Body.String())
	}
}
