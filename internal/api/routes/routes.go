package routes

import (
	"time"

	"github.com/gin-gonic/gin"
	"github.com/leirbagxis/FreddyBot/internal/api/auth"
	"github.com/leirbagxis/FreddyBot/internal/api/controllers"
	admincontroller "github.com/leirbagxis/FreddyBot/internal/api/controllers/adminController"
	"github.com/leirbagxis/FreddyBot/internal/api/middleware"
	"github.com/leirbagxis/FreddyBot/internal/api/routedef"
	"github.com/leirbagxis/FreddyBot/internal/container"
	"github.com/leirbagxis/FreddyBot/pkg/config"
)

// RegisterRoutes monta os middlewares globais e registra as rotas
// declaradas pelos pacotes de controllers (internal/api/routedef).
//
// A ordem da lista é a ordem histórica de registro e importa: o Gin
// aplica Use() só às rotas registradas depois dele, então o JWT é
// aplicado na primeira rota protegida, o AuthorizeChannel na primeira
// de canal e o RequireRole na primeira admin — reproduzindo os grupos
// que o registro manual criava. Rota nova não entra aqui: entra no
// Routes() do pacote do controller, no bloco do escopo dela.
func RegisterRoutes(r *gin.Engine, c *container.AppContainer) {
	r.Use(middleware.RequestID())
	r.Use(gin.Recovery())
	r.Use(middleware.Metrics())
	r.Use(middleware.ErrorHandler())

	api := r.Group("/api")
	api.Use(middleware.CSRF(config.CORSAllowOrigins))
	api.Use(middleware.BodyLimit(middleware.MaxAPIRequestBodyBytes))
	api.Use(middleware.RateLimit(120, time.Minute))

	tokens := auth.NewTokenService(config.SecretKey, config.JWTIssuer)

	declared := controllers.Routes(c, tokens)
	declared = append(declared, admincontroller.Routes(c)...)

	var channelRoutes, adminRoutes *gin.RouterGroup
	authApplied := false

	for _, route := range declared {
		switch route.Scope {
		case routedef.ScopeRoot:
			r.Handle(route.Method, route.Path, route.Handlers...)
		case routedef.ScopePublic:
			api.Handle(route.Method, route.Path, route.Handlers...)
		case routedef.ScopeProtected:
			if !authApplied {
				api.Use(auth.AuthMiddlewareJWT(auth.NewDeps(c), tokens))
				authApplied = true
			}
			api.Handle(route.Method, route.Path, route.Handlers...)
		case routedef.ScopeChannel:
			if channelRoutes == nil {
				channelRoutes = api.Group("/channel/:channelId")
				channelRoutes.Use(auth.AuthorizeChannel(auth.NewDeps(c)))
			}
			channelRoutes.Handle(route.Method, route.Path, route.Handlers...)
		case routedef.ScopeAdmin:
			if adminRoutes == nil {
				adminRoutes = api.Group("/admin")
				adminRoutes.Use(auth.RequireRole(auth.RoleAdmin, auth.RoleOwner))
			}
			adminRoutes.Handle(route.Method, route.Path, route.Handlers...)
		default:
			panic("escopo de rota desconhecido")
		}
	}
}
