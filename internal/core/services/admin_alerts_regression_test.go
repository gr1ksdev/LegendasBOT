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

// Alerta de broadcast conta falha FINAL dos lotes (failed+
// unreachable), não tentativa: limiar próprio absoluto E
// percentual sobre os concluídos. Tentativa/429 não entra porque
// nunca vira desfecho final no lote.
func TestAdminAlertsBroadcastFalhasFinais(t *testing.T) {
	db, repo, svc := setupAdminPanelTest(t)
	ctx := context.Background()
	loc := adminPanelLocation()
	now := time.Date(2026, 12, 17, 7, 0, 0, 0, loc)
	cfg := disableAllAlerts(t, svc)
	cfg.EnabledBroadcastFalhas = true
	cfg.LimiarBroadcastFalhas = 5
	cfg.LimiarBroadcastPercentual = 20
	if _, err := svc.SaveAlertConfig(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	sender := &flakyAlertSender{}
	watcher := NewAdminAlertWatcher(repo, svc, sender, 999, "")

	seedBatch := func(id string, sent, failed, unreachable, discarded, enqueued int, finishedAt *time.Time) {
		t.Helper()
		b := models.BroadcastBatch{
			ID: id, ActorID: 999, Target: "users", Status: "running",
			Total: enqueued, Enqueued: enqueued, Sent: sent, Failed: failed,
			Unreachable: unreachable, Discarded: discarded, FinishedAt: finishedAt,
		}
		if finishedAt != nil {
			b.Status = "finished"
		}
		if err := db.Create(&b).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Model(&models.BroadcastBatch{}).Where("id = ?", id).
			Update("created_at", now.Add(-30*time.Minute)).Error; err != nil {
			t.Fatal(err)
		}
	}

	// 4 falhas finais (< limiar absoluto 5): sem alerta, mesmo
	// com percentual alto.
	finished := now.Add(-10 * time.Minute)
	seedBatch("lote-pequeno", 1, 3, 1, 0, 5, &finished)
	watcher.EvaluateOnce(ctx, now)
	if len(sender.sent) != 0 {
		t.Fatalf("alerta abaixo do limiar absoluto: %d", len(sender.sent))
	}

	// Lote em andamento: +6 falhas finais, mas percentual sobre
	// concluídos abaixo de 20% (10/105): sem alerta.
	seedBatch("lote-grande", 90, 4, 2, 4, 130, nil)
	watcher.EvaluateOnce(ctx, now.Add(time.Minute))
	if len(sender.sent) != 0 {
		t.Fatalf("alerta abaixo do percentual: %d", len(sender.sent))
	}

	// Mais falhas finais no lote em andamento: 20 falhas finais
	// em 115 concluídos (17%) ainda não; sobe unreachable p/
	// cruzar os dois limiares (30/125 = 24%).
	if err := db.Model(&models.BroadcastBatch{}).Where("id = ?", "lote-grande").
		Updates(map[string]any{"failed": 14, "unreachable": 12}).Error; err != nil {
		t.Fatal(err)
	}
	watcher.EvaluateOnce(ctx, now.Add(2*time.Minute))
	if len(sender.sent) != 1 {
		t.Fatalf("falhas finais não alertaram: %+v", sender.sent)
	}
	text := sender.sent[0].Text
	for _, want := range []string{"30 falhas finais", "enviados: <b>91</b>", "inalcançáveis: <b>13</b>", "10 pendentes", "concluídos na última hora e em andamento"} {
		if !strings.Contains(text, want) {
			t.Fatalf("texto do alerta sem %q: %s", want, text)
		}
	}
}

// Botão Ver logs: web_app só com HTTPS público; HTTP público cai
// para botão URL comum; localhost/inválido sem botão (a mensagem
// do alerta nunca é rejeitada por causa do botão).
func TestAdminAlertsLogsButtonWebAppGuard(t *testing.T) {
	_, repo, svc := setupAdminPanelTest(t)
	cases := []struct {
		appURL string
		want   bool
	}{
		{"https://bot.example.com", true},
		{"https://bot.example.com:8443/app", true},
		{"http://bot.example.com", true},
		{"http://localhost:7000", false},
		{"https://localhost:7000", false},
		{"https://127.0.0.1:7000", false},
		{"https://192.168.0.10", false},
		{"", false},
		{"nao-e-url", false},
	}
	for _, tc := range cases {
		watcher := NewAdminAlertWatcher(repo, svc, &flakyAlertSender{}, 999, tc.appURL)
		btn, ok := watcher.logsButton(-1001)
		if ok != tc.want {
			t.Fatalf("appURL %q: ok=%v, quer %v", tc.appURL, ok, tc.want)
		}
		if ok && strings.HasPrefix(tc.appURL, "https://") &&
			(btn.WebApp == nil || !strings.Contains(btn.WebApp.URL, "channelId=-1001") || btn.URL != "") {
			t.Fatalf("appURL %q: botão não é web_app: %+v", tc.appURL, btn)
		}
		if ok && strings.HasPrefix(tc.appURL, "http://") &&
			(btn.WebApp != nil || !strings.Contains(btn.URL, "channelId=-1001")) {
			t.Fatalf("appURL %q: fallback deveria ser botão URL: %+v", tc.appURL, btn)
		}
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
