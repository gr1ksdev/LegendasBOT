package main

import (
	"context"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/api"
	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/database"
	"github.com/leirbagxis/FreddyBot/internal/telegram"
	channelpost "github.com/leirbagxis/FreddyBot/internal/telegram/events/channelPost"
	"github.com/leirbagxis/FreddyBot/pkg/config"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
)

func main() {
	if err := config.Validate(); err != nil {
		logger.Error("APP", "Configuração inválida: %v", err)
		os.Exit(1)
	}

	db, err := database.InitDB()
	if err != nil {
		logger.Error("APP", "Erro ao inicializar banco de dados: %v", err)
		os.Exit(1)
	}

	// Primeiro SIGINT/SIGTERM: shutdown gracioso. Segundo: força a
	// saída (antes o segundo sinal era engolido pelo NotifyContext
	// e o processo preso só morria com SIGKILL).
	ctx, cancel := context.WithCancel(context.Background())
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigCh
		cancel()
		<-sigCh
		logger.Error("APP", "Segundo sinal recebido: forçando encerramento")
		os.Exit(130)
	}()
	defer cancel()

	webhookHandler, _, app, cleanupBot, err := telegram.StartBot(ctx, db)
	if err != nil {
		logger.Error("APP", "Erro ao iniciar bot: %v", err)
		os.Exit(1)
	}

	app.StartBackground(ctx)

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		if err := api.StartApi(ctx, app, webhookHandler); err != nil {
			logger.Error("APP", "Erro no servidor de API: %v", err)
			cancel()
		}
	}()

	<-ctx.Done()
	logger.Info("APP", "🧹 Encerrando app com segurança...")

	// 1. Para recebimento de novos updates/webhooks do Telegram
	if cleanupBot != nil {
		cleanupBot()
	}

	// 2. Aguarda o encerramento gracioso do servidor HTTP (srv.Shutdown com 5s timeout)
	wg.Wait()

	// 3. Espera os workers de fundo (scheduler, auto-delete,
	// broadcast, retenção, alertas, backup diário) terminarem o
	// job em andamento ANTES de fechar Redis/DB (A14). Prazo de
	// 30s: estourou, o job volta pelo claim expirado no boot.
	if !app.WaitBackground(30 * time.Second) {
		logger.Warn("APP", "Workers de fundo não encerraram em 30s; seguindo o shutdown")
	}

	// 3.5 Drena os jobs já despachados do pipeline de canal.
	if !channelpost.WaitIdle(context.Background(), 15*time.Second) {
		logger.Warn("APP", "Pipeline de canal com job em andamento após 15s; seguindo o shutdown")
	}

	// 4. Drena a fila assíncrona de eventos de canal antes de fechar
	// o banco (Record é assíncrono; sem isto o shutdown perderia os
	// eventos ainda enfileirados).
	if app.ChannelEventService != nil {
		drainCtx, cancelDrain := context.WithTimeout(context.Background(), 10*time.Second)
		app.ChannelEventService.Shutdown(drainCtx)
		cancelDrain()
	}

	// 5. Fecha conexões com o Redis
	if err := cache.CloseRedis(); err != nil {
		logger.Error("APP", "Erro ao fechar Redis: %v", err)
	}

	// 6. Fecha conexões do banco de dados por último
	sqlDB, err := db.DB()
	if err == nil && sqlDB != nil {
		_ = sqlDB.Close()
		logger.Info("APP", "✅ Conexão com banco de dados encerrada")
	}

	logger.Info("APP", "✨ FreddyBot encerrado com sucesso!")
}
