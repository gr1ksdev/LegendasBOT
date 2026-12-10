// Package httpapi expõe a API REST do dashboard e o serve do frontend.
package httpapi

import (
	_ "embed"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"gopkg.in/yaml.v3"

	"github.com/leirbagxis/FreddyBot/v3/internal/domains/admin"
	"github.com/leirbagxis/FreddyBot/v3/internal/platform/config"
	"github.com/leirbagxis/FreddyBot/v3/internal/platform/health"
	"github.com/leirbagxis/FreddyBot/v3/internal/transport/httpapi/auth"
)

//go:embed openapi.yaml
var openapiYAML []byte

// Deps agrupa as dependências do router.
type Deps struct {
	Config config.Config
	Logger *zap.Logger
	Issuer *auth.Issuer
	Ready  []health.Check
	Admin  *admin.Service

	AccountStore AccountStore
	MTProtoAuth  MTProtoAuth
	Users        UserRoleProvider
	Channels     ChannelManager
	Broadcast    BroadcastManager
}

// NewRouter monta o engine do Gin com as rotas base.
func NewRouter(d Deps) *gin.Engine {
	if d.Config.AppEnv == config.EnvProd {
		gin.SetMode(gin.ReleaseMode)
	}

	r := gin.New()
	r.Use(gin.Recovery(), requestLogger(d.Logger))

	r.GET("/healthz", gin.WrapF(health.Live))
	r.GET("/readyz", gin.WrapF(health.Ready(d.Ready...)))

	api := r.Group("/api")
	api.GET("/openapi.yaml", func(c *gin.Context) {
		c.Data(http.StatusOK, "application/yaml", openapiYAML)
	})
	api.GET("/openapi.json", func(c *gin.Context) {
		var doc any
		if err := yaml.Unmarshal(openapiYAML, &doc); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "spec inválida"})
			return
		}
		c.JSON(http.StatusOK, doc)
	})
	api.GET("/auth/config", authConfigHandler(d))
	api.POST("/login", loginHandler(d))
	api.POST("/dev/login", devLoginHandler(d))

	protected := api.Group("", d.Issuer.Middleware())
	protected.GET("/me", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"userId": c.GetInt64(auth.ContextUserID),
			"role":   c.GetString(auth.ContextRole),
		})
	})

	if d.Channels != nil {
		protected.GET("/me/channels", myChannels(d))
		ch := protected.Group("/channel/:channelId")
		ch.GET("", getChannel(d))
		ch.PUT("/caption", updateChannelCaption(d))
		ch.POST("/buttons", createChannelButton(d))
		ch.PUT("/buttons/layout", updateButtonsLayout(d))
		ch.PUT("/buttons/:buttonId", updateChannelButton(d))
		ch.DELETE("/buttons/:buttonId", deleteChannelButton(d))
		ch.PUT("/message-permissions", updateMessagePermissions(d))
		ch.PUT("/button-permissions", updateButtonPermissions(d))
	}

	if d.AccountStore != nil && d.MTProtoAuth != nil {
		acc := protected.Group("/account")
		acc.GET("", accountInfo(d))
		acc.GET("/status", accountStatus(d))
		acc.POST("/connect", accountConnect(d))
		acc.POST("/verify", accountVerify(d))
		acc.POST("/password", accountPassword(d))
		acc.DELETE("", accountDisconnect(d))
	}

	if d.Admin != nil {
		adm := protected.Group("/admin", requireAdmin(d.Admin))
		adm.GET("/overview", adminOverview(d))
		adm.GET("/users", adminUsers(d))
		adm.GET("/channels", adminChannels(d))
		adm.GET("/settings", adminSettings(d))
		adm.PUT("/settings/:key", adminUpdateSetting(d))
		adm.DELETE("/settings/:key", adminDeleteSetting(d))

		if d.Broadcast != nil {
			adm.POST("/broadcast", createBroadcast(d))
			adm.POST("/broadcast/preview-count", previewBroadcastCount(d))
			adm.GET("/broadcasts", listBroadcasts(d))
			adm.GET("/broadcasts/:id", getBroadcast(d))
			adm.POST("/broadcasts/:id/cancel", cancelBroadcast(d))
			adm.POST("/broadcasts/:id/retry", retryBroadcast(d))
		}
	}

	serveDashboard(r, d.Config.DashboardDir)

	return r
}

// serveDashboard serve o build do React (SPA) quando presente. A API fica na
// mesma origem do dashboard.
func serveDashboard(r *gin.Engine, dir string) {
	if dir == "" {
		return
	}
	index := filepath.Join(dir, "index.html")
	if _, err := os.Stat(index); err != nil {
		return
	}

	r.Static("/assets", filepath.Join(dir, "assets"))
	r.NoRoute(func(c *gin.Context) {
		if strings.HasPrefix(c.Request.URL.Path, "/api") || strings.HasPrefix(c.Request.URL.Path, "/webhook") {
			c.JSON(http.StatusNotFound, gin.H{"error": "endpoint não encontrado"})
			return
		}
		c.File(index)
	})
}

func requestLogger(log *zap.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		log.Info("http",
			zap.String("method", c.Request.Method),
			zap.String("path", c.FullPath()),
			zap.Int("status", c.Writer.Status()),
			zap.Duration("duration", time.Since(start)),
		)
	}
}

func zapString(key, value string) zap.Field { return zap.String(key, value) }
