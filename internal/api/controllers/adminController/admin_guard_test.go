package admincontroller

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/leirbagxis/FreddyBot/internal/api/middleware"
	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/container"
	"github.com/leirbagxis/FreddyBot/internal/core/services"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
	"github.com/leirbagxis/FreddyBot/pkg/config"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

const (
	testOwnerID = int64(1001)
	testAdminID = int64(2002)
	testUserID  = int64(3003)
)

type adminTestEnv struct {
	deps   Deps
	db     *gorm.DB
	redis  *redis.Client
	router *gin.Engine
}

func setupAdminTest(t *testing.T) *adminTestEnv {
	t.Helper()
	gin.SetMode(gin.TestMode)

	oldOwner := config.OwnerID
	config.OwnerID = testOwnerID
	t.Cleanup(func() { config.OwnerID = oldOwner })

	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis: %v", err)
	}
	t.Cleanup(mr.Close)
	redisCli := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { redisCli.Close() })

	oldFn := noticeRedisClientFn
	noticeRedisClientFn = func() *redis.Client { return redisCli }
	t.Cleanup(func() { noticeRedisClientFn = oldFn })

	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:admin-test-%d?mode=memory&cache=shared", time.Now().UnixNano())), &gorm.Config{})
	if err != nil {
		t.Fatalf("sqlite: %v", err)
	}
	if err := db.AutoMigrate(&models.User{}, &models.Channel{}, &models.ChannelEvent{}, &models.ServerConfig{}, &models.BroadcastBatch{}, &models.BroadcastJobOutcomeRecord{}, &models.AutoDeletePost{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	for _, u := range []models.User{
		{UserId: testOwnerID, FirstName: "Owner"},
		{UserId: testAdminID, FirstName: "Admin", IsAdmin: true},
		{UserId: testUserID, FirstName: "User"},
	} {
		if err := db.Create(&u).Error; err != nil {
			t.Fatalf("seed user: %v", err)
		}
	}
	if err := db.Create(&models.Channel{ID: -100999, Title: "Canal", OwnerID: testUserID}).Error; err != nil {
		t.Fatalf("seed channel: %v", err)
	}
	if err := db.Create(&models.ServerConfig{ID: 1, FixedPostBuilderKey: "legendasbot", LogsEnabled: true}).Error; err != nil {
		t.Fatalf("seed config: %v", err)
	}

	userRepo := repositories.NewUserRepository(db)
	adminPanelRepo := repositories.NewAdminPanelRepository(db)
	deps := Deps{
		AdminPanelRepo:      adminPanelRepo,
		AdminPanelService:   services.NewAdminPanelService(adminPanelRepo, nil, nil),
		BroadcastQueue:      container.NewBroadcastQueueWithClient(redisCli),
		UserService:         services.NewUserService(userRepo),
		ChannelService:      services.NewChannelService(repositories.NewChannelRepository(db), userRepo, repositories.NewSeparatorRepository(db), nil, nil),
		ServerService:       services.NewServerService(repositories.NewServerConfigRepository(db)),
		ChannelEventService: services.NewChannelEventService(repositories.NewChannelEventRepository(db)),
		CacheService:        cache.NewServiceWithClient(redisCli),
	}

	users := NewUsersAdminController(deps)
	cfg := NewConfigController(deps)
	logs := NewChannelEventsController(deps)

	r := gin.New()
	r.Use(middleware.RequestID())
	r.Use(middleware.ErrorHandler())
	// Simula o JWT: header X-Test-Actor vira userID do contexto.
	r.Use(func(c *gin.Context) {
		var id int64
		fmt.Sscan(c.GetHeader("X-Test-Actor"), &id)
		c.Set("userID", id)
		c.Next()
	})
	r.POST("/api/admin/users/:userId/admin", users.UpdateUserAdminController)
	r.POST("/api/admin/users/:userId/blacklist", users.UpdateUserBlacklistController)
	r.POST("/api/admin/notice", users.SendNoticeAdminController)
	r.PUT("/api/admin/config", cfg.UpdateConfig)
	r.DELETE("/api/admin/logs", logs.DeleteAll)

	return &adminTestEnv{deps: deps, db: db, redis: redisCli, router: r}
}

func (e *adminTestEnv) do(method, path string, actor int64, body string, headers map[string]string) *httptest.ResponseRecorder {
	var reader *bytes.Reader
	if body != "" {
		reader = bytes.NewReader([]byte(body))
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Test-Actor", fmt.Sprint(actor))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	e.router.ServeHTTP(w, req)
	return w
}

func (e *adminTestEnv) user(t *testing.T, id int64) models.User {
	t.Helper()
	var u models.User
	if err := e.db.Where("user_id = ?", id).First(&u).Error; err != nil {
		t.Fatalf("buscar usuário %d: %v", id, err)
	}
	return u
}

func (e *adminTestEnv) auditEvents(t *testing.T, action string) []models.ChannelEvent {
	t.Helper()
	var events []models.ChannelEvent
	q := e.db.Where("source = ?", services.ChannelEventSourceAdminAudit)
	if action != "" {
		q = q.Where("event_type = ?", action)
	}
	if err := q.Find(&events).Error; err != nil {
		t.Fatalf("buscar auditoria: %v", err)
	}
	return events
}

// S1: admin comum não alterna admin/blacklist, nem config, nem logs.
func TestAdminTierOwnerOnly(t *testing.T) {
	env := setupAdminTest(t)

	if w := env.do(http.MethodPost, fmt.Sprintf("/api/admin/users/%d/admin", testUserID), testAdminID, "", nil); w.Code != http.StatusForbidden {
		t.Fatalf("admin setadmin: status = %d, esperado 403 (%s)", w.Code, w.Body.String())
	}
	if env.user(t, testUserID).IsAdmin {
		t.Fatal("admin comum promoveu usuário")
	}
	if w := env.do(http.MethodPost, fmt.Sprintf("/api/admin/users/%d/blacklist", testOwnerID), testAdminID, "", nil); w.Code != http.StatusForbidden {
		t.Fatalf("admin blacklist owner: status = %d, esperado 403", w.Code)
	}
	if env.user(t, testOwnerID).IsBlacklisted {
		t.Fatal("owner foi blacklistado por admin")
	}
	if w := env.do(http.MethodPut, "/api/admin/config", testAdminID, `{"maintence":true}`, nil); w.Code != http.StatusForbidden {
		t.Fatalf("admin config: status = %d, esperado 403", w.Code)
	}
	if w := env.do(http.MethodDelete, "/api/admin/logs", testAdminID, "", nil); w.Code != http.StatusForbidden {
		t.Fatalf("admin delete logs: status = %d, esperado 403", w.Code)
	}
	// Tentativas negadas ficam auditadas.
	if got := len(env.auditEvents(t, "")); got < 4 {
		t.Fatalf("eventos de auditoria = %d, esperado >= 4 (negadas)", got)
	}
}

// S1: guardas de alvo — nem o owner altera o owner ou a si mesmo.
func TestToggleTargetGuards(t *testing.T) {
	env := setupAdminTest(t)

	if w := env.do(http.MethodPost, fmt.Sprintf("/api/admin/users/%d/blacklist", testOwnerID), testOwnerID, "", nil); w.Code != http.StatusForbidden {
		t.Fatalf("owner blacklist a si/owner: status = %d, esperado 403", w.Code)
	}
	if w := env.do(http.MethodPost, fmt.Sprintf("/api/admin/users/%d/admin", testOwnerID), testOwnerID, "", nil); w.Code != http.StatusForbidden {
		t.Fatalf("owner setadmin no owner: status = %d, esperado 403", w.Code)
	}
	if env.user(t, testOwnerID).IsBlacklisted {
		t.Fatal("owner blacklistado")
	}

	// Owner alternando terceiro funciona e audita.
	w := env.do(http.MethodPost, fmt.Sprintf("/api/admin/users/%d/admin", testUserID), testOwnerID, "", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("owner setadmin terceiro: status = %d (%s)", w.Code, w.Body.String())
	}
	if !env.user(t, testUserID).IsAdmin {
		t.Fatal("usuário não virou admin")
	}
	events := env.auditEvents(t, "toggle_admin")
	found := false
	for _, ev := range events {
		if ev.ActorID == testOwnerID && strings.Contains(ev.Metadata, fmt.Sprintf("user:%d", testUserID)) {
			found = true
		}
	}
	if !found {
		t.Fatalf("auditoria do toggle_admin não encontrada: %+v", events)
	}
}

// B8: validação antes de enfileirar — inválido é 400 e nada entra
// na fila; válido responde a contagem enfileirada.
func TestNoticeValidationAndEnqueueCount(t *testing.T) {
	env := setupAdminTest(t)
	ctx := context.Background()
	queueLen := func() int64 {
		n, _ := env.redis.LLen(ctx, container.BroadcastQueueKey).Result()
		return n
	}

	invalid := []string{
		`{"message":"oi","target":"inexistente"}`,
		`{"message":"","target":"users"}`,
		`{"message":"oi","target":"single"}`,
		`{"message":"oi","target":"user_ids","targetIds":[]}`,
		`{"message":"oi","target":"user_ids","targetIds":[0]}`,
		`{"message":"oi","target":"users","mediaType":"sticker"}`,
		`{"message":"oi","target":"users","buttons":[{"text":"","type":"url","value":"https://example.com"}]}`,
		`{"message":"oi","target":"users","buttons":[{"text":"x","type":"estranho","value":"y"}]}`,
		fmt.Sprintf(`{"message":%q,"target":"users"}`, strings.Repeat("a", maxNoticeTextLen+1)),
	}
	for _, body := range invalid {
		if w := env.do(http.MethodPost, "/api/admin/notice", testAdminID, body, nil); w.Code != http.StatusBadRequest {
			t.Fatalf("notice inválido %s: status = %d, esperado 400 (%s)", body, w.Code, w.Body.String())
		}
	}
	if n := queueLen(); n != 0 {
		t.Fatalf("fila com %d jobs após pedidos inválidos, esperado 0", n)
	}

	// Válido para todos os usuários (3 seed) com contagem na resposta.
	w := env.do(http.MethodPost, "/api/admin/notice", testAdminID, `{"message":"aviso","target":"users"}`, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("notice válido: status = %d (%s)", w.Code, w.Body.String())
	}
	var resp struct {
		Success bool `json:"success"`
		Data    struct {
			Enqueued int `json:"enqueued"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("resposta inválida: %v (%s)", err, w.Body.String())
	}
	if resp.Data.Enqueued != 3 {
		t.Fatalf("enqueued = %d, esperado 3", resp.Data.Enqueued)
	}
	if n := queueLen(); n != 3 {
		t.Fatalf("fila = %d, esperado 3", n)
	}
	if got := len(env.auditEvents(t, "broadcast_notice")); got != 1 {
		t.Fatalf("auditoria broadcast_notice = %d, esperado 1", got)
	}
}

// B8: Idempotency-Key repetida não duplica o broadcast.
func TestNoticeIdempotencyKey(t *testing.T) {
	env := setupAdminTest(t)
	ctx := context.Background()
	body := `{"message":"aviso","target":"single","targetId":3003}`
	headers := map[string]string{"Idempotency-Key": "clique-duplo-1"}

	if w := env.do(http.MethodPost, "/api/admin/notice", testAdminID, body, headers); w.Code != http.StatusOK {
		t.Fatalf("primeiro notice: status = %d (%s)", w.Code, w.Body.String())
	}
	w := env.do(http.MethodPost, "/api/admin/notice", testAdminID, body, headers)
	if w.Code != http.StatusOK {
		t.Fatalf("notice repetido: status = %d (%s)", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"duplicate":true`) {
		t.Fatalf("resposta deveria marcar duplicate: %s", w.Body.String())
	}
	if n, _ := env.redis.LLen(ctx, container.BroadcastQueueKey).Result(); n != 1 {
		t.Fatalf("fila = %d, esperado 1 (sem duplicar)", n)
	}

	// Chave diferente enfileira de novo.
	headers["Idempotency-Key"] = "outro-clique"
	if w := env.do(http.MethodPost, "/api/admin/notice", testAdminID, body, headers); w.Code != http.StatusOK {
		t.Fatalf("notice chave nova: status = %d", w.Code)
	}
	if n, _ := env.redis.LLen(ctx, container.BroadcastQueueKey).Result(); n != 2 {
		t.Fatalf("fila = %d, esperado 2", n)
	}
}
