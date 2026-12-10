package httpapi

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/leirbagxis/FreddyBot/v3/internal/domains/accounts"
	"github.com/leirbagxis/FreddyBot/v3/internal/domains/accounts/mtproto"
	"github.com/leirbagxis/FreddyBot/v3/internal/platform/config"
	"github.com/leirbagxis/FreddyBot/v3/internal/transport/httpapi/auth"
)

type fakeAccountStore struct {
	acc     *accounts.ConnectedAccount
	deleted bool
}

func (f *fakeAccountStore) LoadSession(context.Context, int64) ([]byte, *accounts.ConnectedAccount, error) {
	return nil, f.acc, nil
}

func (f *fakeAccountStore) Delete(context.Context, int64) (bool, error) {
	f.deleted = true
	return true, nil
}

type fakeMTProtoAuth struct {
	status *mtproto.Status
}

func (f *fakeMTProtoAuth) SendCode(context.Context, int64, string) (*mtproto.Status, error) {
	return f.status, nil
}

func (f *fakeMTProtoAuth) VerifyCode(context.Context, int64, string) (*mtproto.Status, error) {
	return f.status, nil
}

func (f *fakeMTProtoAuth) VerifyPassword(context.Context, int64, string) (*mtproto.Status, error) {
	return f.status, nil
}

func (f *fakeMTProtoAuth) GetStatus(context.Context, int64) (*mtproto.Status, error) {
	return f.status, nil
}

func newAccountRouter(t *testing.T, store *fakeAccountStore, authFlow *fakeMTProtoAuth) (*gin.Engine, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	issuer, err := auth.NewIssuer(routerSecret, "teste", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	r := NewRouter(Deps{
		Config:       config.Config{AppEnv: config.EnvDev, TelegramBotToken: routerBotToken},
		Logger:       zap.NewNop(),
		Issuer:       issuer,
		AccountStore: store,
		MTProtoAuth:  authFlow,
	})

	token, _, _ := issuer.Issue(routerUserID, auth.RoleUser)
	return r, token
}

func TestAccountRoutes(t *testing.T) {
	store := &fakeAccountStore{}
	authFlow := &fakeMTProtoAuth{status: &mtproto.Status{Step: mtproto.StepCode}}
	r, token := newAccountRouter(t, store, authFlow)
	headers := map[string]string{"Authorization": "Bearer " + token}

	// desconectado
	rec := doJSON(r, http.MethodGet, "/api/account", nil, headers)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"connected":false`) {
		t.Fatalf("account: %d %s", rec.Code, rec.Body.String())
	}

	// conectado
	store.acc = &accounts.ConnectedAccount{TelegramUserID: 555, Username: "ana", FirstName: "Ana"}
	rec = doJSON(r, http.MethodGet, "/api/account", nil, headers)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"telegramUserId":555`) {
		t.Fatalf("account conectado: %d %s", rec.Code, rec.Body.String())
	}

	// connect sem telefone → 400
	rec = doJSON(r, http.MethodPost, "/api/account/connect", map[string]any{}, headers)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("connect sem telefone: %d", rec.Code)
	}

	// connect válido
	rec = doJSON(r, http.MethodPost, "/api/account/connect", map[string]any{"phone": "+5511999999999"}, headers)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"step":"code"`) {
		t.Fatalf("connect: %d %s", rec.Code, rec.Body.String())
	}

	// verify e password
	for _, path := range []string{"/api/account/verify", "/api/account/password"} {
		body := map[string]any{"code": "12345", "password": "segredo"}
		rec = doJSON(r, http.MethodPost, path, body, headers)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
	}

	// erro de fluxo → 400
	authFlow.status = &mtproto.Status{Step: mtproto.StepError, Error: "código inválido"}
	rec = doJSON(r, http.MethodPost, "/api/account/verify", map[string]any{"code": "1"}, headers)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("verify erro: %d", rec.Code)
	}

	// status
	rec = doJSON(r, http.MethodGet, "/api/account/status", nil, headers)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"step":"error"`) {
		t.Fatalf("status: %d %s", rec.Code, rec.Body.String())
	}

	// desconectar
	rec = doJSON(r, http.MethodDelete, "/api/account", nil, headers)
	if rec.Code != http.StatusOK || !store.deleted {
		t.Fatalf("delete: %d deleted=%v", rec.Code, store.deleted)
	}

	// sem token
	rec = doJSON(r, http.MethodGet, "/api/account", nil, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("sem token: %d", rec.Code)
	}
}
