// Package httpapi expõe a API REST do dashboard e o serve do frontend.
package httpapi

import (
	_ "embed"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"gopkg.in/yaml.v3"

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
	api.POST("/login", loginHandler(d))

	protected := api.Group("", d.Issuer.Middleware())
	protected.GET("/me", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"userId": c.GetInt64(auth.ContextUserID),
			"role":   c.GetString(auth.ContextRole),
		})
	})

	return r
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
