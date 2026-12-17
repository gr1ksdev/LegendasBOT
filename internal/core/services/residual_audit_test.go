package services

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/core/types"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/database/repositories"
)

// Cabeça pausada é pulada: o seguinte vencido dispara no horário dele.
func TestQueuePausedHeadIsSkipped(t *testing.T) {
	mr, svc, postRepo, chanRepo, db := setupSchedulerTest(t)
	defer mr.Close()
	ctx := context.Background()
	_ = chanRepo.CreateChannel(ctx, &models.Channel{ID: -1002, OwnerID: 1, Title: "Canal"})

	head, err := svc.CreateScheduledPost(ctx, 1, -1002, `{"body":"1"}`, ScheduleOptions{ScheduleType: "queue"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.CreateScheduledPost(ctx, 1, -1002, `{"body":"2"}`, ScheduleOptions{ScheduleType: "queue"})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.PauseScheduledPost(ctx, head.ID, 1); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Minute)
	if err := db.Model(&models.ScheduledPost{}).Where("id = ?", second.ID).Update("next_run_at", past).Error; err != nil {
		t.Fatal(err)
	}
	if claimed, err := postRepo.ClaimSingle(ctx, second.ID, time.Now()); err != nil || !claimed {
		t.Fatalf("claim atrás de cabeça pausada = %v err=%v, quer aceito (pausado é pulado)", claimed, err)
	}
}

// Grupo legado ”: item vencido dispara no horário dele mesmo atrás
// de pausado, e outro dono/canal não mistura.
func TestQueueLegacyGroupClaim(t *testing.T) {
	mr, _, postRepo, _, db := setupSchedulerTest(t)
	defer mr.Close()
	ctx := context.Background()
	past := time.Now().Add(-time.Minute)
	seed := func(id string, owner, channel int64, pos int, status string) {
		p := &models.ScheduledPost{
			ID: id, OwnerID: owner, ChannelID: channel, PostData: "{}",
			ScheduleType: "queue", QueueGroupID: "", QueuePosition: pos,
			NextRunAt: past, Status: status,
		}
		if err := db.Create(p).Error; err != nil {
			t.Fatal(err)
		}
	}
	seed("legacy-head", 1, -1003, 1, "paused")
	seed("legacy-second", 1, -1003, 2, "pending")
	seed("legacy-other", 2, -1004, 2, "pending")
	if claimed, err := postRepo.ClaimSingle(ctx, "legacy-second", time.Now()); err != nil || !claimed {
		t.Fatalf("claim legado atrás de pausado = %v err=%v, quer aceito", claimed, err)
	}
	if claimed, err := postRepo.ClaimSingle(ctx, "legacy-other", time.Now()); err != nil || !claimed {
		t.Fatalf("claim legado de outro dono/canal = %v err=%v, quer aceito", claimed, err)
	}
}

// Mexer em outro item não antecipa nem atrasa item com horário
// explícito; cancelar a cabeça não mexe no horário do seguinte.
func TestPromoteDoesNotAnticipateExplicitHead(t *testing.T) {
	mr, svc, postRepo, chanRepo, _ := setupSchedulerTest(t)
	defer mr.Close()
	ctx := context.Background()
	_ = chanRepo.CreateChannel(ctx, &models.Channel{ID: -1005, OwnerID: 1, Title: "Canal"})

	explicit := time.Now().Add(5 * 24 * time.Hour).Truncate(time.Second).UTC()
	head, err := svc.CreateScheduledPost(ctx, 1, -1005, `{"body":"1"}`, ScheduleOptions{
		ScheduleType: "queue", ScheduledAt: &explicit,
	})
	if err != nil {
		t.Fatal(err)
	}
	if head.ScheduledAt == nil {
		t.Fatal("ScheduledAt explícito não ficou gravado")
	}
	second, err := svc.CreateScheduledPost(ctx, 1, -1005, `{"body":"2"}`, ScheduleOptions{ScheduleType: "queue"})
	if err != nil {
		t.Fatal(err)
	}
	third, err := svc.CreateScheduledPost(ctx, 1, -1005, `{"body":"3"}`, ScheduleOptions{ScheduleType: "queue"})
	if err != nil {
		t.Fatal(err)
	}
	// Cancelar item atrás da cabeça: cabeça mantém o explícito.
	if err := svc.CancelScheduledPost(ctx, third.ID, 1); err != nil {
		t.Fatal(err)
	}
	got, err := postRepo.GetByID(ctx, head.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !got.NextRunAt.Equal(explicit) {
		t.Fatalf("cabeça antecipada para %v, quer explícito %v", got.NextRunAt, explicit)
	}
	// Cancelar a cabeça não mexe no horário do segundo.
	before, _ := postRepo.GetByID(ctx, second.ID)
	if err := svc.CancelScheduledPost(ctx, head.ID, 1); err != nil {
		t.Fatal(err)
	}
	after, err := postRepo.GetByID(ctx, second.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !after.NextRunAt.Equal(before.NextRunAt) {
		t.Fatalf("segundo mexido = %v (antes %v), quer horário dele intacto", after.NextRunAt, before.NextRunAt)
	}
}

// Criações concorrentes na fila pegam posições distintas.
func TestQueueConcurrentPositions(t *testing.T) {
	mr, svc, _, chanRepo, db := setupSchedulerTest(t)
	defer mr.Close()
	ctx := context.Background()
	_ = chanRepo.CreateChannel(ctx, &models.Channel{ID: -1006, OwnerID: 1, Title: "Canal"})

	const n = 8
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = svc.CreateScheduledPost(ctx, 1, -1006, fmt.Sprintf(`{"body":"%d"}`, i),
				ScheduleOptions{ScheduleType: "queue"})
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("criação %d: %v", i, err)
		}
	}
	var posts []models.ScheduledPost
	if err := db.Where("channel_id = ? AND schedule_type = 'queue'", -1006).Find(&posts).Error; err != nil {
		t.Fatal(err)
	}
	seen := map[int]bool{}
	for _, p := range posts {
		if seen[p.QueuePosition] {
			t.Fatalf("posição duplicada %d", p.QueuePosition)
		}
		seen[p.QueuePosition] = true
	}
	if len(posts) != n {
		t.Fatalf("posts = %d, quer %d", len(posts), n)
	}
}

// Teto de agendamentos conta pending + paused.
func TestCountByOwnerPendingPlusPaused(t *testing.T) {
	mr, _, postRepo, _, db := setupSchedulerTest(t)
	defer mr.Close()
	ctx := context.Background()
	for i, status := range []string{"pending", "paused", "sent", "cancelled"} {
		p := &models.ScheduledPost{
			ID: fmt.Sprintf("cnt-%d", i), OwnerID: 7, ChannelID: -1, PostData: "{}",
			ScheduleType: "once", NextRunAt: time.Now(), Status: status,
		}
		if err := db.Create(p).Error; err != nil {
			t.Fatal(err)
		}
	}
	count, err := postRepo.CountByOwner(ctx, 7)
	if err != nil || count != 2 {
		t.Fatalf("CountByOwner = %d err=%v, quer 2 (pending+paused)", count, err)
	}
}

// Retry de auto-delete no privado não passa das 48h da mensagem.
func TestCapAutoDeleteRetryWaitPrivate48h(t *testing.T) {
	created := time.Now().Add(-47 * time.Hour)
	item := &models.AutoDeletePost{ChannelID: 123, CreatedAt: created}
	wait, ok := capAutoDeleteRetryWait(item, 6*time.Hour, time.Now())
	if !ok {
		t.Fatal("retry deveria caber grampeado no prazo")
	}
	if time.Now().Add(wait).After(created.Add(48 * time.Hour)) {
		t.Fatalf("retry cai depois das 48h: espera %v", wait)
	}
	// Prazo já estourado: sem retry.
	item.CreatedAt = time.Now().Add(-49 * time.Hour)
	if _, ok := capAutoDeleteRetryWait(item, time.Minute, time.Now()); ok {
		t.Fatal("retry depois das 48h deveria ser recusado")
	}
	// Canal não tem prazo de 48h.
	channel := &models.AutoDeletePost{ChannelID: -1001, CreatedAt: time.Now().Add(-100 * time.Hour)}
	if wait, ok := capAutoDeleteRetryWait(channel, 6*time.Hour, time.Now()); !ok || wait != 6*time.Hour {
		t.Fatalf("canal wait = %v ok=%v, quer 6h", wait, ok)
	}
}

// Layout: X/Y acima do teto do Telegram é recusado.
func TestLayoutPositionsGridCaps(t *testing.T) {
	for _, layout := range [][][]types.ButtonLayoutItem{
		{{{ID: "a", PositionX: intPtr(8), PositionY: intPtr(0)}}},
		{{{ID: "a", PositionX: intPtr(0), PositionY: intPtr(100)}}},
	} {
		if _, err := layoutPositions(layout); err == nil {
			t.Fatalf("layout acima do teto aceito: %+v", layout)
		}
	}
	if _, err := layoutPositions([][]types.ButtonLayoutItem{
		{{ID: "a", PositionX: intPtr(7), PositionY: intPtr(99)}},
	}); err != nil {
		t.Fatalf("célula no teto recusada: %v", err)
	}
}

// Template: célula duplicada e posição fora da grade recusadas.
func TestTemplateButtonDuplicateCell(t *testing.T) {
	db, _, _ := setupAdminPanelTest(t)
	ctx := context.Background()
	repo := repositories.NewUserCaptionTemplateRepository(db)
	svc := NewUserCaptionTemplateService(repo)
	tpl, err := svc.Create(ctx, 1, "promo", "legenda", "")
	if err != nil {
		t.Fatal(err)
	}
	input := types.UserCaptionTemplateButtonInput{
		ButtonID: "b1", NameButton: "Site", ButtonURL: "https://example.com",
		PositionX: 0, PositionY: 0, OwnerTemplateID: tpl.ID,
	}
	if _, err := svc.CreateButton(ctx, input); err != nil {
		t.Fatal(err)
	}
	input.ButtonID = "b2"
	if _, err := svc.CreateButton(ctx, input); err == nil {
		t.Fatal("célula duplicada aceita no template")
	}
	input.ButtonID = "b3"
	input.PositionX = 99
	if _, err := svc.CreateButton(ctx, input); err == nil {
		t.Fatal("posição fora da grade aceita no template")
	}
}

// Custom caption: grade do snapshot é preservada na troca.
func TestCustomCaptionSnapshotPreservesGrid(t *testing.T) {
	db, _, _ := setupAdminPanelTest(t)
	ctx := context.Background()
	ccRepo := repositories.NewCustomCaptionRepository(db)
	chanRepo := repositories.NewChannelRepository(db)
	svc := NewCustomCaptionService(ccRepo, chanRepo, nil)
	x1, y1 := 1, 0
	x2, y2 := 0, 1
	err := svc.ReplaceCustomCaptionsForChannel(ctx, -2001, []types.CustomCaptionSnapshot{{
		Code: "promo", Caption: "legenda",
		Buttons: []types.CaptionButtonSnapshot{
			{NameButton: "A", ButtonURL: "https://example.com/a", PositionX: &x1, PositionY: &y1},
			{NameButton: "B", ButtonURL: "https://example.com/b", PositionX: &x2, PositionY: &y2},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	var buttons []models.CustomCaptionButton
	if err := db.Order("name_button ASC").Find(&buttons).Error; err != nil {
		t.Fatal(err)
	}
	if len(buttons) != 2 || buttons[0].PositionX != 1 || buttons[0].PositionY != 0 ||
		buttons[1].PositionX != 0 || buttons[1].PositionY != 1 {
		t.Fatalf("grade não preservada: %+v", buttons)
	}
	// Célula duplicada no snapshot é recusada.
	err = svc.ReplaceCustomCaptionsForChannel(ctx, -2001, []types.CustomCaptionSnapshot{{
		Code: "promo", Caption: "legenda",
		Buttons: []types.CaptionButtonSnapshot{
			{NameButton: "A", ButtonURL: "https://example.com/a", PositionX: &x1, PositionY: &y1},
			{NameButton: "B", ButtonURL: "https://example.com/b", PositionX: &x1, PositionY: &y1},
		},
	}})
	if err == nil {
		t.Fatal("célula duplicada no snapshot aceita")
	}
}

// Emoji: concessão concorrente não estoura o teto.
func TestEmojiGrantLimitConcurrent(t *testing.T) {
	db, _, _ := setupAdminPanelTest(t)
	ctx := context.Background()
	repo := repositories.NewEmojiRepository(db)
	const limit = 5
	var wg sync.WaitGroup
	granted := make([]bool, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ok, err := repo.GrantAccessIfUnderLimit(ctx, 42, fmt.Sprintf("emoji-%d", i), limit)
			if err == nil {
				granted[i] = ok
			}
		}(i)
	}
	wg.Wait()
	total := 0
	for _, ok := range granted {
		if ok {
			total++
		}
	}
	if total != limit {
		t.Fatalf("concedidos = %d, quer teto %d", total, limit)
	}
	// Já concedido continua true mesmo no teto.
	for i, ok := range granted {
		if ok {
			again, err := repo.GrantAccessIfUnderLimit(ctx, 42, fmt.Sprintf("emoji-%d", i), limit)
			if err != nil || !again {
				t.Fatalf("re-concessão = %v err=%v, quer true", again, err)
			}
			break
		}
	}
}

// Alerta: lease expirado (crash na reserva) é reivindicável e
// confirm/release casam o timestamp truncado.
func TestAlertReserveCrashAndPrecision(t *testing.T) {
	_, repo, _ := setupAdminPanelTest(t)
	ctx := context.Background()
	now := time.Now().UTC()
	notBefore := now.Add(-24 * time.Hour)
	claimed, lease, err := repo.ReserveAlert(ctx, "resumo:2026-12-17:08:00", now, notBefore, 2*time.Minute)
	if err != nil || !claimed {
		t.Fatalf("reserva = %v err=%v", claimed, err)
	}
	// Outra instância durante o lease não reivindica.
	if claimed, _, _ := repo.ReserveAlert(ctx, "resumo:2026-12-17:08:00", now.Add(time.Minute), notBefore, 2*time.Minute); claimed {
		t.Fatal("reserva durante lease vivo aceita")
	}
	// Crash: lease expira sem confirm/release; próxima rodada
	// reivindica (antes o resumo do dia se perdia).
	claimed, lease2, err := repo.ReserveAlert(ctx, "resumo:2026-12-17:08:00", now.Add(3*time.Minute), notBefore, 2*time.Minute)
	if err != nil || !claimed {
		t.Fatalf("re-reserva após lease expirado = %v err=%v", claimed, err)
	}
	_ = lease
	// Confirm com nanossegundos extras casa o lease truncado.
	if err := repo.ConfirmAlert(ctx, "resumo:2026-12-17:08:00", lease2.Add(123*time.Nanosecond), now.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	// Confirmado dentro do cooldown: não reivindica de novo.
	if claimed, _, _ := repo.ReserveAlert(ctx, "resumo:2026-12-17:08:00", now.Add(4*time.Minute), notBefore, 2*time.Minute); claimed {
		t.Fatal("reserva após confirm dentro do cooldown aceita")
	}
	// Release devolve a chave para a próxima rodada.
	claimed, lease3, err := repo.ReserveAlert(ctx, "erros_seguidos:-1", now, now.Add(-time.Hour), 2*time.Minute)
	if err != nil || !claimed {
		t.Fatalf("reserva 2 = %v err=%v", claimed, err)
	}
	if err := repo.ReleaseAlert(ctx, "erros_seguidos:-1", lease3, now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if claimed, _, _ := repo.ReserveAlert(ctx, "erros_seguidos:-1", now.Add(time.Minute), now.Add(-time.Hour), 2*time.Minute); !claimed {
		t.Fatal("reserva após release recusada")
	}
}
