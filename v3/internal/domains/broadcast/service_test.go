package broadcast

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

// --- fake store em memória ---

type fakeStore struct {
	jobs       map[string]*Job
	deliveries map[string][]*Delivery
	users      []Recipient
	channels   []Recipient
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		jobs:       map[string]*Job{},
		deliveries: map[string][]*Delivery{},
		users:      []Recipient{{Type: "user", ID: 1}, {Type: "user", ID: 2}},
		channels:   []Recipient{{Type: "channel", ID: -1001}},
	}
}

func (f *fakeStore) CreateJob(_ context.Context, job *Job, recipients []Recipient) error {
	cp := *job
	f.jobs[job.ID] = &cp
	for _, rec := range recipients {
		f.deliveries[job.ID] = append(f.deliveries[job.ID], &Delivery{
			ID:          fmt.Sprintf("%s:%s:%d", job.ID, rec.Type, rec.ID),
			BroadcastID: job.ID,
			TargetType:  rec.Type,
			TargetID:    rec.ID,
			Status:      DeliveryPending,
		})
	}
	return nil
}

func (f *fakeStore) GetJob(_ context.Context, id string) (*Job, error) {
	job := f.jobs[id]
	if job == nil {
		return nil, nil
	}
	cp := *job
	return &cp, nil
}

func (f *fakeStore) ListJobs(context.Context, int, int) ([]Job, error) {
	var out []Job
	for _, job := range f.jobs {
		out = append(out, *job)
	}
	return out, nil
}

func (f *fakeStore) CountJobs(context.Context) (int64, error) { return int64(len(f.jobs)), nil }

func (f *fakeStore) CancelJob(_ context.Context, id string) (bool, error) {
	job, ok := f.jobs[id]
	if !ok || (job.Status != StatusQueued && job.Status != StatusSending) {
		return false, nil
	}
	job.Status = StatusCanceled
	return true, nil
}

func (f *fakeStore) RetryFailed(_ context.Context, id string) (bool, error) {
	job, ok := f.jobs[id]
	if !ok {
		return false, nil
	}
	reset := 0
	for _, d := range f.deliveries[id] {
		if d.Status == DeliveryFailed {
			d.Status = DeliveryPending
			d.Attempts = 0
			reset++
		}
	}
	job.Failed -= reset
	job.Status = StatusSending
	return true, nil
}

func (f *fakeStore) ListDueJobs(_ context.Context, now time.Time, limit int) ([]Job, error) {
	var out []Job
	for _, job := range f.jobs {
		if (job.Status == StatusQueued && !job.SendAt.After(now)) || job.Status == StatusSending {
			out = append(out, *job)
			if len(out) == limit {
				break
			}
		}
	}
	return out, nil
}

func (f *fakeStore) MarkSending(_ context.Context, id string) (bool, error) {
	job, ok := f.jobs[id]
	if !ok || job.Status != StatusQueued {
		return false, nil
	}
	job.Status = StatusSending
	return true, nil
}

func (f *fakeStore) ListPendingDeliveries(_ context.Context, jobID string, limit int) ([]Delivery, error) {
	var out []Delivery
	for _, d := range f.deliveries[jobID] {
		if d.Status == DeliveryPending {
			out = append(out, *d)
			if len(out) == limit {
				break
			}
		}
	}
	return out, nil
}

func (f *fakeStore) findDelivery(jobID, deliveryID string) *Delivery {
	for _, d := range f.deliveries[jobID] {
		if d.ID == deliveryID {
			return d
		}
	}
	return nil
}

func (f *fakeStore) ClaimDelivery(_ context.Context, deliveryID string) (*Delivery, bool, error) {
	for _, list := range f.deliveries {
		for _, d := range list {
			if d.ID == deliveryID && d.Status == DeliveryPending {
				d.Status = DeliveryProcessing
				d.Attempts++
				cp := *d
				return &cp, true, nil
			}
		}
	}
	return nil, false, nil
}

func (f *fakeStore) completeIfDone(jobID string) {
	job := f.jobs[jobID]
	if job != nil && job.Status == StatusSending && job.Total > 0 && job.Sent+job.Failed+job.Skipped >= job.Total {
		job.Status = StatusDone
	}
}

func (f *fakeStore) MarkDeliverySent(_ context.Context, jobID, deliveryID string) error {
	d := f.findDelivery(jobID, deliveryID)
	if d != nil && d.Status == DeliveryProcessing {
		d.Status = DeliverySent
		f.jobs[jobID].Sent++
		f.completeIfDone(jobID)
	}
	return nil
}

func (f *fakeStore) MarkDeliveryRetry(_ context.Context, jobID, deliveryID, reason string) error {
	d := f.findDelivery(jobID, deliveryID)
	if d != nil && d.Status == DeliveryProcessing {
		d.Status = DeliveryPending
		d.Error = reason
	}
	return nil
}

func (f *fakeStore) MarkDeliveryFailed(_ context.Context, jobID, deliveryID, reason string) error {
	d := f.findDelivery(jobID, deliveryID)
	if d != nil && d.Status == DeliveryProcessing {
		d.Status = DeliveryFailed
		d.Error = reason
		f.jobs[jobID].Failed++
		f.completeIfDone(jobID)
	}
	return nil
}

func (f *fakeStore) MarkPendingSkipped(_ context.Context, jobID, _ string) error {
	n := 0
	for _, d := range f.deliveries[jobID] {
		if d.Status == DeliveryPending {
			d.Status = DeliverySkipped
			n++
		}
	}
	f.jobs[jobID].Skipped += n
	return nil
}

func (f *fakeStore) RecoverStale(context.Context, time.Time) (int, error) { return 0, nil }

func (f *fakeStore) CountRecipients(_ context.Context, audience string, targetID int64) (int, error) {
	recs, err := f.ListRecipients(context.Background(), audience, targetID)
	return len(recs), err
}

func (f *fakeStore) ListRecipients(_ context.Context, audience string, targetID int64) ([]Recipient, error) {
	switch audience {
	case AudienceUsers:
		return f.users, nil
	case AudienceChannels:
		return f.channels, nil
	case AudienceSingle:
		if targetID == 0 {
			return nil, ErrNoRecipients
		}
		typ := "user"
		if targetID < 0 {
			typ = "channel"
		}
		return []Recipient{{Type: typ, ID: targetID}}, nil
	default:
		return nil, ErrInvalidAudience
	}
}

// --- fake sender ---

type fakeSender struct {
	calls   map[int64]int
	failFor map[int64]error
}

func (f *fakeSender) Send(_ context.Context, _ string, targetID int64, _ Message) error {
	if f.calls == nil {
		f.calls = map[int64]int{}
	}
	f.calls[targetID]++
	if err, ok := f.failFor[targetID]; ok {
		return err
	}
	return nil
}

func newTestService(store *fakeStore, sender Sender) *Service {
	svc := NewService(store, sender)
	svc.SetRateLimit(100000, 100000)
	svc.SetNow(func() time.Time { return time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC) })
	return svc
}

func TestEnqueueAndPreview(t *testing.T) {
	ctx := context.Background()
	svc := newTestService(newFakeStore(), &fakeSender{})

	if n, err := svc.PreviewCount(ctx, AudienceUsers, 0); err != nil || n != 2 {
		t.Fatalf("preview = %d, %v", n, err)
	}
	if _, err := svc.PreviewCount(ctx, "invalida", 0); !errors.Is(err, ErrInvalidAudience) {
		t.Errorf("esperava ErrInvalidAudience, obteve %v", err)
	}

	job, err := svc.Enqueue(ctx, 99, JobInput{Audience: AudienceUsers, Message: Message{Text: "olá"}})
	if err != nil {
		t.Fatal(err)
	}
	if job.Total != 2 || job.Status != StatusQueued {
		t.Fatalf("job = %+v", job)
	}

	if _, err := svc.Enqueue(ctx, 99, JobInput{Audience: AudienceUsers, Message: Message{}}); !errors.Is(err, ErrEmptyMessage) {
		t.Errorf("esperava ErrEmptyMessage, obteve %v", err)
	}
	if _, err := svc.Enqueue(ctx, 99, JobInput{Audience: AudienceChannels, Message: Message{Text: "x"}}); err != nil {
		t.Error(err)
	}
	empty := newFakeStore()
	empty.users = nil
	svc2 := newTestService(empty, &fakeSender{})
	if _, err := svc2.Enqueue(ctx, 99, JobInput{Audience: AudienceUsers, Message: Message{Text: "x"}}); !errors.Is(err, ErrNoRecipients) {
		t.Errorf("esperava ErrNoRecipients, obteve %v", err)
	}
}

func TestProcessJobSuccessAndDone(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore()
	sender := &fakeSender{}
	svc := newTestService(store, sender)

	var done *Job
	svc.SetOnDone(func(j Job) { done = &j })

	job, err := svc.Enqueue(ctx, 99, JobInput{Audience: AudienceUsers, Message: Message{Text: "olá"}})
	if err != nil {
		t.Fatal(err)
	}

	svc.processJob(ctx, *job)

	final, _ := svc.Get(ctx, job.ID)
	if final.Status != StatusDone || final.Sent != 2 || final.Failed != 0 {
		t.Fatalf("final = %+v", final)
	}
	if done == nil || done.ID != job.ID {
		t.Fatal("onDone não foi chamado")
	}
}

func TestProcessJobRetriesThenSucceeds(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore()
	attempts := 0
	sender := &fakeSender{failFor: map[int64]error{}}
	// falha a primeira vez para o usuário 1
	flaky := &flakySender{failTarget: 1, failTimes: 1}
	_ = sender
	svc := newTestService(store, flaky)

	job, _ := svc.Enqueue(ctx, 99, JobInput{Audience: AudienceUsers, Message: Message{Text: "olá"}})
	svc.processJob(ctx, *job)

	final, _ := svc.Get(ctx, job.ID)
	if attempts > 0 {
		// apenas garante que o flaky foi exercitado via contadores do job
		_ = attempts
	}
	if final.Status != StatusDone || final.Sent != 2 {
		t.Fatalf("final = %+v", final)
	}
}

type flakySender struct {
	failTarget int64
	failTimes  int
	calls      map[int64]int
}

func (f *flakySender) Send(_ context.Context, _ string, targetID int64, _ Message) error {
	if f.calls == nil {
		f.calls = map[int64]int{}
	}
	f.calls[targetID]++
	if targetID == f.failTarget && f.calls[targetID] <= f.failTimes {
		return errors.New("temporary failure")
	}
	return nil
}

func TestProcessJobBlockedIsNotRetried(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore()
	sender := &fakeSender{failFor: map[int64]error{1: errors.New("403 Forbidden: bot was blocked by the user")}}
	svc := newTestService(store, sender)

	job, _ := svc.Enqueue(ctx, 99, JobInput{Audience: AudienceUsers, Message: Message{Text: "olá"}})
	svc.processJob(ctx, *job)

	final, _ := svc.Get(ctx, job.ID)
	if final.Status != StatusDone || final.Sent != 1 || final.Failed != 1 {
		t.Fatalf("final = %+v", final)
	}
	if sender.calls[1] != 1 {
		t.Errorf("blocked deveria tentar 1x, tentou %d", sender.calls[1])
	}
}

func TestCancelSkipsPending(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore()
	svc := newTestService(store, &fakeSender{})

	job, _ := svc.Enqueue(ctx, 99, JobInput{Audience: AudienceUsers, Message: Message{Text: "olá"}})
	_, _ = store.MarkSending(ctx, job.ID)
	if err := svc.Cancel(ctx, job.ID); err != nil {
		t.Fatal(err)
	}

	svc.processJob(ctx, *job)

	final, _ := svc.Get(ctx, job.ID)
	if final.Status != StatusCanceled || final.Skipped != 2 {
		t.Fatalf("final = %+v", final)
	}

	if err := svc.RetryFailed(ctx, job.ID); !errors.Is(err, ErrInvalidState) {
		t.Errorf("corrigir depois do cancelamento: %v", err)
	}
}

func TestGetNotFound(t *testing.T) {
	svc := newTestService(newFakeStore(), &fakeSender{})
	if _, err := svc.Get(context.Background(), "inexistente"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("esperava ErrNotFound, obteve %v", err)
	}
}
