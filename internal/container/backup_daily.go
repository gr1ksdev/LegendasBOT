package container

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/core/services"
	"github.com/leirbagxis/FreddyBot/pkg/config"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
)

// Backup diário agendado (A13): antes o backup era 100% manual
// (/backup ou botão do painel) e ninguém garantia o do dia.
// Config: BACKUP_DAILY_ENABLED (default ligado com R2),
// BACKUP_DAILY_TIME HH:MM America/Sao_Paulo (03:00),
// BACKUP_DAILY_KIND essencial|full|both (both).
// Claim por dia no Redis: com 2+ instâncias, só uma executa;
// Redis fora = fail-open (backup duplicado é desperdício, não
// corrupção — os guards de concorrência continuam valendo).
// Falha libera o claim e agenda retry no mesmo dia (backoff
// 15min/1h/3h, só a parte que faltou).

func nextDailyBackup(now time.Time, hhmm string, loc *time.Location) time.Time {
	hour, minute := 3, 0
	if parts := strings.Split(strings.TrimSpace(hhmm), ":"); len(parts) == 2 {
		if h, err := strconv.Atoi(parts[0]); err == nil && h >= 0 && h <= 23 {
			hour = h
		}
		if m, err := strconv.Atoi(parts[1]); err == nil && m >= 0 && m <= 59 {
			minute = m
		}
	}
	local := now.In(loc)
	next := time.Date(local.Year(), local.Month(), local.Day(), hour, minute, 0, 0, loc)
	if !next.After(local) {
		next = next.AddDate(0, 0, 1)
	}
	return next
}

func backupLocation() *time.Location {
	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		return time.UTC
	}
	return loc
}

func (c *AppContainer) startDailyBackup(ctx context.Context) {
	if !config.DailyBackupEnabled() {
		logger.InfoCtx(ctx, "BACKUP", "Backup diário desligado (BACKUP_DAILY_ENABLED/R2)")
		<-ctx.Done()
		return
	}
	loc := backupLocation()
	for {
		next := nextDailyBackup(time.Now(), config.BackupDailyTime, loc)
		logger.InfoCtx(ctx, "BACKUP", "Próximo backup diário (%s) em %s",
			config.BackupDailyKind, next.Format("2006-01-02 15:04 MST"))
		timer := time.NewTimer(time.Until(next))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		c.runDailyBackupWithRetries(ctx, next)
	}
}

// dailyBackupRetryDelays é o backoff entre tentativas do backup
// diário no mesmo dia: falha transitória (R2 fora, pg_dump, outro
// backup em andamento) não pode custar o backup do dia inteiro.
var dailyBackupRetryDelays = []time.Duration{15 * time.Minute, time.Hour, 3 * time.Hour}

// runDailyBackupWithRetries tenta o backup do dia e, em falha,
// libera o claim e tenta de novo com backoff (só a parte que
// faltou). Quem não pegou o claim também volta nas janelas de
// retry: se a instância dona falhar e liberar, outra assume; se
// ela concluir, o claim fica e as tentativas restantes só
// constatam isso e desistem no fim do backoff.
func (c *AppContainer) runDailyBackupWithRetries(ctx context.Context, scheduledFor time.Time) {
	pending := config.BackupDailyKind
	for attempt := 0; ; attempt++ {
		remaining, done := c.runDailyBackup(ctx, scheduledFor, pending)
		if done {
			return
		}
		pending = remaining
		if attempt >= len(dailyBackupRetryDelays) {
			logger.ErrorCtx(ctx, "BACKUP",
				"Backup diário de %s falhou após %d tentativas (restante: %s); claim liberado",
				scheduledFor.In(backupLocation()).Format("2006-01-02"), attempt+1, pending)
			return
		}
		delay := dailyBackupRetryDelays[attempt]
		logger.WarnCtx(ctx, "BACKUP", "Backup diário incompleto (restante: %s), nova tentativa em %s", pending, delay)
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

// runDailyBackup executa uma tentativa das partes pendentes
// (essencial/full/both) e devolve o que restou e se terminou.
// Sucesso mantém o claim do dia; falha libera o claim para o
// retry (desta ou de outra instância) não ficar bloqueado 23h.
func (c *AppContainer) runDailyBackup(ctx context.Context, scheduledFor time.Time, kind string) (remaining string, done bool) {
	day := scheduledFor.In(backupLocation()).Format("2006-01-02")
	claimKey := "backup:daily:" + day
	claimed, token, err := cache.TryClaimOnceWithToken(ctx, cache.GetRedisClient(), claimKey, 23*time.Hour)
	if err != nil {
		logger.WarnCtx(ctx, "BACKUP", "Claim do backup diário indisponível (%v), executando sem coordenação", err)
	} else if !claimed {
		logger.InfoCtx(ctx, "BACKUP", "Backup diário de %s já reivindicado por outra instância", day)
		return kind, false
	}
	releaseClaim := func() {
		if token == "" {
			return
		}
		releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if rerr := cache.ReleaseClaim(releaseCtx, claimKey, token); rerr != nil {
			logger.WarnCtx(ctx, "BACKUP", "Falha ao liberar claim do backup diário: %v", rerr)
		}
	}

	runCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Minute)
	defer cancel()

	var failed []string
	if kind == "essencial" || kind == "both" {
		if c.AdminPanelService == nil || c.BackupService == nil || !c.BackupService.EssentialConfigured() {
			// Sem destino configurado retry não resolve.
			logger.WarnCtx(ctx, "BACKUP", "Backup diário essencial pulado: R2 não configurado")
		} else if err := c.dailyEssentialBackup(runCtx); err != nil {
			logger.ErrorCtx(ctx, "BACKUP", "Backup diário essencial falhou: %v", err)
			failed = append(failed, "essencial")
		}
	}
	if kind == "full" || kind == "both" {
		if c.BackupService == nil || !c.BackupService.IsConfigured() {
			logger.WarnCtx(ctx, "BACKUP", "Backup diário full pulado: pg_dump/R2 não configurado")
		} else if result, err := c.BackupService.PerformBackup(runCtx); err != nil {
			if err == services.ErrBackupInProgress {
				logger.InfoCtx(ctx, "BACKUP", "Backup diário full adiado: já há backup em andamento")
			} else {
				logger.ErrorCtx(ctx, "BACKUP", "Backup diário full falhou: %v", err)
			}
			failed = append(failed, "full")
		} else {
			logger.InfoCtx(ctx, "BACKUP", "Backup diário full concluído: %s (%d bytes)", result.Filename, result.Size)
		}
	}
	if len(failed) == 0 {
		return "", true
	}
	releaseClaim()
	if len(failed) == 2 {
		return "both", false
	}
	return failed[0], false
}

func (c *AppContainer) dailyEssentialBackup(ctx context.Context) error {
	if c.AdminPanelService == nil || c.BackupService == nil || !c.BackupService.EssentialConfigured() {
		return fmt.Errorf("R2 não configurado para o pacote essencial")
	}
	filename, content, releaseBackup, err := c.AdminPanelService.BuildEssentialBackup(ctx)
	if err != nil {
		return err
	}
	defer releaseBackup()
	if _, err := c.BackupService.UploadEssential(ctx, filename, content); err != nil {
		return err
	}
	if err := c.AdminPanelService.RecordBackup(ctx, filename, int64(len(content))); err != nil {
		logger.WarnCtx(ctx, "BACKUP", "Backup diário essencial subiu mas registro falhou: %v", err)
	}
	if c.ChannelEventService != nil {
		c.ChannelEventService.RecordAdminAudit(ctx, config.OwnerID,
			"backup_essencial_agendado", "backup",
			map[string]any{"filename": filename, "size_bytes": len(content), "destino": "r2"})
	}
	logger.InfoCtx(ctx, "BACKUP", "Backup diário essencial concluído: %s (%d bytes)", filename, len(content))
	return nil
}
