package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/leirbagxis/FreddyBot/internal/core/services"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
	"gorm.io/gorm"
)

func revocationRouter(t *testing.T) (*gin.Engine, *TokenService, *services.UserService) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open("file:auth-"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := db.AutoMigrate(&models.User{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := db.Create(&models.User{UserId: 42, FirstName: "Ana", TokenVersion: 3}).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	userService := services.NewUserService(repositories.NewUserRepository(db))
	tokens := NewTokenService("test-secret-with-at-least-32-characters", "test")
	r := gin.New()
	r.Use(AuthMiddlewareJWT(Deps{UserService: userService}, tokens))
	r.GET("/api/ping", func(c *gin.Context) { c.Status(http.StatusOK) })
	return r, tokens, userService
}

func TestAuthBearerWinsOverStaleCookie(t *testing.T) {
	r, tokens, _ := revocationRouter(t)
	valid, err := tokens.GenerateToken(42, RoleUser, 3, time.Hour)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/ping", nil)
	req.Header.Set("Authorization", "Bearer "+valid)
	req.AddCookie(&http.Cookie{Name: "token", Value: "lixo.expirado.invalido"})
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Bearer válido com cookie velho: esperado 200, got %d", rec.Code)
	}
}

func TestAuthRejectsRevokedTokenVersion(t *testing.T) {
	r, tokens, userService := revocationRouter(t)
	old, err := tokens.GenerateToken(42, RoleUser, 3, time.Hour)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	// Logout/toggle incrementa a versão: token antigo morre.
	if err := userService.RevokeSessions(t.Context(), 42); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/ping", nil)
	req.Header.Set("Authorization", "Bearer "+old)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("token revogado: esperado 401, got %d", rec.Code)
	}

	// Token com a versão nova passa.
	fresh, err := tokens.GenerateToken(42, RoleUser, 4, time.Hour)
	if err != nil {
		t.Fatalf("generate fresh: %v", err)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/ping", nil)
	req.Header.Set("Authorization", "Bearer "+fresh)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("token novo: esperado 200, got %d", rec.Code)
	}
}
