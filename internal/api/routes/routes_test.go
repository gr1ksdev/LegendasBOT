package routes

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/leirbagxis/FreddyBot/internal/container"
)

// TestScopeMiddlewares trava o comportamento dos escopos do registro
// declarativo: pública não passa pelo JWT, protegida/canal/admin sim.
// (O conjunto de rotas em si é travado pelo teste de contrato OpenAPI.)
func TestScopeMiddlewares(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	RegisterRoutes(engine, &container.AppContainer{})

	cases := []struct {
		method, path, body string
		wantNot            int // status que NÃO pode vir
		want               int // 0 = só checa wantNot
	}{
		// Login é público (checado à parte, pela mensagem).
		{http.MethodGet, "/api/ping", "", 0, http.StatusUnauthorized},
		{http.MethodGet, "/api/channel/-100", "", 0, http.StatusUnauthorized},
		{http.MethodGet, "/api/admin/overview", "", 0, http.StatusUnauthorized},
	}
	// Login sem token: pode dar 401 do próprio controller
	// (credencial inválida), mas nunca o 401 do middleware JWT.
	{
		req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		if strings.Contains(rec.Body.String(), "Acesso não autorizado") {
			t.Errorf("login caiu no middleware JWT: %d %s", rec.Code, rec.Body.String())
		}
	}

	for _, tc := range cases {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		if tc.want != 0 && rec.Code != tc.want {
			t.Errorf("%s %s = %d, quer %d", tc.method, tc.path, rec.Code, tc.want)
		}
		if tc.wantNot != 0 && rec.Code == tc.wantNot {
			t.Errorf("%s %s = %d, não podia ser esse status", tc.method, tc.path, rec.Code)
		}
	}
}
