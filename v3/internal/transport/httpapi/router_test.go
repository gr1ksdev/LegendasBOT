package httpapi

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"github.com/leirbagxis/FreddyBot/v3/internal/platform/config"
	"github.com/leirbagxis/FreddyBot/v3/internal/transport/httpapi/auth"
)

const (
	routerBotToken = "123456:router-test"
	routerSecret   = "segredo-de-teste-com-mais-de-32-chars!"
	routerUserID   = int64(123456789)
)

func newTestRouter(t *testing.T) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)

	issuer, err := auth.NewIssuer(routerSecret, "teste", time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	return NewRouter(Deps{
		Config: config.Config{
			AppEnv:           config.EnvDev,
			TelegramBotToken: routerBotToken,
		},
		Logger: zap.NewNop(),
		Issuer: issuer,
	})
}

func validInitData(t *testing.T) string {
	t.Helper()

	values := url.Values{}
	values.Set("auth_date", strconv.FormatInt(time.Now().Unix(), 10))
	values.Set("user", fmt.Sprintf(`{"id":%d,"first_name":"Ana"}`, routerUserID))

	check := "auth_date=" + values.Get("auth_date") + "\nuser=" + values.Get("user")
	secret := hmac.New(sha256.New, []byte("WebAppData"))
	secret.Write([]byte(routerBotToken))
	h := hmac.New(sha256.New, secret.Sum(nil))
	h.Write([]byte(check))
	values.Set("hash", hex.EncodeToString(h.Sum(nil)))
	return values.Encode()
}

func doJSON(r *gin.Engine, method, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestLoginAndMe(t *testing.T) {
	r := newTestRouter(t)

	rec := doJSON(r, http.MethodPost, "/api/login",
		map[string]any{"userID": routerUserID},
		map[string]string{"x-telegram-init-data": validInitData(t)})
	if rec.Code != http.StatusOK {
		t.Fatalf("login status = %d: %s", rec.Code, rec.Body.String())
	}

	var login struct {
		Token string `json:"token"`
		Role  string `json:"role"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &login); err != nil {
		t.Fatal(err)
	}
	if login.Token == "" || login.Role != "user" {
		t.Fatalf("login = %+v", login)
	}

	rec = doJSON(r, http.MethodGet, "/api/me", nil, map[string]string{"Authorization": "Bearer " + login.Token})
	if rec.Code != http.StatusOK {
		t.Fatalf("me status = %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"userId":123456789`) {
		t.Errorf("me body = %s", rec.Body.String())
	}
}

func TestLoginRejectsInvalidInitData(t *testing.T) {
	r := newTestRouter(t)
	rec := doJSON(r, http.MethodPost, "/api/login",
		map[string]any{"userID": routerUserID},
		map[string]string{"x-telegram-init-data": "user=%7B%7D&hash=deadbeef"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, quer 401", rec.Code)
	}
}

func TestMeRequiresToken(t *testing.T) {
	r := newTestRouter(t)
	rec := doJSON(r, http.MethodGet, "/api/me", nil, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, quer 401", rec.Code)
	}
}

func TestOpenAPIServed(t *testing.T) {
	r := newTestRouter(t)
	for _, path := range []string{"/api/openapi.json", "/api/openapi.yaml"} {
		rec := doJSON(r, http.MethodGet, path, nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d", path, rec.Code)
		}
	}
}

func TestDashboardServedWhenBuilt(t *testing.T) {
	gin.SetMode(gin.TestMode)

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>dashboard v3</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}

	issuer, err := auth.NewIssuer(routerSecret, "teste", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	r := NewRouter(Deps{
		Config: config.Config{
			AppEnv:           config.EnvDev,
			TelegramBotToken: routerBotToken,
			DashboardDir:     dir,
		},
		Logger: zap.NewNop(),
		Issuer: issuer,
	})

	rec := doJSON(r, http.MethodGet, "/", nil, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "dashboard v3") {
		t.Fatalf("GET / = %d %q", rec.Code, rec.Body.String())
	}

	rec = doJSON(r, http.MethodGet, "/api/nao-existe", nil, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET /api/nao-existe = %d, quer 404", rec.Code)
	}
}
