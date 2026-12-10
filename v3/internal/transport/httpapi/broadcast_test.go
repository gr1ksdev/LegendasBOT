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
	"github.com/leirbagxis/FreddyBot/v3/internal/domains/broadcast"
	"github.com/leirbagxis/FreddyBot/v3/internal/platform/config"
	"github.com/leirbagxis/FreddyBot/v3/internal/transport/httpapi/auth"
)

type fakeBroadcastManager struct {
	job      *broadcast.Job
	err      error
	canceled bool
	retried  bool
}

func (f *fakeBroadcastManager) Enqueue(_ context.Context, _ int64, in broadcast.JobInput) (*broadcast.Job, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &broadcast.Job{ID: "job-1", Audience: in.Audience, Message: in.Message, Status: broadcast.StatusQueued, Total: 42}, nil
}

func (f *fakeBroadcastManager) PreviewCount(context.Context, string, int64) (int, error) {
	return 42, f.err
}

func (f *fakeBroadcastManager) Get(_ context.Context, id string) (*broadcast.Job, error) {
	if f.err != nil {
		return nil, f.err
	}
	if id != "job-1" {
		return nil, broadcast.ErrNotFound
	}
	return &broadcast.Job{ID: id, Status: broadcast.StatusDone, Total: 42, Sent: 40, Failed: 2}, nil
}

func (f *fakeBroadcastManager) List(context.Context, int, int) ([]broadcast.Job, int64, error) {
	return []broadcast.Job{{ID: "job-1", Status: broadcast.StatusDone, Total: 42}}, 1, f.err
}

func (f *fakeBroadcastManager) Cancel(_ context.Context, id string) error {
	if f.err != nil {
		return f.err
	}
	if id != "job-1" {
		return broadcast.ErrNotFound
	}
	f.canceled = true
	return nil
}

func (f *fakeBroadcastManager) RetryFailed(_ context.Context, id string) error {
	if f.err != nil {
		return f.err
	}
	if id != "job-1" {
		return broadcast.ErrNotFound
	}
	f.retried = true
	return nil
}

func newBroadcastRouter(t *testing.T, manager *fakeBroadcastManager) (*gin.Engine, string, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	issuer, err := auth.NewIssuer(routerSecret, "teste", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	store := newFakeAdminStore()
	r := NewRouter(Deps{
		Config:    config.Config{AppEnv: config.EnvDev, TelegramBotToken: routerBotToken},
		Logger:    zap.NewNop(),
		Issuer:    issuer,
		Admin:     admin.NewService(store, 0),
		Broadcast: manager,
	})

	adminToken, _, _ := issuer.Issue(1, auth.RoleAdmin)
	userToken, _, _ := issuer.Issue(2, auth.RoleUser)
	return r, adminToken, userToken
}

func TestBroadcastRoutes(t *testing.T) {
	manager := &fakeBroadcastManager{}
	r, adminToken, userToken := newBroadcastRouter(t, manager)
	admin := map[string]string{"Authorization": "Bearer " + adminToken}
	user := map[string]string{"Authorization": "Bearer " + userToken}

	// usuário comum não acessa
	rec := doJSON(r, http.MethodPost, "/api/admin/broadcast", map[string]any{"audience": "users", "text": "oi"}, user)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("usuário comum: %d", rec.Code)
	}

	// criar (202)
	rec = doJSON(r, http.MethodPost, "/api/admin/broadcast", map[string]any{"audience": "users", "text": "oi"}, admin)
	if rec.Code != http.StatusAccepted || !strings.Contains(rec.Body.String(), `"id":"job-1"`) {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}

	// preview count
	rec = doJSON(r, http.MethodPost, "/api/admin/broadcast/preview-count", map[string]any{"audience": "channels"}, admin)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"count":42`) {
		t.Fatalf("preview: %d %s", rec.Code, rec.Body.String())
	}

	// listar e obter
	rec = doJSON(r, http.MethodGet, "/api/admin/broadcasts", nil, admin)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"total":1`) {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(r, http.MethodGet, "/api/admin/broadcasts/job-1", nil, admin)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"sent":40`) {
		t.Fatalf("get: %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(r, http.MethodGet, "/api/admin/broadcasts/inexistente", nil, admin)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("get 404: %d", rec.Code)
	}

	// cancelar e retentar
	rec = doJSON(r, http.MethodPost, "/api/admin/broadcasts/job-1/cancel", nil, admin)
	if rec.Code != http.StatusOK || !manager.canceled {
		t.Fatalf("cancel: %d canceled=%v", rec.Code, manager.canceled)
	}
	rec = doJSON(r, http.MethodPost, "/api/admin/broadcasts/job-1/retry", nil, admin)
	if rec.Code != http.StatusOK || !manager.retried {
		t.Fatalf("retry: %d retried=%v", rec.Code, manager.retried)
	}
}

func TestBroadcastErrorMapping(t *testing.T) {
	manager := &fakeBroadcastManager{err: broadcast.ErrEmptyMessage}
	r, adminToken, _ := newBroadcastRouter(t, manager)
	admin := map[string]string{"Authorization": "Bearer " + adminToken}

	rec := doJSON(r, http.MethodPost, "/api/admin/broadcast", map[string]any{"audience": "users", "text": ""}, admin)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("esperava 400, obteve %d %s", rec.Code, rec.Body.String())
	}
}
