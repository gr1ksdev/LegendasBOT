package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/mymmrac/telego"
)

type flakyAlertSender struct {
	sent     []*telego.SendMessageParams
	failNext int
}

func (f *flakyAlertSender) SendMessage(ctx context.Context, params *telego.SendMessageParams) (*telego.Message, error) {
	if f.failNext > 0 {
		f.failNext--
		return nil, errors.New("telegram indisponível")
	}
	f.sent = append(f.sent, params)
	return &telego.Message{}, nil
}

func disableAllAlerts(t *testing.T, svc *AdminPanelService) AlertConfig {
	t.Helper()
	cfg, err := svc.GetAlertConfig(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	cfg.EnabledErrosSeguidos = false
	cfg.EnabledBotRemovido = false
	cfg.EnabledDeadLetter = false
	cfg.EnabledCanalParado = false
	cfg.EnabledBroadcastFalhas = false
	cfg.ResumoDiario = false
	if _, err := svc.SaveAlertConfig(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	return cfg
}

// Falha de envio não consome o cooldown: próxima rodada reenvia.
// Cooldown 0 tem piso: segunda rodada imediata não duplica.
func TestAdminAlertsFalhaNaoPerdeAlertaECooldownZero(t *testing.T) {
	db, repo, svc := setupAdminPanelTest(t)
	ctx := context.Background()
	loc := adminPanelLocation()
	now := time.Date(2026, 12, 17, 7, 0, 0, 0, loc)
	cfg := disableAllAlerts(t, svc)
	cfg.EnabledErrosSeguidos = true
	cfg.SilencioMinutos = 0
	if _, err := svc.SaveAlertConfig(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		seedEvent(t, db, fmt.Sprintf("err%d", i), -1001, "channel_post", "post_failed", "error", now.Add(-10*time.Minute))
	}

	sender := &flakyAlertSender{failNext: 1}
	watcher := NewAdminAlertWatcher(repo, svc, sender, 999, "https://example.com")
	watcher.EvaluateOnce(ctx, now)
	if len(sender.sent) != 0 {
		t.Fatalf("primeira rodada deveria falhar, enviou %d", len(sender.sent))
	}
	// Próxima rodada (1min depois) reenvia: claim não foi consumido.
	watcher.EvaluateOnce(ctx, now.Add(time.Minute))
	if len(sender.sent) != 1 {
		t.Fatalf("alerta perdido após falha: %d enviados", len(sender.sent))
	}
	// Cooldown 0 com piso de 5min: não duplica na rodada seguinte.
	watcher.EvaluateOnce(ctx, now.Add(2*time.Minute))
	if len(sender.sent) != 1 {
		t.Fatalf("cooldown 0 duplicou: %d enviados", len(sender.sent))
	}
	// Outra instância no mesmo minuto também não duplica.
	other := NewAdminAlertWatcher(repo, svc, sender, 999, "https://example.com")
	other.EvaluateOnce(ctx, now.Add(2*time.Minute))
	if len(sender.sent) != 1 {
		t.Fatalf("outra instância duplicou: %d enviados", len(sender.sent))
	}
}

// Bot que voltou (bot_restored mais recente) não re-alerta a
// remoção antiga; remoção depois da volta alerta de novo.
func TestAdminAlertsBotVoltou(t *testing.T) {
	db, repo, svc := setupAdminPanelTest(t)
	ctx := context.Background()
	loc := adminPanelLocation()
	now := time.Date(2026, 12, 17, 7, 0, 0, 0, loc)
	cfg := disableAllAlerts(t, svc)
	cfg.EnabledBotRemovido = true
	if _, err := svc.SaveAlertConfig(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	seedEvent(t, db, "removed", -1002, "channel_post", "bot_removed", "error", now.Add(-2*time.Hour))
	seedEvent(t, db, "restored", -1002, "channel_post", "bot_restored", "success", now.Add(-time.Hour))

	sender := &flakyAlertSender{}
	watcher := NewAdminAlertWatcher(repo, svc, sender, 999, "")
	watcher.EvaluateOnce(ctx, now)
	if len(sender.sent) != 0 {
		t.Fatalf("bot que voltou re-alertou: %s", sender.sent[0].Text)
	}

	seedEvent(t, db, "removed2", -1002, "channel_post", "bot_removed", "error", now.Add(-time.Minute))
	watcher.EvaluateOnce(ctx, now.Add(time.Minute))
	if len(sender.sent) != 1 {
		t.Fatalf("remoção nova deveria alertar: %d", len(sender.sent))
	}
}

// "Último erro" é o cronológico, não o maior lexicográfico.
func TestRecentChannelErrorsUltimoCronologico(t *testing.T) {
	db, repo, _ := setupAdminPanelTest(t)
	ctx := context.Background()
	now := time.Now().UTC()
	for i, msg := range []string{"zzz erro antigo", "aaa erro recente"} {
		ev := models.ChannelEvent{
			ID: fmt.Sprintf("e%d", i), ChannelID: -1001, ChannelTitle: "Canal",
			Source: "channel_post", EventType: "post_failed", Status: "error",
			ErrorMessage: msg, CreatedAt: now.Add(time.Duration(i) * time.Minute),
		}
		if err := db.Create(&ev).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Model(&models.ChannelEvent{}).Where("id = ?", ev.ID).
			Update("created_at", ev.CreatedAt).Error; err != nil {
			t.Fatal(err)
		}
	}
	rows, err := repo.RecentChannelErrors(ctx, now.Add(-time.Hour), 2)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows = %+v err=%v", rows, err)
	}
	if rows[0].LastError != "aaa erro recente" {
		t.Fatalf("último erro = %q", rows[0].LastError)
	}
}

// Falhas de ENVIO de broadcast entram na conta (antes só auto-delete).
func TestAdminAlertsBroadcastFalhasEnvio(t *testing.T) {
	_, repo, svc := setupAdminPanelTest(t)
	ctx := context.Background()
	loc := adminPanelLocation()
	now := time.Date(2026, 12, 17, 7, 0, 0, 0, loc)
	cfg := disableAllAlerts(t, svc)
	cfg.EnabledBroadcastFalhas = true
	cfg.LimiarErros = 5
	if _, err := svc.SaveAlertConfig(ctx, cfg); err != nil {
		t.Fatal(err)
	}

	failures := float64(100)
	sender := &flakyAlertSender{}
	watcher := NewAdminAlertWatcher(repo, svc, sender, 999, "")
	watcher.broadcastFailuresFn = func() float64 { return failures }
	// Linha de base: sem delta, sem alerta.
	watcher.EvaluateOnce(ctx, now)
	if len(sender.sent) != 0 {
		t.Fatalf("alerta sem delta: %d", len(sender.sent))
	}
	failures += 6
	watcher.EvaluateOnce(ctx, now.Add(time.Minute))
	if len(sender.sent) != 1 || !strings.Contains(sender.sent[0].Text, "6 envios falharam") {
		t.Fatalf("falhas de envio não alertaram: %+v", sender.sent)
	}
}

// Resumo diário: falha de envio libera a chave do dia.
func TestAdminAlertsResumoFalhaReenvia(t *testing.T) {
	_, repo, svc := setupAdminPanelTest(t)
	ctx := context.Background()
	loc := adminPanelLocation()
	cfg := disableAllAlerts(t, svc)
	cfg.ResumoDiario = true
	cfg.ResumoHorario = "08:00"
	if _, err := svc.SaveAlertConfig(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	sender := &flakyAlertSender{failNext: 1}
	watcher := NewAdminAlertWatcher(repo, svc, sender, 999, "")
	watcher.EvaluateOnce(ctx, time.Date(2026, 12, 17, 8, 1, 0, 0, loc))
	if len(sender.sent) != 0 {
		t.Fatalf("resumo deveria ter falhado: %d", len(sender.sent))
	}
	watcher.EvaluateOnce(ctx, time.Date(2026, 12, 17, 8, 2, 0, 0, loc))
	if len(sender.sent) != 1 {
		t.Fatalf("resumo perdido após falha: %d", len(sender.sent))
	}
	watcher.EvaluateOnce(ctx, time.Date(2026, 12, 17, 9, 0, 0, 0, loc))
	if len(sender.sent) != 1 {
		t.Fatalf("resumo duplicou: %d", len(sender.sent))
	}
}
