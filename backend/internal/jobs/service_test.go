package jobs

import (
	"context"
	"errors"
	"testing"

	"github.com/hibiken/asynq"

	jobasynq "dragz-admin/backend/internal/jobs/asynq"
	"dragz-admin/backend/internal/store"
)

type fakeRepo struct {
	enabled bool
	job     store.ScheduledJob
	err     error
	running bool
}

func (f fakeRepo) FeatureEnabled(context.Context, string, bool) (bool, error) {
	return f.enabled, f.err
}

func (f fakeRepo) JobByID(context.Context, uint64) (store.ScheduledJob, error) {
	return f.job, f.err
}

func (f fakeRepo) HasRunningJobLog(context.Context, uint64) (bool, error) {
	return f.running, nil
}

type fakeClient struct {
	workers    int
	workersErr error
	enqueued   bool
	jobID      uint64
	trigger    string
	maxRetry   int
	timeout    int
	queue      string
	probed     string
}

func (f *fakeClient) EnqueueJob(_ context.Context, jobID uint64, triggerType string, maxRetry, timeoutSeconds int, queue string) (*asynq.TaskInfo, error) {
	f.enqueued, f.jobID, f.trigger, f.maxRetry, f.timeout, f.queue = true, jobID, triggerType, maxRetry, timeoutSeconds, queue
	return &asynq.TaskInfo{ID: "task-1"}, nil
}

func (f *fakeClient) RequestReconcile(context.Context) (*asynq.TaskInfo, error) { return nil, nil }
func (f *fakeClient) ActiveWorkers(queue string) (int, error) {
	f.probed = queue
	return f.workers, f.workersErr
}
func (f *fakeClient) QueueStats(name string) (*asynq.QueueInfo, error) {
	return &asynq.QueueInfo{Queue: name, Pending: 1, Active: 2, Retry: 0}, nil
}
func (f *fakeClient) Close() error { return nil }

func TestCanRun(t *testing.T) {
	enabled := store.ScheduledJob{Status: 1}
	disabled := store.ScheduledJob{Status: 0}
	for _, tt := range []struct {
		name    string
		job     store.ScheduledJob
		trigger string
		want    bool
	}{
		{"enabled scheduled", enabled, "scheduled", true},
		{"disabled scheduled", disabled, "scheduled", false},
		{"enabled manual", enabled, "manual", true},
		{"disabled manual", disabled, "manual", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := CanRun(tt.job, tt.trigger); got != tt.want {
				t.Fatalf("CanRun(%v, %q) = %v, want %v", tt.job.Status, tt.trigger, got, tt.want)
			}
		})
	}
}

func newTestService(repo fakeRepo, client *fakeClient) *Service {
	return &Service{repo: repo, client: client}
}

func TestStatusReportsWorkersAndQueueBacklog(t *testing.T) {
	service := newTestService(fakeRepo{}, &fakeClient{workers: 2})
	status := service.Status(context.Background())
	if !status.Available || status.Workers != 2 || len(status.Queues) != 1 {
		t.Fatalf("unexpected runtime status: %+v", status)
	}
	platform := status.Queues[0]
	if platform.Name != jobasynq.PlatformQueue || platform.Pending != 1 || platform.Active != 2 {
		t.Fatalf("unexpected platform queue: %+v", platform)
	}
}

func TestStatusFailsSoftWhenRedisIsUnavailable(t *testing.T) {
	service := newTestService(fakeRepo{}, &fakeClient{workersErr: errors.New("redis down")})
	status := service.Status(context.Background())
	if status.Available || status.Workers != 0 || len(status.Queues) != 0 {
		t.Fatalf("unexpected offline status: %+v", status)
	}
}

func TestRunNowFailsWhenFeatureDisabled(t *testing.T) {
	client := &fakeClient{workers: 1}
	service := newTestService(fakeRepo{enabled: false}, client)
	if _, err := service.RunNow(context.Background(), 1); err == nil {
		t.Fatal("expected error when scheduler feature is disabled")
	}
	if client.enqueued {
		t.Fatal("task must not be enqueued when feature is disabled")
	}
}

func TestRunNowFailsWithoutWorker(t *testing.T) {
	client := &fakeClient{workers: 0}
	service := newTestService(fakeRepo{enabled: true, job: store.ScheduledJob{ID: 7, Status: 1}}, client)
	_, err := service.RunNow(context.Background(), 7)
	if !errors.Is(err, ErrNoWorker) {
		t.Fatalf("expected ErrNoWorker, got %v", err)
	}
	if client.enqueued {
		t.Fatal("task must not be enqueued when no worker is running")
	}
}

func TestRunNowEnqueuesManualTask(t *testing.T) {
	client := &fakeClient{workers: 2}
	job := store.ScheduledJob{ID: 9, Status: 0, MaxRetries: 3, TimeoutSeconds: 120}
	service := newTestService(fakeRepo{enabled: true, job: job}, client)

	result, err := service.RunNow(context.Background(), 9)
	if err != nil {
		t.Fatalf("RunNow returned error: %v", err)
	}
	if !result.Submitted || result.JobID != 9 || result.TaskID != "task-1" {
		t.Fatalf("unexpected result: %+v", result)
	}
	if !client.enqueued || client.jobID != 9 || client.trigger != "manual" || client.maxRetry != 3 || client.timeout != 120 {
		t.Fatalf("unexpected enqueue args: %+v", client)
	}
	if client.queue != jobasynq.PlatformQueue || client.probed != jobasynq.PlatformQueue {
		t.Fatalf("manual job must use the platform queue, probed %q enqueued %q", client.probed, client.queue)
	}
}

func TestRunNowUsesPlatformQueue(t *testing.T) {
	client := &fakeClient{workers: 1}
	job := store.ScheduledJob{ID: 4, Status: 1, Handler: "outbox.publish", MaxRetries: 1, TimeoutSeconds: 60}
	service := newTestService(fakeRepo{enabled: true, job: job}, client)
	if _, err := service.RunNow(context.Background(), 4); err != nil {
		t.Fatalf("RunNow returned error: %v", err)
	}
	if client.queue != jobasynq.PlatformQueue || client.probed != jobasynq.PlatformQueue {
		t.Fatalf("platform job queue = probed %q enqueued %q", client.probed, client.queue)
	}
}

func TestRunNowRejectsWhenAlreadyRunning(t *testing.T) {
	client := &fakeClient{workers: 1}
	service := newTestService(fakeRepo{
		enabled: true, job: store.ScheduledJob{ID: 1, Status: 1}, running: true,
	}, client)
	_, err := service.RunNow(context.Background(), 1)
	if !errors.Is(err, ErrJobRunning) {
		t.Fatalf("expected ErrJobRunning, got %v", err)
	}
	if client.enqueued {
		t.Fatal("task must not be enqueued while a previous run is unfinished")
	}
}

func TestRunNowPropagatesWorkerProbeError(t *testing.T) {
	client := &fakeClient{workersErr: errors.New("probe failed")}
	service := newTestService(fakeRepo{enabled: true, job: store.ScheduledJob{ID: 1, Status: 1}}, client)
	if _, err := service.RunNow(context.Background(), 1); err == nil {
		t.Fatal("expected probe error")
	}
}
