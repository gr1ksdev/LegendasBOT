package api

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/leirbagxis/FreddyBot/internal/api/auth"
	"github.com/leirbagxis/FreddyBot/internal/api/controllers"
	admincontroller "github.com/leirbagxis/FreddyBot/internal/api/controllers/adminController"
	"github.com/leirbagxis/FreddyBot/internal/api/handlers"
	"github.com/leirbagxis/FreddyBot/internal/api/middleware"
	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/core/services"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
	"github.com/leirbagxis/FreddyBot/pkg/config"
	"gopkg.in/yaml.v3"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// TestOpenAPISchemaResponses estende o teste de contrato (Frente C, C4):
// além de rotas x spec, valida as respostas JSON reais de endpoints
// representativos contra os schemas do openapi.yaml — tipo, required,
// enum, oneOf/null e, principalmente, propriedade desconhecida (campo
// novo na resposta sem atualizar o spec = falha). Controllers e services
// são os reais, sobre SQLite em memória + miniredis; só auth/rate-limit
// ficam de fora (contexto injetado), pois o contrato de rotas já é
// coberto por TestOpenAPIContract. Fora daqui: endpoints que dependem do
// Telegram (login, audit/checkbot, media-proxy, photo/emoji binários).
func TestOpenAPISchemaResponses(t *testing.T) {
	gin.SetMode(gin.TestMode)
	// O ator do teste (42) é o owner: config/toggles/logs são
	// owner-only desde a auditoria S1.
	oldOwner := config.OwnerID
	config.OwnerID = 42
	t.Cleanup(func() { config.OwnerID = oldOwner })
	spec := loadSpec(t)
	router, cleanup := schemaTestRouter(t)
	defer cleanup()

	cases := []struct {
		name       string
		method     string
		path       string // caminho real da requisição
		specPath   string // caminho no openapi.yaml
		body       string
		wantStatus int
	}{
		{"healthz", "GET", "/healthz", "/healthz", "", 200},
		{"readyz", "GET", "/readyz", "/readyz", "", 200},
		{"ping", "GET", "/api/ping", "/api/ping", "", 200},
		{"me channels", "GET", "/api/me/channels", "/api/me/channels", "", 200},
		{"user info", "GET", "/api/user/info/@ana.silva", "/api/user/info/{userParams}", "", 200},
		{"user info 404", "GET", "/api/user/info/99999", "/api/user/info/{userParams}", "", 404},
		{"emoji history", "GET", "/api/emoji/history", "/api/emoji/history", "", 200},
		{"channel by id", "GET", "/api/channel/-100123", "/api/channel/{channelId}", "", 200},
		{"separator", "GET", "/api/channel/-100123/separator", "/api/channel/{channelId}/separator", "", 200},
		{"separator ausente", "GET", "/api/channel/-100124/separator", "/api/channel/{channelId}/separator", "", 200},
		{"put caption", "PUT", "/api/channel/-100123/caption", "/api/channel/{channelId}/caption", `{"caption":"nova"}`, 200},
		{"put caption id inválido", "PUT", "/api/channel/abc/caption", "/api/channel/{channelId}/caption", `{"caption":"nova"}`, 400},
		{"put dynamic-links", "PUT", "/api/channel/-100123/dynamic-links", "/api/channel/{channelId}/dynamic-links", `{"dynamicLinks":true,"dlBotButtons":true,"dlBotCaptions":false,"dlBotReactions":true}`, 200},
		{"put caption permissions", "PUT", "/api/channel/-100123/caption/permissions", "/api/channel/{channelId}/caption/permissions", `{"linkPreview":true,"message":true,"audio":true,"video":true,"photo":true,"document":true,"sticker":true,"gif":true,"reactions":true}`, 200},
		{"post button", "POST", "/api/channel/-100123/buttons", "/api/channel/{channelId}/buttons", `{"nameButton":"Novo","buttonUrl":"https://example.com"}`, 200},
		{"post custom caption", "POST", "/api/channel/-100123/custom-captions", "/api/channel/{channelId}/custom-captions", `{"code":"#novo","caption":"cap","linkPreview":true}`, 201},
		{"caption templates list", "GET", "/api/channel/-100123/caption-templates", "/api/channel/{channelId}/caption-templates", "", 200},
		{"caption templates save", "POST", "/api/channel/-100123/caption-templates", "/api/channel/{channelId}/caption-templates", `{"name":"snap"}`, 201},
		{"caption templates get", "GET", "/api/channel/-100123/caption-templates/upt1", "/api/channel/{channelId}/caption-templates/{templateId}", "", 200},
		{"me templates list", "GET", "/api/me/templates", "/api/me/templates", "", 200},
		{"me templates create", "POST", "/api/me/templates", "/api/me/templates", `{"code":"#novo","caption":"oi","reactions":"🔥"}`, 201},
		{"me templates button", "POST", "/api/me/templates/uct1/buttons", "/api/me/templates/{id}/buttons", `{"nameButton":"B","buttonUrl":"https://example.com"}`, 201},
		{"me post-templates list", "GET", "/api/me/post-templates", "/api/me/post-templates", "", 200},
		{"me post-templates load", "POST", "/api/me/post-templates/upt2/load", "/api/me/post-templates/{id}/load", "", 200},
		{"schedule list", "GET", "/api/schedule", "/api/schedule", "", 200},
		{"schedule get", "GET", "/api/schedule/sch1", "/api/schedule/{id}", "", 200},
		{"admin overview", "GET", "/api/admin/overview", "/api/admin/overview", "", 200},
		{"admin users", "GET", "/api/admin/users", "/api/admin/users", "", 200},
		{"admin channels", "GET", "/api/admin/channels", "/api/admin/channels", "", 200},
		{"admin config get", "GET", "/api/admin/config", "/api/admin/config", "", 200},
		{"admin config put", "PUT", "/api/admin/config", "/api/admin/config", `{"maintence":true,"forceJoin":false,"globalDefaultCaption":"g","globalNewPackCaption":"p","fixedPostBuilderEnabled":false,"fixedPostBuilderKey":"legendasbot","fixedPostBuilderPayload":"","logRetentionDays":30,"logsEnabled":true}`, 200},
		{"admin logs", "GET", "/api/admin/logs", "/api/admin/logs", "", 200},
		{"admin toggle admin", "POST", "/api/admin/users/43/admin", "/api/admin/users/{userId}/admin", "", 200},
		{"admin toggle blacklist", "POST", "/api/admin/users/43/blacklist", "/api/admin/users/{userId}/blacklist", "", 200},
		{"admin bulk-delete 207", "POST", "/api/admin/audit/bulk-delete", "/api/admin/audit/bulk-delete", `{"userId":42,"channelIds":[-100124,-999]}`, 207},
		{"admin logs delete", "DELETE", "/api/admin/logs", "/api/admin/logs", "", 200},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			if tc.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status %d, esperado %d; corpo: %s", rec.Code, tc.wantStatus, rec.Body.String())
			}
			schema := responseSchema(t, spec, tc.specPath, tc.method, tc.wantStatus)
			var value any
			if err := json.Unmarshal(rec.Body.Bytes(), &value); err != nil {
				t.Fatalf("resposta não é JSON: %v (%s)", err, rec.Body.String())
			}
			if errs := validateSchema(spec, schema, value, "$"); len(errs) > 0 {
				t.Fatalf("resposta fora do schema %s %s %d:\n%s\ncorpo: %s",
					tc.method, tc.specPath, tc.wantStatus, strings.Join(errs, "\n"), rec.Body.String())
			}
		})
	}

	// Lista vazia de canais: data null (slice nil no controller), como o
	// spec documenta — validado trocando o usuário do contexto.
	t.Run("me channels vazio data null", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/api/me/channels", nil)
		req.Header.Set("X-Test-User", "43")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("status %d; corpo: %s", rec.Code, rec.Body.String())
		}
		schema := responseSchema(t, spec, "/api/me/channels", "GET", 200)
		var value any
		if err := json.Unmarshal(rec.Body.Bytes(), &value); err != nil {
			t.Fatal(err)
		}
		if errs := validateSchema(spec, schema, value, "$"); len(errs) > 0 {
			t.Fatalf("fora do schema: %s; corpo: %s", strings.Join(errs, "\n"), rec.Body.String())
		}
	})
}

// schemaTestRouter monta controllers reais com services reais sobre
// SQLite em memória + miniredis, com dados semeados. O contexto de auth
// (userID/role/channelID) é injetado por middleware de teste.
func schemaTestRouter(t *testing.T) (*gin.Engine, func()) {
	t.Helper()

	mr, err := miniredis.Run()
	if err != nil {
		t.Fatalf("miniredis: %v", err)
	}
	previousRedis := config.RedisAddr
	config.RedisAddr = "redis://" + mr.Addr()
	cleanup := func() {
		_ = cache.CloseRedis()
		config.RedisAddr = previousRedis
		mr.Close()
	}

	db, err := gorm.Open(sqlite.Open("file:openapi-schema?mode=memory&cache=shared"),
		&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&models.User{}, &models.ServerConfig{}, &models.Channel{},
		&models.ChannelEvent{}, &models.DefaultCaption{},
		&models.MessagePermission{}, &models.ButtonsPermission{},
		&models.Button{}, &models.Separator{}, &models.CustomCaption{},
		&models.CustomCaptionButton{}, &models.ScheduledPost{},
		&models.UserPostTemplate{}, &models.UserCaptionTemplate{},
		&models.UserCaptionTemplateButton{}, &models.CustomEmoji{},
		&models.UserEmojiAccess{},
	); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	seedSchemaData(t, db)

	cacheService := cache.NewService()
	userRepo := repositories.NewUserRepository(db)
	channelRepo := repositories.NewChannelRepository(db)
	buttonRepo := repositories.NewButtonRepository(db)
	separatorRepo := repositories.NewSeparatorRepository(db)
	customCaptionRepo := repositories.NewCustomCaptionRepository(db)
	permissionsRepo := repositories.NewPermissionsRepository(db)
	serverRepo := repositories.NewServerConfigRepository(db)
	channelEventRepo := repositories.NewChannelEventRepository(db)
	emojiRepo := repositories.NewEmojiRepository(db)
	scheduledPostRepo := repositories.NewScheduledPostRepository(db)
	postTemplateRepo := repositories.NewUserPostTemplateRepository(db)
	userCaptionTemplateRepo := repositories.NewUserCaptionTemplateRepository(db)

	serverService := services.NewServerService(serverRepo)
	deps := controllers.Deps{
		DB:                         db,
		UserService:                services.NewUserService(userRepo),
		ChannelService:             services.NewChannelService(channelRepo, userRepo, separatorRepo, cacheService, nil),
		ButtonService:              services.NewButtonService(buttonRepo, channelRepo, customCaptionRepo, cacheService),
		CaptionService:             services.NewCaptionService(channelRepo, buttonRepo, cacheService),
		PermissionsService:         services.NewPermissionsService(permissionsRepo, channelRepo, cacheService),
		CustomCaptionService:       services.NewCustomCaptionService(customCaptionRepo, channelRepo, cacheService),
		SeparatorService:           services.NewSeparatorService(separatorRepo),
		EmojiService:               services.NewEmojiService(emojiRepo, nil),
		SchedulerService:           services.NewSchedulerService(scheduledPostRepo, channelRepo, cacheService, nil, cache.NewRedisSchedulerQueue()),
		PostTemplateService:        services.NewUserPostTemplateService(postTemplateRepo),
		UserCaptionTemplateService: services.NewUserCaptionTemplateService(userCaptionTemplateRepo),
		CacheService:               cacheService,
	}
	adminDeps := admincontroller.Deps{
		UserService:         deps.UserService,
		ChannelService:      deps.ChannelService,
		ServerService:       serverService,
		ChannelEventService: services.NewChannelEventService(channelEventRepo, serverService.IsLogsEnabled),
		CacheService:        cacheService,
	}

	health := controllers.NewHealthController(deps)
	user := controllers.NewUserController(deps)
	channel := controllers.NewChannelController(deps)
	caption := controllers.NewCaptionController(deps)
	buttons := controllers.NewButtonsController(deps)
	permissions := controllers.NewPermissionController(deps)
	customCaption := controllers.NewCustomCaptionController(deps)
	emoji := controllers.NewEmojiController(deps)
	captionTemplate := controllers.NewCaptionTemplateController(deps)
	userCaptionTemplate := controllers.NewUserCaptionTemplateController(deps)
	postTemplate := controllers.NewPostTemplateController(deps)
	scheduler := controllers.NewSchedulerController(deps)
	adminUsers := admincontroller.NewUsersAdminController(adminDeps)
	adminConfig := admincontroller.NewConfigController(adminDeps)
	adminAudit := admincontroller.NewAuditController(adminDeps)
	adminLogs := admincontroller.NewChannelEventsController(adminDeps)

	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.Use(func(c *gin.Context) {
		userID := int64(42)
		if c.GetHeader("X-Test-User") == "43" {
			userID = 43
		}
		c.Set("userID", userID)
		c.Set("role", auth.RoleAdmin)
		if id := c.Param("channelId"); id != "" {
			var channelID int64
			fmt.Sscanf(id, "%d", &channelID)
			c.Set("channelID", channelID)
		}
		c.Next()
	})

	r.GET("/healthz", health.Healthz)
	r.GET("/readyz", health.Readyz)
	r.GET("/api/ping", handlers.PingHandler())
	r.GET("/api/me/channels", user.GetUserChannelsController)
	r.GET("/api/user/info/:userParams", user.GetUserInfo)
	r.GET("/api/emoji/history", emoji.ListEmojiHistory)
	r.GET("/api/channel/:channelId", channel.GetChannelByIDController)
	r.GET("/api/channel/:channelId/separator", channel.GetSeparatorByChannel)
	r.PUT("/api/channel/:channelId/caption", caption.UpdateDefaultCaptionController)
	r.PUT("/api/channel/:channelId/dynamic-links", permissions.UpdateDynamicLinksController)
	r.PUT("/api/channel/:channelId/caption/permissions", permissions.UpdateMessagePermissionController)
	r.POST("/api/channel/:channelId/buttons", buttons.CreateDefaultButtonController)
	r.POST("/api/channel/:channelId/custom-captions", customCaption.CreateCustomCaptionController)
	r.GET("/api/channel/:channelId/caption-templates", captionTemplate.List)
	r.POST("/api/channel/:channelId/caption-templates", captionTemplate.Save)
	r.GET("/api/channel/:channelId/caption-templates/:templateId", captionTemplate.Get)
	r.GET("/api/me/templates", userCaptionTemplate.List)
	r.POST("/api/me/templates", userCaptionTemplate.Create)
	r.POST("/api/me/templates/:id/buttons", userCaptionTemplate.CreateButton)
	r.GET("/api/me/post-templates", postTemplate.ListTemplates)
	r.POST("/api/me/post-templates/:id/load", postTemplate.LoadTemplate)
	r.GET("/api/schedule", scheduler.GetMySchedules)
	r.GET("/api/schedule/:id", scheduler.GetScheduleByID)
	r.GET("/api/admin/overview", adminUsers.GetAdminOverview)
	r.GET("/api/admin/users", adminUsers.GetAllUsersAdminController)
	r.GET("/api/admin/channels", channel.GetAllChannelsController)
	r.GET("/api/admin/config", adminConfig.GetConfig)
	r.PUT("/api/admin/config", adminConfig.UpdateConfig)
	r.GET("/api/admin/logs", adminLogs.List)
	r.DELETE("/api/admin/logs", adminLogs.DeleteAll)
	r.POST("/api/admin/users/:userId/admin", adminUsers.UpdateUserAdminController)
	r.POST("/api/admin/users/:userId/blacklist", adminUsers.UpdateUserBlacklistController)
	r.POST("/api/admin/audit/bulk-delete", adminAudit.BulkDeleteUserChannels)
	return r, cleanup
}

func seedSchemaData(t *testing.T, db *gorm.DB) {
	t.Helper()
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	truth := true
	records := []any{
		&models.User{UserId: 42, FirstName: "Ana", Username: "@ana.silva", IsAdmin: true, Features: "{}"},
		&models.User{UserId: 43, FirstName: "Beto", Username: "@beto", Features: "{}"},
		&models.ServerConfig{ID: 1, GlobalDefaultCaption: "g", GlobalNewPackCaption: "p",
			FixedPostBuilderKey: "legendasbot", LogRetentionDays: 30, LogsEnabled: true},
		&models.Channel{ID: -100123, Title: "Canal", OwnerID: 42, InviteURL: "https://t.me/+x",
			NewPackMessageButtons: &truth, NewPackStickerButtons: &truth,
			TokenVersion: 1, NativeReactionMode: "random"},
		&models.Channel{ID: -100124, Title: "Outro", OwnerID: 42, TokenVersion: 1, NativeReactionMode: "random"},
		&models.DefaultCaption{CaptionID: "cap1", Caption: "legenda", OwnerChannelID: -100123},
		&models.MessagePermission{MessagePermissionID: "mp1", LinkPreview: true, Message: true,
			Audio: true, Video: true, Photo: true, Document: true, Sticker: true, GIF: true,
			Reactions: true, OwnerCaptionID: "cap1"},
		&models.ButtonsPermission{ButtonsPermissionID: "bp1", Message: true, Audio: true,
			Video: true, Photo: true, Document: true, Sticker: true, GIF: true, OwnerCaptionID: "cap1"},
		&models.Button{ButtonID: "b1", NameButton: "Site", ButtonURL: "https://example.com", OwnerChannelID: -100123},
		&models.Separator{ID: "sep1", Type: "custom_emoji", EmojiText: "✨", EmojiID: "123",
			EmojiEntitiesJSON: "[]", OwnerChannelID: -100123},
		&models.CustomCaption{CaptionID: "cc1", Code: "#promo", Caption: "promo", LinkPreview: true, OwnerChannelID: -100123},
		&models.CustomCaptionButton{ButtonID: "cb1", NameButton: "Comprar", ButtonURL: "https://example.com", OwnerCaptionID: "cc1"},
		&models.ChannelEvent{ID: "ev1", ChannelID: -100123, ChannelTitle: "Canal", OwnerID: 42,
			ActorID: 42, Source: "channel_post", EventType: "caption_applied", Status: "success",
			MessageType: "photo", TelegramMessageID: 99, Metadata: "{}"},
		&models.ScheduledPost{ID: "sch1", OwnerID: 42, ChannelID: -100123, ChannelTitle: "Canal",
			PostData: "{}", ScheduleType: "daily", ScheduleTime: "10:00", NextRunAt: now.Add(time.Hour),
			Status: "pending"},
		&models.UserCaptionTemplate{ID: "uct1", UserID: 42, Code: "#oi", Caption: "oi", Reactions: "🔥"},
		&models.UserCaptionTemplateButton{ButtonID: "tb1", NameButton: "B", ButtonURL: "https://example.com", OwnerTemplateID: "uct1"},
		&models.UserPostTemplate{ID: "upt1", OwnerID: 42, Name: "snap", TemplateData: `{"defaultCaption":"x"}`},
		&models.UserPostTemplate{ID: "upt2", OwnerID: 42, Name: "rascunho",
			TemplateData: `{"media_type":"photo","media_file_id":"fid","menu_message_id":0,"prompt_message_id":0,"title":"t","body":"b","footer":"","reactions":"","buttons":[{"text":"B","url":"https://example.com"}],"step":""}`},
		&models.UserEmojiAccess{UserID: 42, EmojiID: "123"},
	}
	for _, record := range records {
		if err := db.Create(record).Error; err != nil {
			t.Fatalf("seed %T: %v", record, err)
		}
	}
}

// --- validador do subconjunto de JSON Schema usado no spec ---

type specDoc = map[string]any

func loadSpec(t *testing.T) specDoc {
	t.Helper()
	var spec specDoc
	if err := yaml.Unmarshal(openAPISpec, &spec); err != nil {
		t.Fatalf("openapi.yaml inválido: %v", err)
	}
	return spec
}

func responseSchema(t *testing.T, spec specDoc, path, method string, status int) map[string]any {
	t.Helper()
	paths, _ := spec["paths"].(map[string]any)
	pathItem, _ := paths[path].(map[string]any)
	op, _ := pathItem[strings.ToLower(method)].(map[string]any)
	if op == nil {
		t.Fatalf("operação não encontrada no spec: %s %s", method, path)
	}
	responses, _ := op["responses"].(map[string]any)
	resp, _ := responses[fmt.Sprint(status)].(map[string]any)
	if resp == nil {
		t.Fatalf("resposta %d não encontrada no spec para %s %s (chaves: %v)", status, method, path, responses)
	}
	if ref, ok := resp["$ref"].(string); ok {
		resp = resolveRef(t, spec, ref)
	}
	content, _ := resp["content"].(map[string]any)
	jsonContent, _ := content["application/json"].(map[string]any)
	schema, _ := jsonContent["schema"].(map[string]any)
	if schema == nil {
		t.Fatalf("sem schema JSON para %s %s %d", method, path, status)
	}
	return schema
}

func resolveRef(t *testing.T, spec specDoc, ref string) map[string]any {
	t.Helper()
	node := any(map[string]any(spec))
	for _, part := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
		m, _ := node.(map[string]any)
		node = m[part]
	}
	resolved, _ := node.(map[string]any)
	if resolved == nil {
		t.Fatalf("$ref não resolvido: %s", ref)
	}
	return resolved
}

// validateSchema devolve os erros de validação (vazio = válido). É
// estrito com propriedade desconhecida: campo na resposta fora do spec
// é drift de contrato.
func validateSchema(spec specDoc, schema map[string]any, value any, path string) []string {
	if ref, ok := schema["$ref"].(string); ok {
		node := any(map[string]any(spec))
		for _, part := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
			m, _ := node.(map[string]any)
			node = m[part]
		}
		resolved, _ := node.(map[string]any)
		if resolved == nil {
			return []string{fmt.Sprintf("%s: $ref não resolvido %s", path, ref)}
		}
		return validateSchema(spec, resolved, value, path)
	}

	if oneOf, ok := schema["oneOf"].([]any); ok {
		matches := 0
		for _, sub := range oneOf {
			if subSchema, ok := sub.(map[string]any); ok {
				if len(validateSchema(spec, subSchema, value, path)) == 0 {
					matches++
				}
			}
		}
		if matches != 1 {
			return []string{fmt.Sprintf("%s: esperava exatamente 1 match em oneOf, veio %d (valor %v)", path, matches, value)}
		}
		return nil
	}

	if enum, ok := schema["enum"].([]any); ok {
		for _, allowed := range enum {
			if fmt.Sprint(allowed) == fmt.Sprint(value) {
				return nil
			}
		}
		return []string{fmt.Sprintf("%s: %v fora do enum %v", path, value, enum)}
	}

	typeName, _ := schema["type"].(string)
	switch typeName {
	case "object":
		obj, ok := value.(map[string]any)
		if !ok {
			return []string{fmt.Sprintf("%s: esperava object, veio %T", path, value)}
		}
		var errs []string
		props, _ := schema["properties"].(map[string]any)
		if required, ok := schema["required"].([]any); ok {
			for _, field := range required {
				if _, present := obj[fmt.Sprint(field)]; !present {
					errs = append(errs, fmt.Sprintf("%s: campo obrigatório ausente %q", path, field))
				}
			}
		}
		allowExtra := schema["additionalProperties"] == true
		for key, fieldValue := range obj {
			propSchema, known := props[key].(map[string]any)
			if !known {
				if !allowExtra {
					errs = append(errs, fmt.Sprintf("%s: propriedade fora do spec %q", path, key))
				}
				continue
			}
			errs = append(errs, validateSchema(spec, propSchema, fieldValue, path+"."+key)...)
		}
		return errs
	case "array":
		arr, ok := value.([]any)
		if !ok {
			return []string{fmt.Sprintf("%s: esperava array, veio %T", path, value)}
		}
		var errs []string
		if items, ok := schema["items"].(map[string]any); ok {
			for i, item := range arr {
				errs = append(errs, validateSchema(spec, items, item, fmt.Sprintf("%s[%d]", path, i))...)
			}
		}
		return errs
	case "string":
		str, ok := value.(string)
		if !ok {
			return []string{fmt.Sprintf("%s: esperava string, veio %T", path, value)}
		}
		if schema["format"] == "date-time" {
			if _, err := time.Parse(time.RFC3339Nano, str); err != nil {
				return []string{fmt.Sprintf("%s: date-time inválido %q", path, str)}
			}
		}
		return nil
	case "integer":
		num, ok := value.(float64)
		if !ok || num != math.Trunc(num) {
			return []string{fmt.Sprintf("%s: esperava integer, veio %v", path, value)}
		}
		return nil
	case "number":
		if _, ok := value.(float64); !ok {
			return []string{fmt.Sprintf("%s: esperava number, veio %T", path, value)}
		}
		return nil
	case "boolean":
		if _, ok := value.(bool); !ok {
			return []string{fmt.Sprintf("%s: esperava boolean, veio %T", path, value)}
		}
		return nil
	case "null":
		if value != nil {
			return []string{fmt.Sprintf("%s: esperava null, veio %v", path, value)}
		}
		return nil
	case "":
		return nil
	default:
		return []string{fmt.Sprintf("%s: type não suportado no validador: %s", path, typeName)}
	}
}

// TestValidateSchemaRejectsDrift garante que o validador é estrito:
// campo novo fora do spec, required ausente e enum inválido falham.
func TestValidateSchemaRejectsDrift(t *testing.T) {
	spec := loadSpec(t)
	schema := responseSchema(t, spec, "/api/admin/config", "GET", 200)
	valid := map[string]any{
		"success": true,
		"data": map[string]any{
			"id": float64(1), "maintence": false, "forceJoin": false,
			"globalDefaultCaption": "", "globalNewPackCaption": "",
			"fixedPostBuilderEnabled": false, "fixedPostBuilderKey": "k",
			"fixedPostBuilderPayload": "", "logRetentionDays": float64(30),
			"logsEnabled": true, "created_at": "2026-12-14T10:00:00Z",
			"updated_at": "2026-12-14T10:00:00Z",
		},
	}
	if errs := validateSchema(spec, schema, valid, "$"); len(errs) > 0 {
		t.Fatalf("resposta válida rejeitada: %v", errs)
	}

	drift := map[string]any{"success": true, "data": map[string]any{"id": float64(1), "campoNovo": "x"}}
	if errs := validateSchema(spec, schema, drift, "$"); len(errs) == 0 {
		t.Fatal("drift (campo novo + required ausente) deveria falhar")
	}

	health := responseSchema(t, spec, "/healthz", "GET", 200)
	if errs := validateSchema(spec, health, map[string]any{"status": "degraded"}, "$"); len(errs) == 0 {
		t.Fatal("enum inválido deveria falhar")
	}
}
