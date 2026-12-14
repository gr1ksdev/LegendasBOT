package api

import (
	"context"
	_ "embed"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/leirbagxis/FreddyBot/internal/api/auth"
	"github.com/leirbagxis/FreddyBot/internal/container"
	"github.com/leirbagxis/FreddyBot/internal/metrics"
	"github.com/leirbagxis/FreddyBot/internal/telegram/events/channelPost"
	"github.com/leirbagxis/FreddyBot/pkg/config"
)

// openAPISpec é o contrato OpenAPI 3.1 da API (Camada 7), mantido em
// sincronia com as rotas por teste de contrato (openapi_contract_test.go).
//
//go:embed openapi.yaml
var openAPISpec []byte

// registerObservabilityRoutes registra GET /openapi.yaml (público, como
// healthz) e GET /metrics (protegido por JWT admin/owner: volume de uso
// não é público). Chamado por StartApi junto do RegisterRoutes.
func registerObservabilityRoutes(r *gin.Engine, c *container.AppContainer) {
	r.GET("/openapi.yaml", func(ctx *gin.Context) {
		ctx.Data(http.StatusOK, "application/yaml; charset=utf-8", openAPISpec)
	})

	tokens := auth.NewTokenService(config.SecretKey, config.JWTIssuer)
	r.GET("/metrics",
		auth.AuthMiddlewareJWT(auth.NewDeps(c), tokens),
		auth.RequireRole(auth.RoleAdmin, auth.RoleOwner),
		func(ctx *gin.Context) {
			// Profundidade das filas duráveis lida no scrape.
			depthCtx, cancel := context.WithTimeout(ctx.Request.Context(), 2*time.Second)
			if c.BroadcastQueue != nil {
				for queue, depth := range c.BroadcastQueue.Depths(depthCtx) {
					metrics.SetGauge("broadcast_queue_depth",
						"Profundidade das filas de broadcast (Redis e fallback).",
						float64(depth), metrics.Labels{"queue": queue})
				}
			}
			for queue, depth := range channelpost.QueueDepths(depthCtx) {
				metrics.SetGauge("channelpost_queue_depth",
					"Profundidade das filas do pipeline channelPost (Redis e fallback).",
					float64(depth), metrics.Labels{"queue": queue})
			}
			cancel()
			ctx.Data(http.StatusOK, "text/plain; version=0.0.4; charset=utf-8",
				[]byte(metrics.Default.Render()))
		})
}
