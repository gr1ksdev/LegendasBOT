package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/utils"
	apperrors "github.com/leirbagxis/FreddyBot/pkg/errors"
)

func errCode(err error) int {
	var appErr *apperrors.AppError
	if errors.As(err, &appErr) {
		return appErr.Code
	}
	return 0
}

// Fila tem grupo estável, posição ocupada é 409, append entra no
// fim e cada item envia no horário agendado dele (sem guarda de
// cabeça; pausado é pulado).
func TestSchedulerQueueSemantics(t *testing.T) {
	mr, svc, postRepo, chanRepo, db := setupSchedulerTest(t)
	defer mr.Close()
	ctx := context.Background()
	_ = chanRepo.CreateChannel(ctx, &models.Channel{ID: -1001, OwnerID: 1, Title: "Canal"})

	start := time.Now().Add(time.Hour).Truncate(time.Second).UTC()
	head, err := svc.CreateScheduledPost(ctx, 1, -1001, `{"body":"1"}`, ScheduleOptions{
		ScheduleType: "queue", QueuePosition: 1, ScheduledAt: &start,
	})
	if err != nil {
		t.Fatalf("criar cabeça: %v", err)
	}
	if head.QueueGroupID != "queue_1_-1001" {
		t.Fatalf("grupo = %q, quer estável queue_1_-1001", head.QueueGroupID)
	}
	if !head.NextRunAt.Equal(start) {
		t.Fatalf("cabeça next_run_at = %v, quer %v (nunca na hora)", head.NextRunAt, start)
	}

	if _, err := svc.CreateScheduledPost(ctx, 1, -1001, `{"body":"dup"}`, ScheduleOptions{
		ScheduleType: "queue", QueuePosition: 1,
	}); errCode(err) != 409 {
		t.Fatalf("posição ocupada err = %v, quer 409", err)
	}

	second, err := svc.CreateScheduledPost(ctx, 1, -1001, `{"body":"2"}`, ScheduleOptions{
		ScheduleType: "queue",
	})
	if err != nil {
		t.Fatalf("append na fila: %v", err)
	}
	if second.QueuePosition != 2 || second.QueueGroupID != head.QueueGroupID {
		t.Fatalf("append = posição %d grupo %q, quer 2 no mesmo grupo", second.QueuePosition, second.QueueGroupID)
	}
	// Sem horário explícito o segundo ganha a próxima ocorrência do
	// slot dele, sem estimativa de +1 dia por posição.
	if second.NextRunAt.After(time.Now().Add(25 * time.Hour)) {
		t.Fatalf("segundo next_run_at = %v, quer próxima ocorrência do slot, sem +1 dia", second.NextRunAt)
	}

	// Horário do segundo vencido dispara no horário dele, mesmo com
	// a cabeça ainda futura (sem guarda de cabeça).
	past := time.Now().Add(-time.Minute)
	if err := db.Model(&models.ScheduledPost{}).Where("id = ?", second.ID).
		Update("next_run_at", past).Error; err != nil {
		t.Fatal(err)
	}
	if claimed, err := postRepo.ClaimSingle(ctx, second.ID, time.Now()); err != nil || !claimed {
		t.Fatalf("claim do segundo vencido = %v err=%v, quer aceito no horário dele", claimed, err)
	}
	// Claim repetido não duplica.
	if claimed, err := postRepo.ClaimSingle(ctx, second.ID, time.Now()); err != nil || claimed {
		t.Fatalf("claim repetido = %v err=%v, quer recusado", claimed, err)
	}
	if err := db.Model(&models.ScheduledPost{}).Where("id = ?", second.ID).
		Updates(map[string]interface{}{"status": "pending", "next_run_at": time.Now().Add(2 * time.Hour)}).Error; err != nil {
		t.Fatal(err)
	}
	// Cabeça ainda não vencida também não dispara (claim confere
	// next_run_at).
	if claimed, err := postRepo.ClaimSingle(ctx, head.ID, time.Now()); err != nil || claimed {
		t.Fatalf("claim da cabeça futura = %v err=%v, quer recusado", claimed, err)
	}

	// Cabeça enviada não mexe no horário do segundo.
	if err := db.Model(&models.ScheduledPost{}).Where("id = ?", head.ID).
		Updates(map[string]interface{}{"status": "processing", "next_run_at": past}).Error; err != nil {
		t.Fatal(err)
	}
	svc.sendFn = func(context.Context, *models.ScheduledPost, *cache.PostBuilderState) (int, error) {
		return 10, nil
	}
	headPost, _ := postRepo.GetByID(ctx, head.ID)
	svc.sendScheduledPost(ctx, headPost)

	gotHead, _ := postRepo.GetByID(ctx, head.ID)
	if gotHead.Status != "sent" || gotHead.SentCount != 1 {
		t.Fatalf("cabeça = %q sent %d, quer sent/1", gotHead.Status, gotHead.SentCount)
	}
	gotSecond, _ := postRepo.GetByID(ctx, second.ID)
	if gotSecond.Status != "pending" || !gotSecond.NextRunAt.After(time.Now()) {
		t.Fatalf("segundo = %q next %v, quer pending no horário dele", gotSecond.Status, gotSecond.NextRunAt)
	}
}

// A1 (PostBuilder): fila sem horário explícito não dispara na hora.
func TestSchedulerQueueWithoutTimeDoesNotFireNow(t *testing.T) {
	mr, svc, _, chanRepo, _ := setupSchedulerTest(t)
	defer mr.Close()
	ctx := context.Background()
	_ = chanRepo.CreateChannel(ctx, &models.Channel{ID: -1002, OwnerID: 1, Title: "Canal"})

	post, err := svc.CreateScheduledPost(ctx, 1, -1002, `{"body":"q"}`, ScheduleOptions{
		ScheduleType: "queue", QueuePosition: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if post.NextRunAt.Before(time.Now().Add(12 * time.Hour)) {
		t.Fatalf("next_run_at = %v, quer próximo slot diário (~amanhã), não imediato", post.NextRunAt)
	}
}

// A2: transições guardadas com 409.
func TestSchedulerTransitionGuards(t *testing.T) {
	mr, svc, _, chanRepo, db := setupSchedulerTest(t)
	defer mr.Close()
	ctx := context.Background()
	_ = chanRepo.CreateChannel(ctx, &models.Channel{ID: 100, OwnerID: 1, Title: "Canal"})

	post, err := svc.CreateScheduledPost(ctx, 1, 100, `{"body":"x"}`, ScheduleOptions{
		ScheduleType: "daily", ScheduleTime: "14:00",
	})
	if err != nil {
		t.Fatal(err)
	}
	setStatus := func(status string) {
		if err := db.Model(&models.ScheduledPost{}).Where("id = ?", post.ID).
			Update("status", status).Error; err != nil {
			t.Fatal(err)
		}
	}

	for _, status := range []string{"sent", "failed", "cancelled", "processing"} {
		setStatus(status)
		if err := svc.ResumeScheduledPost(ctx, post.ID, 1); errCode(err) != 409 {
			t.Fatalf("resume de %s err = %v, quer 409", status, err)
		}
	}
	setStatus("processing")
	if err := svc.PauseScheduledPost(ctx, post.ID, 1); errCode(err) != 409 {
		t.Fatalf("pause em processing err = %v, quer 409", err)
	}
	if err := svc.CancelScheduledPost(ctx, post.ID, 1); errCode(err) != 409 {
		t.Fatalf("cancel em processing err = %v, quer 409", err)
	}
	if err := svc.DeleteScheduledPost(ctx, post.ID, 1); errCode(err) != 409 {
		t.Fatalf("delete em processing err = %v, quer 409", err)
	}
	if err := svc.UpdateScheduleAutoDelete(ctx, post.ID, 1, 60); errCode(err) != 409 {
		t.Fatalf("editar em processing err = %v, quer 409", err)
	}

	setStatus("paused")
	if err := svc.ResumeScheduledPost(ctx, post.ID, 1); err != nil {
		t.Fatalf("resume de paused: %v", err)
	}
	if err := svc.CancelScheduledPost(ctx, post.ID, 1); err != nil {
		t.Fatalf("cancel de pending: %v", err)
	}
	if err := svc.CancelScheduledPost(ctx, post.ID, 1); err != nil {
		t.Fatalf("cancel idempotente: %v", err)
	}
}

// Médios: RepeatUntil barra o primeiro envio; AutoDeleteMin tem teto.
func TestSchedulerCreateValidations(t *testing.T) {
	mr, svc, _, chanRepo, _ := setupSchedulerTest(t)
	defer mr.Close()
	ctx := context.Background()
	_ = chanRepo.CreateChannel(ctx, &models.Channel{ID: 100, OwnerID: 1, Title: "Canal"})

	past := time.Now().Add(-time.Hour)
	if _, err := svc.CreateScheduledPost(ctx, 1, 100, `{}`, ScheduleOptions{
		ScheduleType: "daily", ScheduleTime: "14:00", RepeatUntil: &past,
	}); errCode(err) != 400 {
		t.Fatalf("repeatUntil no passado err = %v, quer 400", err)
	}
	if _, err := svc.CreateScheduledPost(ctx, 1, 100, `{}`, ScheduleOptions{
		ScheduleType: "daily", ScheduleTime: "14:00", AutoDeleteMin: MaxAutoDeleteMin + 1,
	}); errCode(err) != 400 {
		t.Fatalf("autoDeleteMin acima do teto err = %v, quer 400", err)
	}
	if _, err := svc.CreateScheduledPost(ctx, 1, 100, `{}`, ScheduleOptions{
		ScheduleType: "daily", ScheduleTime: "14:00", AutoDeleteMin: -5,
	}); errCode(err) != 400 {
		t.Fatalf("autoDeleteMin negativo err = %v, quer 400", err)
	}
}

// A3 + médio "pula dia": envio atrasado fecha a ocorrência e agenda
// a próxima numa escrita só, sem pular o slot de hoje.
func TestSchedulerDelayedDailyKeepsTodaySlot(t *testing.T) {
	mr, svc, postRepo, _, _ := setupSchedulerTest(t)
	defer mr.Close()
	ctx := context.Background()
	svc.sendFn = func(context.Context, *models.ScheduledPost, *cache.PostBuilderState) (int, error) {
		return 7, nil
	}

	slot := time.Now().In(utils.BrazilTZ()).Add(2 * time.Hour).Format("15:04")
	post := &models.ScheduledPost{
		ID: "daily-delayed", OwnerID: 1, ChannelID: 100,
		PostData: `{"body":"oi"}`, ScheduleType: "daily", ScheduleTime: slot,
		NextRunAt: time.Now().Add(-26 * time.Hour), Status: "processing",
	}
	if err := postRepo.Create(ctx, post); err != nil {
		t.Fatal(err)
	}
	svc.sendScheduledPost(ctx, post)

	got, _ := postRepo.GetByID(ctx, post.ID)
	want := nextDailyWeeklyRun(slot, nil, time.Now())
	if got.Status != "pending" || got.SentCount != 1 || !got.NextRunAt.Equal(want) {
		t.Fatalf("post = %q sent %d next %v, quer pending/1/%v (slot de hoje)",
			got.Status, got.SentCount, got.NextRunAt, want)
	}
}

// Resume de recorrente vencido vai para a próxima ocorrência, não
// dispara atrasado na hora.
func TestSchedulerResumeRecomputesNextRun(t *testing.T) {
	mr, svc, postRepo, chanRepo, db := setupSchedulerTest(t)
	defer mr.Close()
	ctx := context.Background()
	_ = chanRepo.CreateChannel(ctx, &models.Channel{ID: 100, OwnerID: 1, Title: "Canal"})

	post, err := svc.CreateScheduledPost(ctx, 1, 100, `{}`, ScheduleOptions{
		ScheduleType: "daily", ScheduleTime: "14:00",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.PauseScheduledPost(ctx, post.ID, 1); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&models.ScheduledPost{}).Where("id = ?", post.ID).
		Update("next_run_at", time.Now().Add(-48*time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.ResumeScheduledPost(ctx, post.ID, 1); err != nil {
		t.Fatal(err)
	}
	got, _ := postRepo.GetByID(ctx, post.ID)
	if got.Status != "pending" || !got.NextRunAt.After(time.Now()) {
		t.Fatalf("resume = %q next %v, quer pending com próxima ocorrência futura", got.Status, got.NextRunAt)
	}
}
