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
	updated bool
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

	rec = doJSON(r, http.MethodGet, "/api/me/channels", nil, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("sem token: %d", rec.Code)
	}
}
