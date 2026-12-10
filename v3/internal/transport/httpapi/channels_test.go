package httpapi

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/leirbagxis/FreddyBot/v3/internal/domains/channelpost"
	"github.com/leirbagxis/FreddyBot/v3/internal/domains/channels"
	"github.com/leirbagxis/FreddyBot/v3/internal/platform/config"
	"github.com/leirbagxis/FreddyBot/v3/internal/transport/httpapi/auth"
)

type fakeChannelManager struct {
	updated      bool
	buttonCalls  int
	layoutCalls  int
	permCalls    int
	lastButtonID string
}

func (f *fakeChannelManager) ListSummaries(context.Context, int64) ([]channels.Summary, error) {
	return []channels.Summary{{ID: -1001, Title: "Anime Legends", Username: "animelegends", OwnerID: routerUserID}}, nil
}

func (f *fakeChannelManager) GetForOwner(_ context.Context, actorID, channelID int64) (*channelpost.Channel, error) {
	if channelID == -100404 {
		return nil, channels.ErrNotFound
	}
	if actorID != routerUserID {
		return nil, channels.ErrForbidden
	}
	return &channelpost.Channel{
		ID: channelID, Title: "Anime Legends", OwnerID: routerUserID, DynamicLinks: true,
		DefaultCaption: &channelpost.Caption{Text: "legenda", LinkPreview: true},
		Buttons:        []channelpost.Button{{Label: "Abrir", URL: "https://t.me/animelegends", Row: 0, Col: 0}},
	}, nil
}

func (f *fakeChannelManager) UpdateCaption(context.Context, int64, int64, string, bool) error {
	f.updated = true
	return nil
}

func (f *fakeChannelManager) CreateButton(context.Context, int64, int64, channels.ButtonInput) error {
	f.buttonCalls++
	return nil
}

func (f *fakeChannelManager) UpdateButton(_ context.Context, _, _ int64, buttonID string, _ channels.ButtonInput) error {
	f.buttonCalls++
	f.lastButtonID = buttonID
	return nil
}

func (f *fakeChannelManager) DeleteButton(_ context.Context, _, _ int64, buttonID string) error {
	f.buttonCalls++
	f.lastButtonID = buttonID
	return nil
}

func (f *fakeChannelManager) UpdateButtonsLayout(context.Context, int64, int64, []channels.ButtonPosition) error {
	f.layoutCalls++
	return nil
}

func (f *fakeChannelManager) UpdateMessagePermissions(context.Context, int64, int64, channelpost.MessagePermissions) error {
	f.permCalls++
	return nil
}

func (f *fakeChannelManager) UpdateButtonPermissions(context.Context, int64, int64, channelpost.ButtonPermissions) error {
	f.permCalls++
	return nil
}

func newChannelsRouter(t *testing.T, manager *fakeChannelManager) (*gin.Engine, string, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	issuer, err := auth.NewIssuer(routerSecret, "teste", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	r := NewRouter(Deps{
		Config:   config.Config{AppEnv: config.EnvDev, TelegramBotToken: routerBotToken},
		Logger:   zap.NewNop(),
		Issuer:   issuer,
		Channels: manager,
	})

	ownerToken, _, _ := issuer.Issue(routerUserID, auth.RoleUser)
	otherToken, _, _ := issuer.Issue(555, auth.RoleUser)
	return r, ownerToken, otherToken
}

func TestChannelRoutes(t *testing.T) {
	manager := &fakeChannelManager{}
	r, ownerToken, otherToken := newChannelsRouter(t, manager)
	owner := map[string]string{"Authorization": "Bearer " + ownerToken}
	other := map[string]string{"Authorization": "Bearer " + otherToken}

	rec := doJSON(r, http.MethodGet, "/api/me/channels", nil, owner)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"title":"Anime Legends"`) {
		t.Fatalf("me/channels = %d %s", rec.Code, rec.Body.String())
	}

	rec = doJSON(r, http.MethodGet, "/api/channel/-1001", nil, owner)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"channelId":-1001`) || !strings.Contains(rec.Body.String(), `"text":"legenda"`) {
		t.Fatalf("get channel = %d %s", rec.Code, rec.Body.String())
	}

	rec = doJSON(r, http.MethodGet, "/api/channel/-1001", nil, other)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("outro dono: %d %s", rec.Code, rec.Body.String())
	}

	rec = doJSON(r, http.MethodGet, "/api/channel/-100404", nil, owner)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("não encontrado: %d", rec.Code)
	}

	rec = doJSON(r, http.MethodGet, "/api/channel/abc", nil, owner)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("id inválido: %d", rec.Code)
	}

	rec = doJSON(r, http.MethodPut, "/api/channel/-1001/caption", map[string]any{"text": "nova", "linkPreview": false}, owner)
	if rec.Code != http.StatusOK || !manager.updated {
		t.Fatalf("update caption = %d %s updated=%v", rec.Code, rec.Body.String(), manager.updated)
	}

	rec = doJSON(r, http.MethodPost, "/api/channel/-1001/buttons", map[string]any{"label": "Abrir", "url": "https://t.me/x", "row": 0, "col": 0}, owner)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create button = %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(r, http.MethodPut, "/api/channel/-1001/buttons/btn-1", map[string]any{"label": "Novo", "url": "https://t.me/y"}, owner)
	if rec.Code != http.StatusOK || manager.lastButtonID != "btn-1" {
		t.Fatalf("update button = %d id=%s", rec.Code, manager.lastButtonID)
	}
	rec = doJSON(r, http.MethodPut, "/api/channel/-1001/buttons/layout", map[string]any{"positions": []map[string]any{{"id": "btn-1", "row": 1, "col": 0}}}, owner)
	if rec.Code != http.StatusOK || manager.layoutCalls != 1 {
		t.Fatalf("layout = %d calls=%d", rec.Code, manager.layoutCalls)
	}
	rec = doJSON(r, http.MethodPut, "/api/channel/-1001/message-permissions", map[string]any{"message": true, "photo": false}, owner)
	if rec.Code != http.StatusOK {
		t.Fatalf("message perms = %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(r, http.MethodPut, "/api/channel/-1001/button-permissions", map[string]any{"photo": true}, owner)
	if rec.Code != http.StatusOK || manager.permCalls != 2 {
		t.Fatalf("button perms = %d calls=%d", rec.Code, manager.permCalls)
	}
	rec = doJSON(r, http.MethodDelete, "/api/channel/-1001/buttons/btn-1", nil, owner)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete button = %d", rec.Code)
	}

	rec = doJSON(r, http.MethodGet, "/api/me/channels", nil, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("sem token: %d", rec.Code)
	}
}
