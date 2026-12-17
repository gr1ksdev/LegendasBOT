package services

import (
	"context"
	"testing"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/database/models"
)

// Semântica da fila (Gabriel, 2026-12-17): cada post envia de
// acordo com o horário agendado dele — vários no mesmo dia em
// horários diferentes, sem 1 por dia — e pausado é pulado sem
// travar os seguintes. Ordem entre ativos vencidos juntos é a
// posição; claim repetido não duplica.
func TestQueueEachPostAtItsOwnTimePausedSkipped(t *testing.T) {
	mr, svc, postRepo, chanRepo, db := setupSchedulerTest(t)
	defer mr.Close()
	ctx := context.Background()
	_ = chanRepo.CreateChannel(ctx, &models.Channel{ID: -1010, OwnerID: 1, Title: "Canal"})

	base := time.Now().Add(2 * time.Hour).Truncate(time.Second).UTC()
	times := []time.Time{base, base.Add(time.Hour), base.Add(2 * time.Hour)}
	posts := make([]*models.ScheduledPost, 0, 3)
	for i, at := range times {
		at := at
		p, err := svc.CreateScheduledPost(ctx, 1, -1010, `{"body":"q"}`, ScheduleOptions{
			ScheduleType: "queue", ScheduledAt: &at,
		})
		if err != nil {
			t.Fatalf("criar item %d: %v", i, err)
		}
		if !p.NextRunAt.Equal(at) {
			t.Fatalf("item %d next_run_at = %v, quer horário dele %v", i, p.NextRunAt, at)
		}
		posts = append(posts, p)
	}

	// Cabeça pausada não trava: vencidos os três, os ativos saem na
	// ordem de posição e o pausado fica.
	if err := svc.PauseScheduledPost(ctx, posts[0].ID, 1); err != nil {
		t.Fatal(err)
	}
	claimed, err := postRepo.ClaimDuePosts(ctx, base.Add(3*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(claimed) != 2 || claimed[0].ID != posts[1].ID || claimed[1].ID != posts[2].ID {
		t.Fatalf("claim = %v, quer itens 2 e 3 na ordem, pausado pulado", claimed)
	}
	// Sem duplicar: segunda varredura não pega nada.
	again, err := postRepo.ClaimDuePosts(ctx, base.Add(3*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(again) != 0 {
		t.Fatalf("claim repetido pegou %d, quer 0", len(again))
	}

	// Retomar o pausado vencido dispara no horário dele (já passou).
	if err := svc.ResumeScheduledPost(ctx, posts[0].ID, 1); err != nil {
		t.Fatal(err)
	}
	got, _ := postRepo.GetByID(ctx, posts[0].ID)
	if !got.NextRunAt.Equal(times[0]) {
		t.Fatalf("retomado next_run_at = %v, quer horário dele %v", got.NextRunAt, times[0])
	}
	if ok, err := postRepo.ClaimSingle(ctx, posts[0].ID, time.Now().Add(3*time.Hour)); err != nil || !ok {
		t.Fatalf("claim do retomado = %v err=%v, quer aceito", ok, err)
	}
	_ = db
}
