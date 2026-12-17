package api

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/leirbagxis/FreddyBot/internal/api/auth"
	"github.com/leirbagxis/FreddyBot/internal/api/types"
	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/container"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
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
// healthz) e GET /metrics. /metrics aceita JWT admin/owner (como
// antes) OU o token dedicado de scrape (METRICS_SCRAPE_TOKEN, Bearer
// ou X-Metrics-Token) para o Prometheus não precisar de sessão de
// usuário. Sem token configurado, o caminho do scrape nem existe.
func registerObservabilityRoutes(r *gin.Engine, c *container.AppContainer) {
	r.GET("/openapi.yaml", func(ctx *gin.Context) {
		ctx.Data(http.StatusOK, "application/yaml; charset=utf-8", openAPISpec)
	})

	tokens := auth.NewTokenService(config.SecretKey, config.JWTIssuer)
	r.GET("/metrics",
		metricsAuth(c, tokens),
		func(ctx *gin.Context) {
			ctx.Header("Cache-Control", "no-store")
			refreshScrapeGauges(ctx.Request.Context(), c)
			ctx.Data(http.StatusOK, "text/plain; version=0.0.4; charset=utf-8",
				[]byte(metrics.Default.Render()))
		})
}

// metricsAuth: scrape token válido passa direto; qualquer outro caso
// cai no JWT admin/owner existente (cookie ou Bearer JWT). Bearer sem
// pontos com token configurado é tentativa de scrape: se não bate,
// 401 direto (não vira tentativa de JWT).
func metricsAuth(c *container.AppContainer, tokens *auth.TokenService) gin.HandlerFunc {
	deps := auth.Deps{}
	if c != nil {
		deps = auth.NewDeps(c)
	}
	jwtChain := []gin.HandlerFunc{
		auth.AuthMiddlewareJWT(deps, tokens),
		auth.RequireRole(auth.RoleAdmin, auth.RoleOwner),
	}
	return func(ctx *gin.Context) {
		if config.MetricsScrapeToken != "" {
			candidate := ctx.GetHeader("X-Metrics-Token")
			if candidate == "" {
				if h := ctx.GetHeader("Authorization"); strings.HasPrefix(h, "Bearer ") {
					bearer := strings.TrimPrefix(h, "Bearer ")
					if !strings.Contains(bearer, ".") { // JWT tem 2 pontos
						candidate = bearer
					}
				}
			}
			if candidate != "" {
				if scrapeTokenMatches(candidate, config.MetricsScrapeToken) {
					ctx.Next()
					return
				}
				metrics.RecordAuthFailure("metrics_scrape", "invalid_token")
				ctx.AbortWithStatusJSON(http.StatusUnauthorized,
					types.NewErrorResponse("Acesso não autorizado"))
				return
			}
		}
		for _, h := range jwtChain {
			h(ctx)
			if ctx.IsAborted() {
				return
			}
		}
		ctx.Next()
	}
}

// scrapeTokenMatches compara via hash: tempo constante e sem vazar
// comprimento do token configurado.
func scrapeTokenMatches(candidate, configured string) bool {
	if candidate == "" || configured == "" {
		return false
	}
	a := sha256.Sum256([]byte(candidate))
	b := sha256.Sum256([]byte(configured))
	return subtle.ConstantTimeCompare(a[:], b[:]) == 1
}

var queueNames = []string{"queue", "processing", "dead", "fallback"}

// applyQueueSnapshot publica profundidade/idade; fila ausente do
// snapshot (erro de Redis) tem a série REMOVIDA — nunca zero falso —
// e queue_scrape_success{system} marca 0.
func applyQueueSnapshot(system, depthMetric, ageMetric string,
	depths map[string]int64, ages map[string]float64, err error) {
	success := 1.0
	if err != nil {
		success = 0
	}
	metrics.SetGauge("queue_scrape_success",
		"1 se a leitura das filas no scrape funcionou, 0 em erro de Redis (series de profundidade/idade ausentes = desconhecido).",
		success, metrics.Labels{"system": system})
	for _, queue := range queueNames {
		if depth, ok := depths[queue]; ok {
			metrics.SetGauge(depthMetric, "Profundidade das filas (Redis e fallback).",
				float64(depth), metrics.Labels{"queue": queue})
		} else {
			metrics.DeleteGauge(depthMetric, metrics.Labels{"queue": queue})
		}
		if age, ok := ages[queue]; ok {
			metrics.SetGauge(ageMetric, "Idade em segundos do job mais antigo da fila.",
				age, metrics.Labels{"queue": queue})
		} else {
			metrics.DeleteGauge(ageMetric, metrics.Labels{"queue": queue})
		}
	}
}

// refreshScrapeGauges lê no scrape o que é gauge de estado: processo,
// filas, pool do banco/Redis, contagens de negócio e scheduler.
// Tudo com timeout curto e nil-safe: scrape nunca derruba o bot, e
// erro de leitura remove a série em vez de fingir zero onde o zero
// seria mentira (filas). Contagens de negócio com erro mantêm o
// último valor e contam em scrape_refresh_errors_total.
// scrapeRefreshMu/TTL: scrape repetido (Prometheus + humano +
// alerta) não repete as ~15 consultas de contagem; 15s de cache
// mantém o gauge fresco o bastante para alerta.
var (
	scrapeRefreshMu   sync.Mutex
	scrapeRefreshLast time.Time
)

const scrapeRefreshTTL = 15 * time.Second

func refreshScrapeGauges(parent context.Context, c *container.AppContainer) {
	scrapeRefreshMu.Lock()
	if time.Since(scrapeRefreshLast) < scrapeRefreshTTL {
		scrapeRefreshMu.Unlock()
		metrics.CollectProcess()
		return
	}
	scrapeRefreshLast = time.Now()
	scrapeRefreshMu.Unlock()
	metrics.CollectProcess()
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()

	if c == nil {
		return
	}
	if c.BroadcastQueue != nil {
		depths, ages, err := c.BroadcastQueue.Snapshot(ctx)
		applyQueueSnapshot("broadcast", "broadcast_queue_depth",
			"broadcast_queue_oldest_job_age_seconds", depths, ages, err)
	}
	depths, ages, err := channelpost.QueueSnapshot(ctx)
	applyQueueSnapshot("channelpost", "channelpost_queue_depth",
		"channelpost_queue_oldest_job_age_seconds", depths, ages, err)

	refreshRedisGauges(ctx)
	refreshDBGauges(ctx, c)
	refreshBackupGauges(ctx)
}

func refreshRedisGauges(ctx context.Context) {
	client := cache.PeekRedisClient()
	if client == nil {
		metrics.SetGauge("redis_up", "1 se o Redis respondeu ping no scrape.", 0, nil)
		metrics.DeleteGauge("redis_pool_total_conns", nil)
		metrics.DeleteGauge("redis_pool_idle_conns", nil)
		metrics.DeleteGauge("redis_pool_stale_conns", nil)
		return
	}
	start := time.Now()
	if err := client.Ping(ctx).Err(); err != nil {
		metrics.SetGauge("redis_up", "1 se o Redis respondeu ping no scrape.", 0, nil)
		metrics.Inc("scrape_refresh_errors_total", "Erros ao atualizar gauges no scrape, por fonte.",
			metrics.Labels{"source": "redis_ping"})
	} else {
		metrics.SetGauge("redis_up", "1 se o Redis respondeu ping no scrape.", 1, nil)
		metrics.SetGauge("redis_ping_duration_seconds", "Latencia do ping ao Redis no scrape.",
			time.Since(start).Seconds(), nil)
	}
	stats := client.PoolStats()
	metrics.SetGauge("redis_pool_total_conns", "Conexoes no pool do Redis.", float64(stats.TotalConns), nil)
	metrics.SetGauge("redis_pool_idle_conns", "Conexoes ociosas no pool do Redis.", float64(stats.IdleConns), nil)
	metrics.SetGauge("redis_pool_stale_conns", "Conexoes removidas do pool do Redis.", float64(stats.StaleConns), nil)
	metrics.SetGauge("redis_pool_hits_total", "Hits do pool do Redis (gauge espelhando PoolStats).", float64(stats.Hits), nil)
	metrics.SetGauge("redis_pool_misses_total", "Misses do pool do Redis (gauge espelhando PoolStats).", float64(stats.Misses), nil)
	metrics.SetGauge("redis_pool_timeouts_total", "Timeouts do pool do Redis (gauge espelhando PoolStats).", float64(stats.Timeouts), nil)
}

func refreshDBGauges(ctx context.Context, c *container.AppContainer) {
	if c.DB == nil {
		metrics.SetGauge("db_up", "1 se o banco respondeu no scrape.", 0, nil)
		return
	}
	db := c.DB.WithContext(ctx)
	if sqlDB, err := c.DB.DB(); err == nil && sqlDB != nil {
		stats := sqlDB.Stats()
		metrics.SetGauge("db_pool_open_connections", "Conexoes abertas no pool do banco.", float64(stats.OpenConnections), nil)
		metrics.SetGauge("db_pool_in_use_connections", "Conexoes em uso no pool do banco.", float64(stats.InUse), nil)
		metrics.SetGauge("db_pool_idle_connections", "Conexoes ociosas no pool do banco.", float64(stats.Idle), nil)
		metrics.SetGauge("db_pool_wait_count_total", "Esperas por conexao no pool (gauge espelhando sql.DBStats).", float64(stats.WaitCount), nil)
		metrics.SetGauge("db_pool_wait_duration_seconds_total", "Tempo total esperando conexao (gauge espelhando sql.DBStats).", stats.WaitDuration.Seconds(), nil)
		metrics.SetGauge("db_pool_max_open_connections", "Teto de conexoes do pool do banco.", float64(stats.MaxOpenConnections), nil)
	}

	count := func(model any, where string, args ...any) (int64, bool) {
		var n int64
		q := db.Model(model)
		if where != "" {
			q = q.Where(where, args...)
		}
		if err := q.Count(&n).Error; err != nil {
			metrics.Inc("scrape_refresh_errors_total", "Erros ao atualizar gauges no scrape, por fonte.",
				metrics.Labels{"source": "db_count"})
			return 0, false
		}
		return n, true
	}

	// db_up pelo ping implícito da primeira contagem.
	if n, ok := count(&models.User{}, ""); ok {
		metrics.SetGauge("db_up", "1 se o banco respondeu no scrape.", 1, nil)
		metrics.SetGauge("business_users_total", "Usuarios cadastrados.", float64(n), nil)
	} else {
		metrics.SetGauge("db_up", "1 se o banco respondeu no scrape.", 0, nil)
	}
	if n, ok := count(&models.User{}, "created_at >= ?", time.Now().Add(-24*time.Hour)); ok {
		metrics.SetGauge("business_users_created_24h", "Usuarios criados nas ultimas 24h.", float64(n), nil)
	}
	if n, ok := count(&models.Channel{}, ""); ok {
		metrics.SetGauge("business_channels_total", "Canais cadastrados.", float64(n), nil)
	}
	// Contagens por status numa consulta só por tabela (antes: um
	// COUNT por status, 10 por scrape).
	countByStatus := func(model any, statuses []string, metric, help string) {
		var rows []struct {
			Status string
			Total  int64
		}
		if err := db.Model(model).Select("status, COUNT(*) AS total").
			Group("status").Scan(&rows).Error; err != nil {
			metrics.Inc("scrape_refresh_errors_total", "Erros ao atualizar gauges no scrape, por fonte.",
				metrics.Labels{"source": "db_count"})
			return
		}
		seen := map[string]int64{}
		for _, row := range rows {
			seen[row.Status] = row.Total
		}
		for _, status := range statuses {
			metrics.SetGauge(metric, help, float64(seen[status]),
				metrics.Labels{"status": status})
		}
	}
	countByStatus(&models.ScheduledPost{},
		[]string{"pending", "processing", "sent", "cancelled", "paused", "failed"},
		"scheduler_posts", "Posts agendados por status.")
	countByStatus(&models.AutoDeletePost{},
		[]string{"pending", "processing", "deleted", "failed"},
		"autodelete_posts", "Auto-deletes por status.")
	// Atraso do pendente mais vencido: >0 com scheduler vivo = travado.
	var nextPost models.ScheduledPost
	err := db.Where("status = ?", "pending").Order("next_run_at ASC").First(&nextPost).Error
	if err == nil {
		overdue := time.Since(nextPost.NextRunAt).Seconds()
		if overdue < 0 {
			overdue = 0
		}
		metrics.SetGauge("scheduler_oldest_pending_overdue_seconds",
			"Segundos de atraso do agendamento pendente mais vencido (0 se nenhum vencido).", overdue, nil)
	} else {
		metrics.SetGauge("scheduler_oldest_pending_overdue_seconds",
			"Segundos de atraso do agendamento pendente mais vencido (0 se nenhum vencido).", 0, nil)
	}
	var nextDelete models.AutoDeletePost
	err = db.Where("status = ?", "pending").Order("delete_at ASC").First(&nextDelete).Error
	if err == nil {
		overdue := time.Since(nextDelete.DeleteAt).Seconds()
		if overdue < 0 {
			overdue = 0
		}
		metrics.SetGauge("autodelete_oldest_pending_overdue_seconds",
			"Segundos de atraso do auto-delete pendente mais vencido (0 se nenhum vencido).", overdue, nil)
	} else {
		metrics.SetGauge("autodelete_oldest_pending_overdue_seconds",
			"Segundos de atraso do auto-delete pendente mais vencido (0 se nenhum vencido).", 0, nil)
	}
}

func refreshBackupGauges(ctx context.Context) {
	client := cache.PeekRedisClient()
	if client == nil {
		return // mantém último valor conhecido; redis_up já sinaliza
	}
	raw, err := client.Get(ctx, "backup:last_success:v1").Result()
	if err != nil {
		// Sem registro (nunca houve backup ou Redis novo): série
		// ausente; o alerta usa absent() OR idade alta.
		metrics.DeleteGauge("backup_last_success_timestamp_seconds", nil)
		metrics.DeleteGauge("backup_last_success_age_seconds", nil)
		return
	}
	ts, perr := time.Parse(time.RFC3339, raw)
	if perr != nil {
		return
	}
	metrics.SetGauge("backup_last_success_timestamp_seconds",
		"Timestamp Unix do ultimo backup com sucesso.", float64(ts.Unix()), nil)
	age := time.Since(ts).Seconds()
	if age < 0 {
		age = 0
	}
	metrics.SetGauge("backup_last_success_age_seconds",
		"Idade em segundos do ultimo backup com sucesso.", age, nil)
}
