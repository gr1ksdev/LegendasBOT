package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/leirbagxis/FreddyBot/v3/internal/domains/users"
	"github.com/leirbagxis/FreddyBot/v3/internal/platform/config"
	"github.com/leirbagxis/FreddyBot/v3/internal/transport/httpapi/auth"
)

type fakeUserRoles struct {
	byID map[int64]*users.User
}

func (f *fakeUserRoles) Get(_ context.Context, id int64) (*users.User, error) {
	return f.byID[id], nil
}

func devRouter(t *testing.T, cfg config.Config, roles *fakeUserRoles) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)

	issuer, err := auth.NewIssuer(routerSecret, "teste", time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	deps := Deps{
		Config: cfg,
		Logger: zap.NewNop(),
		Issuer: issuer,
	}
	if roles != nil {
		deps.Users = roles
	}
	return NewRouter(deps)
}

func TestAuthConfigDisabledByDefault(t *testing.T) {
	r := devRouter(t, config.Config{
		AppEnv:           config.EnvDev,
		TelegramBotToken: routerBotToken,
	}, nil)

	rec := doJSON(r, http.MethodGet, "/api/auth/config", nil, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"devLoginEnabled":false`) {
		t.Fatalf("auth/config = %d %s", rec.Code, rec.Body.String())
	}

	rec = doJSON(r, http.MethodPost, "/api/dev/login", map[string]any{}, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("dev login desabilitado: %d %s", rec.Code, rec.Body.String())
	}
}

func TestDevLoginEnabled(t *testing.T) {
	r := devRouter(t, config.Config{
		AppEnv:           config.EnvDev,
		TelegramBotToken: routerBotToken,
		DevAuthEnabled:   true,
		DevUserID:        42,
		DevRole:          "admin",
		OwnerID:          42,
	}, nil)

	rec := doJSON(r, http.MethodGet, "/api/auth/config", nil, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"devLoginEnabled":true`) {
		t.Fatalf("auth/config = %d %s", rec.Code, rec.Body.String())
	}

	rec = doJSON(r, http.MethodPost, "/api/dev/login", map[string]any{}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("dev login = %d %s", rec.Code, rec.Body.String())
	}

	var login struct {
		Token string `json:"token"`
		Role  string `json:"role"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &login); err != nil {
		t.Fatal(err)
	}
	if login.Role != "admin" || login.Token == "" {
		t.Fatalf("login = %+v", login)
	}

	rec = doJSON(r, http.MethodGet, "/api/me", nil, map[string]string{"Authorization": "Bearer " + login.Token})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"userId":42`) {
		t.Fatalf("me = %d %s", rec.Code, rec.Body.String())
	}

	// override por requisição (somente dev)
	rec = doJSON(r, http.MethodPost, "/api/dev/login", map[string]any{"userID": 7, "role": "user"}, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"role":"user"`) {
		t.Fatalf("dev login override = %d %s", rec.Code, rec.Body.String())
	}

	// role inválida
	rec = doJSON(r, http.MethodPost, "/api/dev/login", map[string]any{"role": "root"}, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("role inválida = %d", rec.Code)
	}
}

func TestDevLoginDisabledInProd(t *testing.T) {
	r := devRouter(t, config.Config{
		AppEnv:           config.EnvProd,
		TelegramBotToken: routerBotToken,
		DevAuthEnabled:   true,
		DevUserID:        42,
		DevRole:          "admin",
	}, nil)

	rec := doJSON(r, http.MethodGet, "/api/auth/config", nil, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"devLoginEnabled":false`) {
		t.Fatalf("auth/config prod = %d %s", rec.Code, rec.Body.String())
	}

	rec = doJSON(r, http.MethodPost, "/api/dev/login", map[string]any{}, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("dev login em prod = %d", rec.Code)
	}
}

func TestLoginRoleFromDatabase(t *testing.T) {
	roles := &fakeUserRoles{byID: map[int64]*users.User{
		routerUserID: {ID: routerUserID, FirstName: "Ana", IsAdmin: true},
	}}
	r := devRouter(t, config.Config{
		AppEnv:           config.EnvDev,
		TelegramBotToken: routerBotToken,
	}, roles)

	rec := doJSON(r, http.MethodPost, "/api/login",
		map[string]any{"userID": routerUserID},
		map[string]string{"x-telegram-init-data": validInitData(t)})
	if rec.Code != http.StatusOK {
		t.Fatalf("login = %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"role":"admin"`) {
		t.Fatalf("role deveria ser admin do banco: %s", rec.Body.String())
	}
}
