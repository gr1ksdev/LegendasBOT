package handlers

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/leirbagxis/FreddyBot/internal/api/dto"
)

const (
	clientErrorMaxBodyBytes = 16 << 10
	clientErrorMaxPerMinute = 20
	clientErrorMaxClients   = 2048
)

type clientErrorRateWindow struct {
	startedAt time.Time
	count     int
}

var clientErrorRateLimiter = struct {
	sync.Mutex
	clients map[string]clientErrorRateWindow
}{clients: make(map[string]clientErrorRateWindow)}

func allowClientError(clientIP string, now time.Time) bool {
	clientErrorRateLimiter.Lock()
	defer clientErrorRateLimiter.Unlock()
	for ip, entry := range clientErrorRateLimiter.clients {
		if now.Sub(entry.startedAt) >= time.Minute {
			delete(clientErrorRateLimiter.clients, ip)
		}
	}

	window := clientErrorRateLimiter.clients[clientIP]
	if window.startedAt.IsZero() && len(clientErrorRateLimiter.clients) >= clientErrorMaxClients {
		return false
	}
	if window.startedAt.IsZero() || now.Sub(window.startedAt) >= time.Minute {
		window = clientErrorRateWindow{startedAt: now}
	}
	if window.count >= clientErrorMaxPerMinute {
		clientErrorRateLimiter.clients[clientIP] = window
		return false
	}
	window.count++
	clientErrorRateLimiter.clients[clientIP] = window
	return true
}

func PingHandler() gin.HandlerFunc {
	return func(g *gin.Context) {
		g.JSON(http.StatusOK, dto.PingDTO{Ping: "pong"})
	}
}

// ClientErrorHandler logs JavaScript errors sent from the frontend.
// This is a best-effort, fire-and-forget endpoint - no auth required
// since it's meant to capture errors even before login completes.
func ClientErrorHandler() gin.HandlerFunc {
	return func(g *gin.Context) {
		if !allowClientError(g.ClientIP(), time.Now()) {
			g.Status(http.StatusTooManyRequests)
			return
		}

		g.Request.Body = http.MaxBytesReader(g.Writer, g.Request.Body, clientErrorMaxBodyBytes)
		body, err := io.ReadAll(g.Request.Body)
		if err != nil {
			g.Status(http.StatusRequestEntityTooLarge)
			return
		}

		// Sem payload cru no log (pode conter dado do usuário/token):
		// só campos conhecidos truncados ou hash+bytes.
		var report struct {
			Message string `json:"message"`
			Source  string `json:"source"`
			Line    int    `json:"line"`
		}
		if err := json.Unmarshal(body, &report); err == nil && report.Message != "" {
			log.Printf("[CLIENT-ERROR] ip=%s bytes=%d message=%q source=%q line=%d",
				g.ClientIP(), len(body), truncateLogField(report.Message, 300), truncateLogField(report.Source, 200), report.Line)
		} else {
			sum := sha256.Sum256(body)
			log.Printf("[CLIENT-ERROR] ip=%s bytes=%d sha256=%s", g.ClientIP(), len(body), hex.EncodeToString(sum[:8]))
		}
		g.Status(http.StatusNoContent)
	}
}

func truncateLogField(value string, maxRunes int) string {
	value = strings.ReplaceAll(value, "\n", " ")
	value = strings.ReplaceAll(value, "\r", " ")
	runes := []rune(value)
	if len(runes) > maxRunes {
		return string(runes[:maxRunes]) + "…"
	}
	return value
}
