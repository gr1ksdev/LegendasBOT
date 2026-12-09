package scheduling

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeRepo struct {
	jobs        map[string]*Job
	claimed     map[string]bool
	sent        []string
	failed      []string
	rescheduled map[string]time.Time
}

func newFakeRepo(jobs ...Job) *fakeRepo {
	f := &fakeRepo{jobs: map[string]*Job{}, claimed: map[string]bool{}, rescheduled: map[string]time.Time{}}
	for i := range jobs {
		job := jobs[i]
		f.jobs[job.ID] = &job
	}
	return f
}

func (f *fakeRepo) Claim(_ context.Context, id string, _ time.Time) (*Job, bool, error) {
	job, ok := f.jobs[id]
	if !ok || f.claimed[id] {
		return nil, false, nil
	}
	f.claimed[id] = true
	cp := *job
	return &cp, true, nil
}

func (f *fakeRepo) MarkSent(_ context.Context, id string, _ time.Time) error {
	f.sent = append(f.sent, id)
	return nil
}

func (f *fakeRepo) Reschedule(_ context.Context, id string, next time.Time) error {
	f.rescheduled[id] = next
	return nil
}

func (f *fakeRepo) MarkFailed(_ context.Context, id, _ string) error {
	f.failed = append(f.failed, id)
	return nil
}

func (f *fakeRepo) RecoverStale(context.Context, time.Time) (int, error) { return 0, nil }

func (f *fakeRepo) ListPending(context.Context) ([]Job, error) {
	var out []Job
	for _, job := range f.jobs {
		if !f.claimed[job.ID] {
			out = append(out, *job)
		}
	}
	return out, nil
}

type fakeSender struct {
	failIDs map[string]bool
	sent    []Job
}

func (f *fakeSender) Send(_ context.Context, job Job) error {
	if f.failIDs[job.ID] {
		return errors.New("falha no envio")
	}
	f.sent = append(f.sent, job)
	return nil
}

func TestProcessDue(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

	repo := newFakeRepo(
		Job{ID: "due", ChannelID: 1, ScheduleType: "daily", NextRunAt: now.Add(-time.Hour)},
		Job{ID: "future", ChannelID: 2, ScheduleType: "daily", NextRunAt: now.Add(time.Hour)},
		Job{ID: "fails", ChannelID: 3, ScheduleType: "once", NextRunAt: now.Add(-time.Minute)},
		Job{ID: "claimed", ChannelID: 4, ScheduleType: "once", NextRunAt: now.Add(-time.Minute)},
	)
	repo.claimed["claimed"] = true // já processado por outro worker

	queue := NewMemoryQueue()
	ctx := context.Background()
	for _, id := range []string{"due", "future", "fails", "claimed"} {
		_ = queue.Add(ctx, id, repo.jobs[id].NextRunAt)
	}

	sender := &fakeSender{failIDs: map[string]bool{"fails": true}}
	svc := NewService(repo, queue, sender)
	svc.SetNow(func() time.Time { return now })

	processed, err := svc.ProcessDue(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if processed != 1 {
		t.Fatalf("processed = %d, quer 1 (só o due)", processed)
	}
	if len(sender.sent) != 1 || sender.sent[0].ID != "due" {
		t.Fatalf("sent = %+v", sender.sent)
	}
	if _, ok := repo.rescheduled["due"]; !ok {
		t.Error("due deveria ter sido reagendado")
	}
	if len(repo.failed) != 1 || repo.failed[0] != "fails" {
		t.Errorf("failed = %+v", repo.failed)
	}

	size, _ := queue.Size(ctx)
	if size != 2 { // future + due reagendado
		t.Errorf("queue size = %d, quer 2", size)
	}
}

func TestRebuild(t *testing.T) {
	now := time.Now()
	repo := newFakeRepo(
		Job{ID: "a", NextRunAt: now.Add(-time.Hour)},
		Job{ID: "b", NextRunAt: now.Add(time.Hour)},
	)
	queue := NewMemoryQueue()
	ctx := context.Background()

	_ = queue.Add(ctx, "stale", now)
	svc := NewService(repo, queue, &fakeSender{})

	if err := svc.Rebuild(ctx); err != nil {
		t.Fatal(err)
	}

	size, _ := queue.Size(ctx)
	if size != 2 {
		t.Errorf("queue size = %d, quer 2", size)
	}
	due, _ := queue.Due(ctx, now, 10)
	if len(due) != 1 || due[0] != "a" {
		t.Errorf("due = %v, quer [a]", due)
	}
}
