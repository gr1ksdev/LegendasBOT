package api

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/leirbagxis/FreddyBot/internal/api/dto"
	"github.com/leirbagxis/FreddyBot/internal/api/middleware"
	"github.com/leirbagxis/FreddyBot/internal/api/routes"
	"github.com/leirbagxis/FreddyBot/internal/container"
	"github.com/leirbagxis/FreddyBot/internal/utils"
	"github.com/leirbagxis/FreddyBot/pkg/config"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
)

func StartApi(ctx context.Context, app *container.AppContainer, webhookHandler http.Handler) error {
	if config.AppEnv == "prod" {
		gin.SetMode(gin.ReleaseMode)
	} else {
		gin.SetMode(gin.DebugMode)
	}
	// gin.New (não Default): o Logger do Default duplicava o access log
	// do middleware Metrics (que já loga com request ID) e o Recovery
	// já é registrado em routes.RegisterRoutes.
	router := gin.New()
	router.Use(middleware.SecurityHeaders())

	// Só confia em X-Forwarded-For vindo dos proxies configurados
	// (auditoria S2): sem isso, qualquer cliente forja o header e
	// anula o rate limit por IP. TRUSTED_PROXIES ajusta a lista.
	if err := router.SetTrustedProxies(config.TrustedProxies); err != nil {
		logger.ErrorCtx(ctx, "API", "TRUSTED_PROXIES inválido (%v): %v — X-Forwarded-For não será confiado", config.TrustedProxies, err)
		_ = router.SetTrustedProxies(nil)
	}

	router.Use(cors.New(cors.Config{
		AllowOrigins:     config.CORSAllowOrigins,
		AllowMethods:     []string{"GET", "POST", "PUT", "DELETE", "PATCH", "OPTIONS"},
		AllowHeaders:     []string{"Content-Type", "Authorization", "x-telegram-init-data", "X-Request-ID", "Idempotency-Key", "X-CSRF-Token"},
		ExposeHeaders:    []string{"Content-Length", "X-Request-ID"},
		AllowCredentials: true,
		MaxAge:           12 * time.Hour,
	}))

	routes.RegisterRoutes(router, app)
	registerObservabilityRoutes(router, app)

	// Rota de Webhook real (usa handler do bot)
	if config.Mode == config.ModeWebhook && webhookHandler != nil {
		logger.APICtx(ctx, "🔗 Registrando endpoint do webhook")
		router.POST("/webhook", gin.WrapH(webhookHandler))
	}

	// 1. Arquivos estáticos PRECISAM vir antes das rotas dinâmicas
	router.Static("/assets", "./dashboard/dist/assets")
	router.Static("/dashboard/assets", "./dashboard/dist/assets")
	router.StaticFile("/dashboard/favicon.svg", "./dashboard/dist/favicon.svg")
	router.StaticFile("/dashboard/icons.svg", "./dashboard/dist/icons.svg")
	router.StaticFile("/favicon.svg", "./dashboard/dist/favicon.svg")
	router.StaticFile("/icons.svg", "./dashboard/dist/icons.svg")

	// 2. Handler para o Dashboard
	dashboardHandler := func(c *gin.Context) {
		// Proteção contra caminhos curtos para evitar panic no slice
		path := c.Request.URL.Path

		// Se for um asset que não foi encontrado pelo Static handler, retornamos 404 real
		// em vez de servir o index.html (evita loops e erros de parsing no navegador)
		if (len(path) >= 8 && path[:8] == "/assets/") ||
			(len(path) >= 18 && path[:18] == "/dashboard/assets/") {
			c.AbortWithStatus(http.StatusNotFound)
			return
		}
		c.File("./dashboard/dist/index.html")
	}

	// 3. Rotas de Dashboard (mais específicas)
	router.GET("/dashboard/:channelID", dashboardHandler)
	router.GET("/dashboard/:channelID/captions", dashboardHandler)
	router.GET("/dashboard/:channelID/buttons", dashboardHandler)
	router.GET("/dashboard/:channelID/admin", dashboardHandler)
	router.GET("/admin/dash", dashboardHandler)
	router.GET("/me/channels", dashboardHandler)

	// Fallback para qualquer rota de dashboard não mapeada
	router.NoRoute(func(c *gin.Context) {
		path := c.Request.URL.Path
		logger.APICtx(c.Request.Context(), "⚠️ Rota não encontrada: %s", path)

		// Se começar com /api ou /webhook e não foi encontrada, é 404 real
		if (len(path) >= 4 && path[:4] == "/api") || (len(path) >= 8 && path[:8] == "/webhook") {
			c.JSON(404, dto.EndpointNotFoundDTO{Code: "ENDPOINT_NOT_FOUND", Message: "Endpoint de API não encontrado"})
			return
		}

		// Para todo o resto, servimos o Dashboard (React handles the routes)
		dashboardHandler(c)
	})

	port := utils.NormalizePort(config.AppPort)

	srv := &http.Server{
		Addr:    port,
		Handler: router,
		// ReadHeaderTimeout fecha slowloris de header; WriteTimeout
		// precisa caber o download+entrega de mídia de até 20 MiB do
		// media-proxy (15s cortava em rede lenta).
		ReadHeaderTimeout: 10 * time.Second,
		// Read/Write precisam caber upload de mídia de 50 MB em
		// rede móvel lenta (broadcast/publicação) + staging no
		// Telegram antes da resposta; 30s cortava upload lento.
		// Slowloris de header continua fechado pelo
		// ReadHeaderTimeout e o corpo tem teto (BodyLimit).
		ReadTimeout:  180 * time.Second,
		WriteTimeout: 180 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	serverErrors := make(chan error, 1)
	go func() {
		logger.APICtx(ctx, "🌐 API REST rodando em http://localhost%s", port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			serverErrors <- err
		}
	}()

	select {
	case err := <-serverErrors:
		return err
	case <-ctx.Done():
	}
	logger.APICtx(ctx, "🔻 Encerrando API...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	return srv.Shutdown(shutdownCtx)
}
