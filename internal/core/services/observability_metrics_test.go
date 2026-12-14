package services

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/metrics"
)

func TestSchedulerExecutionFailureMetric(t *testing.T) {
	mr, svc, _, _, _ := setupSchedulerTest(t)
	defer mr.Close()
	post := &models.ScheduledPost{
		ID:           "metrics-fail-1",
		ChannelID:    100,
		PostData:     "{json-invalido",
		ScheduleType: "once",
		NextRunAt:    time.Now().Add(-2 * time.Minute),
		Status:       "processing",
	}
	svc.sendScheduledPost(context.Background(), post)
	out := metrics.Default.Render()
	for _, want := range []string{
		`scheduler_executions_total{result="failed",schedule_type="once"}`,
		`scheduler_delay_seconds_count{schedule_type="once"}`,
		`posts_total{result="failed",source="scheduler"}`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("saída sem %q", want)
		}
	}
}

func TestAutoDeleteExecutionPanicMetric(t *testing.T) {
	mr, svc, repo, _, _ := setupAutoDeleteTest(t)
	defer mr.Close()
	item := &models.AutoDeletePost{
		ChannelID: 100, MessageID: 1,
		DeleteAt: time.Now().Add(-time.Minute), Status: "processing",
	}
	if err := repo.Create(context.Background(), item); err != nil {
		t.Fatal(err)
	}
	// bot nil: DeleteMessage panica, recover registra result=panic.
	svc.deleteSinglePost(context.Background(), item)
	out := metrics.Default.Render()
	for _, want := range []string{
		`autodelete_executions_total{result="panic"}`,
		`autodelete_delay_seconds_count`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("saída sem %q", want)
		}
	}
}
