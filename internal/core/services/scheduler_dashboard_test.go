package services

import (
	"context"
	"testing"
	"time"

	coretypes "github.com/leirbagxis/FreddyBot/internal/core/types"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/utils"
	apperrors "github.com/leirbagxis/FreddyBot/pkg/errors"
)

func setupDashboardScheduler(t *testing.T) (*SchedulerService, context.Context) {
	t.Helper()
	mr, svc, _, chanRepo, _ := setupSchedulerTest(t)
	t.Cleanup(mr.Close)
	ctx := context.Background()
	if err := chanRepo.CreateChannel(ctx, &models.Channel{ID: -1001, OwnerID: 42, Title: "Canal"}); err != nil {
		t.Fatalf("create channel: %v", err)
	}
	return svc, ctx
}

func TestCreateScheduledPostOnceNoPassadoRecusado(t *testing.T) {
	svc, ctx := setupDashboardScheduler(t)
	past := time.Now().Add(-time.Hour)
	_, err := svc.CreateScheduledPost(ctx, 42, -1001, `{}`, ScheduleOptions{
		ScheduleType: "once", ScheduledAt: &past,
	})
	if err == nil {
		t.Fatal("horário passado deveria ser recusado")
	}
	if appErr, ok := err.(*apperrors.AppError); !ok || appErr.Code != 400 {
		t.Fatalf("esperava 400, veio %v", err)
	}
}

func TestCreateScheduledPostWeeklyRespeitaDiaDaSemana(t *testing.T) {
	svc, ctx := setupDashboardScheduler(t)
	// Daqui a 3 dias, às 23:59 de Brasília.
	target := time.Now().In(utils.BrazilTZ()).AddDate(0, 0, 3)
	weekday := int(target.Weekday())
	post, err := svc.CreateScheduledPost(ctx, 42, -1001, `{}`, ScheduleOptions{
		ScheduleType: "weekly", ScheduleTime: "23:59", ScheduleDays: []int{weekday},
	})
	if err != nil {
		t.Fatalf("create weekly: %v", err)
	}
	next := post.NextRunAt.In(utils.BrazilTZ())
	if int(next.Weekday()) != weekday || next.Format("15:04") != "23:59" {
		t.Fatalf("nextRunAt semanal errado: %s (weekday %d)", next, next.Weekday())
	}
	if !post.NextRunAt.After(time.Now()) {
		t.Fatalf("nextRunAt deveria ser futuro: %s", post.NextRunAt)
	}
}

func TestUpdateScheduleTimingTipos(t *testing.T) {
	svc, ctx := setupDashboardScheduler(t)
	future := time.Now().Add(2 * time.Hour)
	post, err := svc.CreateScheduledPost(ctx, 42, -1001, `{"kind":"dashboard_post","version":1,"text":"Oi"}`,
		ScheduleOptions{ScheduleType: "once", ScheduledAt: &future})
	if err != nil {
		t.Fatalf("create once: %v", err)
	}

	// once -> daily
	daily := "daily"
	scheduleTime := "09:30"
	if err := svc.UpdateScheduleTiming(ctx, post.ID, 42, ScheduleTimingEdit{
		ScheduleType: &daily, ScheduleTime: &scheduleTime,
	}); err != nil {
		t.Fatalf("editar para daily: %v", err)
	}
	updated, _ := svc.GetScheduleByID(ctx, post.ID)
	if updated.ScheduleType != "daily" || updated.ScheduleTime != "09:30" ||
		updated.NextRunAt.In(utils.BrazilTZ()).Format("15:04") != "09:30" {
		t.Fatalf("daily editado errado: %+v", updated)
	}

	// daily -> weekly num dia específico
	weekly := "weekly"
	if err := svc.UpdateScheduleTiming(ctx, post.ID, 42, ScheduleTimingEdit{
		ScheduleType: &weekly, ScheduleDays: []int{3},
	}); err != nil {
		t.Fatalf("editar para weekly: %v", err)
	}
	updated, _ = svc.GetScheduleByID(ctx, post.ID)
	if updated.ScheduleType != "weekly" || updated.ScheduleDays != "[3]" ||
		int(updated.NextRunAt.In(utils.BrazilTZ()).Weekday()) != 3 {
		t.Fatalf("weekly editado errado: %+v", updated)
	}

	// weekly -> interval com janela
	interval := "interval"
	intervalMin := 60
	windowStart, windowEnd := "08:00", "22:00"
	if err := svc.UpdateScheduleTiming(ctx, post.ID, 42, ScheduleTimingEdit{
		ScheduleType: &interval, IntervalMin: &intervalMin,
		WindowStart: &windowStart, WindowEnd: &windowEnd,
	}); err != nil {
		t.Fatalf("editar para interval: %v", err)
	}
	updated, _ = svc.GetScheduleByID(ctx, post.ID)
	if updated.ScheduleType != "interval" || updated.IntervalMin != 60 ||
		updated.WindowStart != "08:00" || updated.WindowEnd != "22:00" {
		t.Fatalf("interval editado errado: %+v", updated)
	}

	// interval -> once no passado: 400 e nada muda
	once := "once"
	past := time.Now().Add(-time.Hour)
	err = svc.UpdateScheduleTiming(ctx, post.ID, 42, ScheduleTimingEdit{
		ScheduleType: &once, ScheduledAt: &past,
	})
	if err == nil {
		t.Fatal("editar para once no passado deveria ser recusado")
	}
	updated, _ = svc.GetScheduleByID(ctx, post.ID)
	if updated.ScheduleType != "interval" {
		t.Fatalf("edição recusada não deveria mudar o tipo: %+v", updated)
	}

	// Posse: outro dono não edita nem exclui.
	if err := svc.UpdateScheduleTiming(ctx, post.ID, 7, ScheduleTimingEdit{
		ScheduleType: &daily, ScheduleTime: &scheduleTime,
	}); err != apperrors.ErrNotFound {
		t.Fatalf("não-dono editando deveria dar 404 (sem oráculo), veio %v", err)
	}
	if err := svc.DeleteScheduledPost(ctx, post.ID, 7); err != apperrors.ErrNotFound {
		t.Fatalf("não-dono excluindo deveria dar 404 (sem oráculo), veio %v", err)
	}
	if err := svc.PauseScheduledPost(ctx, "inexistente", 42); err != apperrors.ErrNotFound {
		t.Fatalf("inexistente deveria dar 404, veio %v", err)
	}
}

func TestSendScheduledPostSnapshotDashboard(t *testing.T) {
	svc, ctx := setupDashboardScheduler(t)
	var gotSnap coretypes.DashboardPostSnapshot
	svc.dashboardSendFn = func(_ context.Context, _ *models.ScheduledPost, snap coretypes.DashboardPostSnapshot) (int, error) {
		gotSnap = snap
		return 99, nil
	}
	future := time.Now().Add(time.Hour)
	post, err := svc.CreateScheduledPost(ctx, 42, -1001,
		`{"kind":"dashboard_post","version":1,"text":"Agendado","mediaFileId":"fid","mediaType":"photo"}`,
		ScheduleOptions{ScheduleType: "once", ScheduledAt: &future})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	svc.sendScheduledPost(ctx, post)
	if gotSnap.Text != "Agendado" || gotSnap.MediaFileID != "fid" {
		t.Fatalf("executor não recebeu o snapshot: %+v", gotSnap)
	}
	updated, _ := svc.GetScheduleByID(ctx, post.ID)
	if updated.Status != "sent" || updated.SentCount != 1 {
		t.Fatalf("post deveria estar enviado: %+v", updated)
	}
}
