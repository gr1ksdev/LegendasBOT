package services

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/core/types"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
)

// ALTO2: mesmo job_id duas vezes (ack falho + reprocessamento)
// conta uma vez só, e o segundo claimed=false não dispara efeito
// colateral (marca/auto-delete) de novo.
func TestBroadcastOutcomeIdempotentByJobID(t *testing.T) {
	db, _, svc := setupAdminPanelTest(t)
	ctx := context.Background()
	if err := db.Create(&models.User{UserId: 42, FirstName: "Bloqueou"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.StartBroadcastBatch(ctx, &models.BroadcastBatch{ID: "lote-idem", ActorID: 999, Target: "users"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.CompleteBroadcastDispatch(ctx, "lote-idem", 999, 1, 1, 0); err != nil {
		t.Fatal(err)
	}
	if !svc.RecordBroadcastJobOutcome(ctx, "job-1", "lote-idem", 999, 42, repositories.BroadcastOutcomeUnreachable, false) {
		t.Fatal("primeiro desfecho deveria ganhar o claim")
	}
	if svc.RecordBroadcastJobOutcome(ctx, "job-1", "lote-idem", 999, 42, repositories.BroadcastOutcomeUnreachable, false) {
		t.Fatal("segundo desfecho do mesmo job não deveria ganhar o claim")
	}
	// Nem com desfecho diferente o mesmo job conta de novo.
	if svc.RecordBroadcastJobOutcome(ctx, "job-1", "lote-idem", 999, 42, repositories.BroadcastOutcomeSent, true) {
		t.Fatal("job já contado não pode mudar de desfecho")
	}
	var batch models.BroadcastBatch
	if err := db.Where("id = ?", "lote-idem").First(&batch).Error; err != nil {
		t.Fatal(err)
	}
	if batch.Unreachable != 1 || batch.Sent != 0 || batch.Status != "finished" || batch.Pending() != 0 {
		t.Fatalf("lote contou errado: %+v", batch)
	}
	var claims int64
	db.Model(&models.BroadcastJobOutcomeRecord{}).Count(&claims)
	if claims != 1 {
		t.Fatalf("claims = %d, quer 1", claims)
	}
}

// MÉDIO6: canal permanente marca e sai da massa; só direto ou
// bot_restored limpa. Usuário: UpsertUser (login/cadastro) não
// limpa; interação privada limpa.
func TestBroadcastUnreachableChannelAndReactivation(t *testing.T) {
	db, _, svc := setupAdminPanelTest(t)
	ctx := context.Background()
	if err := db.Create(&models.Channel{ID: -100777, Title: "Canal", OwnerID: 42}).Error; err != nil {
		t.Fatal(err)
	}
	svc.RecordBroadcastJobOutcome(ctx, "job-canal", "", 999, -100777, repositories.BroadcastOutcomeUnreachable, false)
	var ch models.Channel
	if err := db.Where("id = ?", -100777).First(&ch).Error; err != nil {
		t.Fatal(err)
	}
	if ch.BroadcastUnreachableAt == nil {
		t.Fatal("canal não marcado inalcançável")
	}
	// Entrega em massa não reativa canal.
	svc.RecordBroadcastJobOutcome(ctx, "job-canal-2", "", 999, -100777, repositories.BroadcastOutcomeSent, false)
	if err := db.Where("id = ?", -100777).First(&ch).Error; err != nil {
		t.Fatal(err)
	}
	if ch.BroadcastUnreachableAt == nil {
		t.Fatal("entrega em massa reativou canal")
	}
	// Direto (/send) reativa.
	svc.RecordDirectSendOutcome(ctx, -100777, true, false)
	ch = models.Channel{}
	if err := db.Where("id = ?", -100777).First(&ch).Error; err != nil {
		t.Fatal(err)
	}
	if ch.BroadcastUnreachableAt != nil {
		t.Fatal("entrega direta não limpou marca do canal")
	}

	// Usuário: UpsertUser não limpa; interação privada limpa.
	marked := time.Now().Add(-time.Hour)
	if err := db.Create(&models.User{UserId: 55, FirstName: "U", BroadcastUnreachableAt: &marked}).Error; err != nil {
		t.Fatal(err)
	}
	userSvc := NewUserService(repositories.NewUserRepository(db))
	if err := userSvc.UpsertUser(ctx, types.UserUpsertInput{UserID: 55, FirstName: "U2"}); err != nil {
		t.Fatal(err)
	}
	var user models.User
	if err := db.Where("user_id = ?", 55).First(&user).Error; err != nil {
		t.Fatal(err)
	}
	if user.BroadcastUnreachableAt == nil {
		t.Fatal("UpsertUser (login/cadastro) limpou a marca")
	}
	svc.ClearUserBroadcastUnreachable(ctx, 55)
	user = models.User{}
	if err := db.Where("user_id = ?", 55).First(&user).Error; err != nil {
		t.Fatal(err)
	}
	if user.BroadcastUnreachableAt != nil {
		t.Fatal("interação privada não limpou a marca")
	}
}

// ALTO2/ALTO3: reconciliação recomputa contador divergente a
// partir dos claims, fecha lote completo e lote abandonado;
// lote finished legado não expõe pending fantasma.
func TestBroadcastReconcileCountersAndStaleBatch(t *testing.T) {
	db, _, svc := setupAdminPanelTest(t)
	ctx := context.Background()
	if err := svc.StartBroadcastBatch(ctx, &models.BroadcastBatch{
		ID: "lote-recon", ActorID: 999, Target: "users", DeleteAfterMinutes: 30,
	}); err != nil {
		t.Fatal(err)
	}
	if err := svc.CompleteBroadcastDispatch(ctx, "lote-recon", 999, 2, 2, 0); err != nil {
		t.Fatal(err)
	}
	svc.RecordBroadcastJobOutcome(ctx, "job-a", "lote-recon", 999, 10, repositories.BroadcastOutcomeSent, false)
	// Simula contador divergente (incremento perdido antigo).
	if err := db.Model(&models.BroadcastBatch{}).Where("id = ?", "lote-recon").
		Update("sent", 0).Error; err != nil {
		t.Fatal(err)
	}
	svc.RecordBroadcastJobOutcome(ctx, "job-b", "lote-recon", 999, 11, repositories.BroadcastOutcomeFailed, false)
	// Finish não fechou porque sent foi zerado (1 de 2).
	var batch models.BroadcastBatch
	if err := db.Where("id = ?", "lote-recon").First(&batch).Error; err != nil {
		t.Fatal(err)
	}
	if batch.Status == "finished" {
		t.Fatalf("lote fechou com contador divergente: %+v", batch)
	}
	svc.ReconcileBroadcastBatches(ctx)
	if err := db.Where("id = ?", "lote-recon").First(&batch).Error; err != nil {
		t.Fatal(err)
	}
	if batch.Sent != 1 || batch.Failed != 1 || batch.Status != "finished" || batch.Pending() != 0 {
		t.Fatalf("reconciliação não fechou a conta: %+v", batch)
	}

	// Lote dispatching abandonado há 8 dias fecha na reconciliação
	// e pede o fechamento do auto-delete.
	if err := svc.StartBroadcastBatch(ctx, &models.BroadcastBatch{
		ID: "lote-abandonado", ActorID: 999, Target: "users", DeleteAfterMinutes: 30,
	}); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-8 * 24 * time.Hour)
	if err := db.Model(&models.BroadcastBatch{}).Where("id = ?", "lote-abandonado").
		Updates(map[string]any{"created_at": old, "updated_at": old}).Error; err != nil {
		t.Fatal(err)
	}
	var closedAutoDelete []string
	svc.SetBroadcastAutoDeleteCloser(func(_ context.Context, broadcastID string, _ int64) {
		closedAutoDelete = append(closedAutoDelete, broadcastID)
	})
	svc.ReconcileBroadcastBatches(ctx)
	batch = models.BroadcastBatch{}
	if err := db.Where("id = ?", "lote-abandonado").First(&batch).Error; err != nil {
		t.Fatal(err)
	}
	if batch.Status != "finished" || batch.FinishedAt == nil || batch.Pending() != 0 {
		t.Fatalf("lote abandonado não fechou: %+v", batch)
	}
	found := false
	for _, id := range closedAutoDelete {
		if id == "lote-abandonado" {
			found = true
		}
	}
	if !found {
		t.Fatalf("auto-delete do lote abandonado não foi fechado: %v", closedAutoDelete)
	}

	// Legado finished com enqueued histórico e contadores zerados:
	// Pending() é 0, nunca fantasma.
	legacy := models.BroadcastBatch{Status: "finished", Enqueued: 100}
	if legacy.Pending() != 0 {
		t.Fatalf("pending fantasma em finished: %d", legacy.Pending())
	}
}

// MÉDIO5: denominador com pendentes não dispara 100% nos
// primeiros; marca d'água não spamma o mesmo lote; percentual sem
// truncamento; falha de exclusão separada da de envio.
func TestBroadcastAlertWatermarkPendingAndDeleteFailures(t *testing.T) {
	db, repo, svc := setupAdminPanelTest(t)
	ctx := context.Background()
	loc := adminPanelLocation()
	now := time.Date(2026, 12, 17, 7, 0, 0, 0, loc)
	cfg := disableAllAlerts(t, svc)
	cfg.EnabledBroadcastFalhas = true
	cfg.LimiarBroadcastFalhas = 5
	cfg.LimiarBroadcastPercentual = 20
	cfg.SilencioMinutos = 0 // piso de 5min
	if _, err := svc.SaveAlertConfig(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	sender := &flakyAlertSender{}
	watcher := NewAdminAlertWatcher(repo, svc, sender, 999, "")

	seed := func(id string, sent, failed, enqueued int) {
		t.Helper()
		b := models.BroadcastBatch{
			ID: id, ActorID: 999, Target: "users", Status: "running",
			Total: enqueued, Enqueued: enqueued, Sent: sent, Failed: failed,
		}
		if err := db.Create(&b).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Model(&models.BroadcastBatch{}).Where("id = ?", id).
			Update("created_at", now.Add(-30*time.Minute)).Error; err != nil {
			t.Fatal(err)
		}
	}

	// Primeiros 10 de 1000 falharam: 100% dos concluídos, 1% do
	// enfileirado — sem alerta.
	seed("lote-andando", 0, 10, 1000)
	watcher.EvaluateOnce(ctx, now)
	if len(sender.sent) != 0 {
		t.Fatalf("alertou 100%% nos primeiros jobs: %s", sender.sent[0].Text)
	}

	// Falhas sobem para 250/1000 (25%): alerta uma vez, com a
	// falha de exclusão separada (message_id>0) e a de envio fora.
	if err := db.Model(&models.BroadcastBatch{}).Where("id = ?", "lote-andando").
		Updates(map[string]any{"sent": 100, "failed": 250}).Error; err != nil {
		t.Fatal(err)
	}
	for _, item := range []models.AutoDeletePost{
		{ChannelID: 10, MessageID: 123, DeleteAt: now, Status: "failed", BroadcastID: "lote-andando", LastError: "sem direitos"},
		{ChannelID: 11, MessageID: 0, DeleteAt: now, Status: "failed", BroadcastID: "lote-andando", LastError: "envio falhou"},
	} {
		if err := db.Create(&item).Error; err != nil {
			t.Fatal(err)
		}
	}
	watcher.EvaluateOnce(ctx, now.Add(time.Minute))
	if len(sender.sent) != 1 {
		t.Fatalf("deveria alertar 1 vez, enviou %d", len(sender.sent))
	}
	text := sender.sent[0].Text
	for _, want := range []string{"250 falhas finais", "25,0%", "650 pendentes",
		"Exclusões automáticas que falharam na última hora: <b>1</b>"} {
		if !strings.Contains(text, want) {
			t.Fatalf("alerta sem %q: %s", want, text)
		}
	}

	// Mesmo lote, sem falha nova: marca d'água segura mesmo após o
	// cooldown mínimo.
	watcher.EvaluateOnce(ctx, now.Add(10*time.Minute))
	if len(sender.sent) != 1 {
		t.Fatalf("mesmo lote spammou de novo: %d alertas", len(sender.sent))
	}

	// Delta novo acima do limiar re-alerta.
	if err := db.Model(&models.BroadcastBatch{}).Where("id = ?", "lote-andando").
		Update("failed", 260).Error; err != nil {
		t.Fatal(err)
	}
	watcher.EvaluateOnce(ctx, now.Add(20*time.Minute))
	if len(sender.sent) != 2 {
		t.Fatalf("delta novo não re-alertou: %d alertas", len(sender.sent))
	}
}

// MÉDIO9: Redis fora não vira zero falso no summary.
func TestMonitoringSummaryRedisDownPartial(t *testing.T) {
	_, repo, _ := setupAdminPanelTest(t)
	svc := NewAdminPanelService(repo,
		func(ctx context.Context) (QueueSnapshot, error) {
			return QueueSnapshot{BroadcastPending: 2, ChannelPostPending: 3, Available: false},
				errors.New("redis fora")
		}, nil)
	summary, err := svc.MonitoringSummary(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if summary.QueuesAvailable {
		t.Fatal("queuesAvailable deveria ser false com Redis fora")
	}
	if summary.QueueBroadcastPending != 2 || summary.QueueChannelPostPending != 3 || summary.QueuePending != 5 {
		t.Fatalf("pendentes parciais (fallback) errados: %+v", summary)
	}
	if summary.DeadLettersBroadcast != nil || summary.DeadLettersChannelPost != nil {
		t.Fatalf("dead-letter desconhecida deveria ser nil, não zero: %+v", summary)
	}
}

// BAIXO11: hosts disfarçados não ganham botão; http público ganha
// botão URL; credencial/query na APP_URL não ganha.
func TestLogsButtonDisguisedHosts(t *testing.T) {
	_, repo, svc := setupAdminPanelTest(t)
	cases := []struct {
		appURL string
		want   bool
		webApp bool
	}{
		{"https://localhost.", false, false},
		{"https://foo.localhost", false, false},
		{"https://2130706433", false, false},  // 127.0.0.1 decimal
		{"https://0x7f000001", false, false},  // 127.0.0.1 hex
		{"https://0177.0.0.1", false, false},  // octal
		{"https://127.1", false, false},       // forma curta
		{"https://169.254.1.1", false, false}, // link-local
		{"https://[::ffff:127.0.0.1]", false, false},
		{"https://user:pass@bot.example.com", false, false},
		{"https://bot.example.com?x=1", false, false},
		{"https://bot.example.com#frag", false, false},
		{"https://intranet", false, false},
		{"http://bot.example.com", true, false},
		{"https://bot.example.com", true, true},
		{"https://8.8.8.8", true, true},
	}
	for _, tc := range cases {
		watcher := NewAdminAlertWatcher(repo, svc, &flakyAlertSender{}, 999, tc.appURL)
		btn, ok := watcher.logsButton(-1001)
		if ok != tc.want {
			t.Fatalf("appURL %q: ok=%v, quer %v", tc.appURL, ok, tc.want)
		}
		if ok && tc.webApp && btn.WebApp == nil {
			t.Fatalf("appURL %q: deveria ser web_app: %+v", tc.appURL, btn)
		}
		if ok && !tc.webApp && (btn.WebApp != nil || btn.URL == "") {
			t.Fatalf("appURL %q: deveria ser botão URL: %+v", tc.appURL, btn)
		}
	}
}
