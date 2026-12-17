package auth

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/leirbagxis/FreddyBot/internal/core/services"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func TestAuthorizeChannel_AdminOwner(t *testing.T) {
	gin.SetMode(gin.TestMode)

	tests := []struct {
		name           string
		role           Role
		userID         int64
		channelIDParam string
		expectedStatus int
		expectChanID   bool
	}{
		{
			name:           "Admin should get channelID in context",
			role:           RoleAdmin,
			userID:         1,
			channelIDParam: "123",
			expectedStatus: http.StatusOK,
			expectChanID:   true,
		},
		{
			name:           "Owner should get channelID in context",
			role:           RoleOwner,
			userID:         2,
			channelIDParam: "456",
			expectedStatus: http.StatusOK,
			expectChanID:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)

			c.Request, _ = http.NewRequest(http.MethodGet, "/test/"+tt.channelIDParam, nil)
			c.Params = []gin.Param{{Key: "channelId", Value: tt.channelIDParam}}
			c.Set("role", tt.role)
			c.Set("userID", tt.userID)

			// Mock container - for Admin/Owner it doesn't reach Repo anymore before c.Set
			v := Deps{}

			handler := AuthorizeChannel(v)
			handler(c)

			val, exists := c.Get("channelID")
			if tt.expectChanID {
				if !exists {
					t.Errorf("expected channelID in context, but not found")
				} else {
					expectedID, _ := strconv.ParseInt(tt.channelIDParam, 10, 64)
					if val.(int64) != expectedID {
						t.Errorf("expected channelID %d, got %v", expectedID, val)
					}
				}
			}
		})
	}
}

// Tier A12: admin em canal alheio lê/edita (suporte), mas não
// desconecta; dono do canal e owner desconectam.
func TestAuthorizeChannel_DestructiveTier(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dsn := fmt.Sprintf("file:auth-tier-%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&models.User{}, &models.Channel{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&models.Channel{ID: -1001, Title: "Canal", OwnerID: 42}).Error; err != nil {
		t.Fatal(err)
	}
	v := Deps{ChannelService: services.NewChannelService(
		repositories.NewChannelRepository(db), repositories.NewUserRepository(db), nil, nil, nil)}

	cases := []struct {
		name   string
		role   Role
		userID int64
		method string
		path   string
		want   int
	}{
		{"admin suporte GET alheio", RoleAdmin, 7, http.MethodGet, "/api/channel/-1001", http.StatusOK},
		{"admin suporte PUT alheio", RoleAdmin, 7, http.MethodPut, "/api/channel/-1001/caption", http.StatusOK},
		{"admin DELETE sub-recurso", RoleAdmin, 7, http.MethodDelete, "/api/channel/-1001/buttons/1", http.StatusOK},
		{"admin desconectar alheio", RoleAdmin, 7, http.MethodDelete, "/api/channel/-1001", http.StatusForbidden},
		{"dono desconecta o seu", RoleUser, 42, http.MethodDelete, "/api/channel/-1001", http.StatusOK},
		{"owner desconecta alheio", RoleOwner, 1, http.MethodDelete, "/api/channel/-1001", http.StatusOK},
		{"comum GET alheio", RoleUser, 7, http.MethodGet, "/api/channel/-1001", http.StatusNotFound}, // sem oráculo: igual a inexistente
	}
	for _, tc := range cases {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(tc.method, tc.path, nil)
		c.Params = []gin.Param{{Key: "channelId", Value: "-1001"}}
		c.Set("role", tc.role)
		c.Set("userID", tc.userID)
		AuthorizeChannel(v)(c)
		got := w.Code
		if got == 0 {
			got = http.StatusOK // c.Next() sem handler final
		}
		if got != tc.want {
			t.Errorf("%s: status=%d, quer %d", tc.name, got, tc.want)
		}
	}
}
