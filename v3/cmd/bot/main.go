// Command bot é o entrypoint da v3: sobe o bot do Telegram, a API do
// dashboard e os workers de background num único processo.
package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.uber.org/zap"

	"github.com/leirbagxis/FreddyBot/v3/internal/platform/cache"
	"github.com/leirbagxis/FreddyBot/v3/internal/platform/config"
	"github.com/leirbagxis/FreddyBot/v3/internal/platform/database"
	"github.com/leirbagxis/FreddyBot/v3/internal/platform/health"
	"github.com/leirbagxis/FreddyBot/v3/internal/platform/logger"
	"github.com/leirbagxis/FreddyBot/v3/internal/platform/telemetry"
	"github.com/leirbagxis/FreddyBot/v3/internal/transport/httpapi"
	"github.com/leirbagxis/FreddyBot/v3/internal/transport/httpapi/auth"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "erro:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	log, err := logger.New(cfg.AppEnv)
	if err != nil {
		return err
	}
	defer func() { _ = log.Sync() }()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := database.Migrate(cfg.DatabaseURL); err != nil {
		return err
	}
	log.Info("migrações aplicadas")

	db, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()

	rdb, err := cache.Open(ctx, cfg.RedisURL)
	if err != nil {
		return err
	}
	defer func() { _ = rdb.Close() }()

	tel, err := telemetry.New(telemetry.Config{
		Addr:      cfg.MetricsAddr,
		AppEnv:    cfg.AppEnv,
		SentryDSN: cfg.SentryDSN,
	})
	if err != nil {
		return err
	}
	defer func() {
		flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tel.Shutdown(flushCtx)
	}()

	issuer, err := auth.NewIssuer(cfg.JWTSecret, cfg.JWTIssuer, 12*time.Hour)
	if err != nil {
		return err
	}

	router := httpapi.NewRouter(httpapi.Deps{
		Config: cfg,
		Logger: log,
		Issuer: issuer,
		Ready: []health.Check{
			{Name: "postgres", Pinger: db},
			{Name: "redis", Pinger: rdb},
		},
	})

	srv := &http.Server{
		Addr:              cfg.Addr(),
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
	}

	apiErr := make(chan error, 1)
	go func() {
		log.Info("api iniciada", zap.String("addr", cfg.Addr()), zap.String("env", cfg.AppEnv))
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			apiErr <- err
		}
	}()

	telErr := tel.Start()
	log.Info("telemetria iniciada", zap.String("metrics_addr", cfg.MetricsAddr))

	select {
	case <-ctx.Done():
	case err := <-apiErr:
		return err
	case err := <-telErr:
		return err
	}

	log.Info("encerrando com shutdown gracioso")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}
