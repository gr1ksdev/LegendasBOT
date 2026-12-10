package httpapi

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/leirbagxis/FreddyBot/v3/internal/domains/admin"
	"github.com/leirbagxis/FreddyBot/v3/internal/platform/config"
	"github.com/leirbagxis/FreddyBot/v3/internal/transport/httpapi/auth"
)

type fakeAdminStore struct {
	users    map[int64]*admin.UserSummary
	settings map[string]string
}

func newFakeAdminStore() *fakeAdminStore {
	return &fakeAdminStore{
		users: map[int64]*admin.UserSummary{
			1: {ID: 1, FirstName: "Admin", IsAdmin: true},
			2: {ID: 2, FirstName: "Comum"},
		},
		settings: map[string]string{"maintenance": `false`},
	}
}

func (f *fakeAdminStore) ListUsers(context.Context, int, int) ([]admin.UserSummary, error) {
	var out []admin.UserSummary
	for _, u := range f.users {
		out = append(out, *u)
	}
	return out, nil
}

func (f *fakeAdminStore) CountUsers(context.Context) (int64, error) { return int64(len(f.users)), nil }

func (f *fakeAdminStore) GetUser(_ context.Context, id int64) (*admin.UserSummary, error) {
	return f.users[id], nil
}

func (f *fakeAdminStore) ListChannels(context.Context, int, int) ([]admin.ChannelSummary, error) {
	return []admin.ChannelSummary{{ID: -100, Title: "Canal", OwnerID: 1}}, nil
}

func (f *fakeAdminStore) CountChannels(context.Context) (int64, error) { return 1, nil }

func (f *fakeAdminStore) ListSettings(context.Context) ([]admin.Setting, error) {
	var out []admin.Setting
	for k, v := range f.settings {
		out = append(out, admin.Setting{Key: k, Value: []byte(v)})
	}
	return out, nil
}

func (f *fakeAdminStore) UpsertSetting(_ context.Context, key, value string) error {
	f.settings[key] = value
	return nil
}

func (f *fakeAdminStore) DeleteSetting(_ context.Context, key string) (bool, error) {
	_, ok := f.settings[key]
	delete(f.settings, key)
	return ok, nil
}

func newAdminRouter(t *testing.T) (*gin.Engine, *auth.Issuer) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	issuer, err := auth.NewIssuer(routerSecret, "teste", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	r := NewRouter(Deps{
		Config: config.Config{AppEnv: config.EnvDev, TelegramBotToken: routerBotToken},
		Logger: zap.NewNop(),
		Issuer: issuer,
		Admin:  admin.NewService(newFakeAdminStore(), 0),
	})
	return r, issuer
}

func TestAdminRoutes(t *testing.T) {
	r, issuer := newAdminRouter(t)

	adminToken, _, _ := issuer.Issue(1, auth.RoleAdmin)
	userToken, _, _ := issuer.Issue(2, auth.RoleUser)

	// sem token
	rec := doJSON(r, http.MethodGet, "/api/admin/users", nil, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("sem token: %d", rec.Code)
	}

	// usuário comum
	rec = doJSON(r, http.MethodGet, "/api/admin/users", nil, map[string]string{"Authorization": "Bearer " + userToken})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("usuário comum: %d", rec.Code)
	}

	// admin
	rec = doJSON(r, http.MethodGet, "/api/admin/users", nil, map[string]string{"Authorization": "Bearer " + adminToken})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"total":2`) {
		t.Fatalf("admin users: %d %s", rec.Code, rec.Body.String())
	}

	rec = doJSON(r, http.MethodGet, "/api/admin/overview", nil, map[string]string{"Authorization": "Bearer " + adminToken})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"channels":1`) {
		t.Fatalf("overview: %d %s", rec.Code, rec.Body.String())
	}

	// settings: salvar, listar e remover
	headers := map[string]string{"Authorization": "Bearer " + adminToken}
	rec = doJSON(r, http.MethodPut, "/api/admin/settings/maintenance", map[string]any{"enabled": true}, headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("put setting: %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(r, http.MethodGet, "/api/admin/settings", nil, headers)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"maintenance"`) {
		t.Fatalf("get settings: %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(r, http.MethodDelete, "/api/admin/settings/maintenance", nil, headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete setting: %d", rec.Code)
	}
	rec = doJSON(r, http.MethodDelete, "/api/admin/settings/maintenance", nil, headers)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("delete inexistente: %d", rec.Code)
	}
}
