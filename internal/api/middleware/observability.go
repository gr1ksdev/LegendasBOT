package middleware

import (
	"regexp"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/leirbagxis/FreddyBot/internal/metrics"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
)

// RequestIDHeader é o header de correlação da API.
const RequestIDHeader = "X-Request-ID"

// IDs aceitos do cliente: curtos e sem caracteres que quebrem log/header.
var validRequestID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)

// RequestID gera ou propaga o X-Request-ID: aceita o do cliente quando
// válido, senão gera um UUID. Devolve no header da resposta, guarda no
// gin.Context ("requestID") e no ctx da request (logger.*Ctx).
func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.GetHeader(RequestIDHeader)
		if !validRequestID.MatchString(id) {
			id = uuid.NewString()
		}
		c.Set("requestID", id)
		c.Header(RequestIDHeader, id)
		c.Request = c.Request.WithContext(logger.WithRequestID(c.Request.Context(), id))
		c.Next()
	}
}

// NormalizeMethod fecha a label method numa lista conhecida: método é
// controlado pelo cliente e método arbitrário viraria série nova no
// Prometheus (cardinalidade ilimitada). Desconhecido vira "OTHER".
func NormalizeMethod(method string) string {
	switch method {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
		return method
	default:
		return "OTHER"
	}
}

// Metrics registra contador e duração HTTP por método+rota+status
// (rota = template do Gin, baixa cardinalidade) e loga o acesso com o
// request ID. O registro é em defer para contar também panics
// recuperados pelo middleware de Recovery.
func Metrics() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		defer func() {
			route := c.FullPath()
			if route == "" {
				route = "unmatched"
			}
			status := c.Writer.Status()
			labels := metrics.Labels{
				"method": NormalizeMethod(c.Request.Method),
				"route":  route,
				"status": strconv.Itoa(status),
			}
			metrics.Inc("http_requests_total", "Total de requests HTTP por metodo, rota e status.", labels)
			metrics.Observe("http_request_duration_seconds", "Duracao das requests HTTP em segundos.",
				time.Since(start).Seconds(), metrics.Labels{"method": NormalizeMethod(c.Request.Method), "route": route})
			logger.APICtx(c.Request.Context(), "%s %s -> %d em %s",
				c.Request.Method, c.Request.URL.Path, status, time.Since(start).Round(time.Millisecond))
		}()
		c.Next()
	}
}
