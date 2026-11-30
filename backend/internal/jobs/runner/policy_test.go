package runner

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hibiken/asynq"

	jobasynq "dragz-admin/backend/internal/jobs/asynq"
	"dragz-admin/backend/internal/metrics"
	"dragz-admin/backend/internal/store"
)

func TestDefaultQueuesPreferPlatform(t *testing.T) {
	queues := defaultQueues()
	if queues[jobasynq.PlatformQueue] != 6 || queues[jobasynq.DefaultQueue] != 3 {
		t.Fatalf("unexpected default queues: %+v", queues)
	}
}

func TestScheduledRegisterOptionsKeepTaskIDFirstAndUnique(t *testing.T) {
	opts := scheduledRegisterOptions(120)
	if len(opts) != 2 {
		t.Fatalf("expected task id and unique, got %d", len(opts))
	}
	if opts[0].Type() != asynq.TaskIDOpt || opts[0].Value() != "" {
		t.Fatalf("first option must be an empty task ID, got %s", opts[0])
	}
	window, ok := opts[1].Value().(time.Duration)
	if opts[1].Type() != asynq.UniqueOpt || !ok || window != 120*time.Second+time.Minute {
		t.Fatalf("unique window = %s", opts[1])
	}
}

func TestPlatformJobSkipsFairnessGate(t *testing.T) {
	gate := &recordingGate{ok: false}
	release, admitted := (&Runner{gate: gate}).admit(context.Background(), store.ScheduledJob{Handler: "outbox.publish"}, 1)
	if gate.calls != 0 || !admitted || release == nil {
		t.Fatalf("platform job must skip the gate, calls=%d admitted=%v", gate.calls, admitted)
	}
}

func TestTenantJobUsesFairnessGate(t *testing.T) {
	gate := &recordingGate{ok: false}
	_, admitted := (&Runner{gate: gate}).admit(context.Background(), store.ScheduledJob{Handler: "maintenance.cleanup_audit_logs"}, 7)
	if gate.calls != 1 || admitted {
		t.Fatalf("tenant job must consult the gate, calls=%d admitted=%v", gate.calls, admitted)
	}
}

func TestEpochChangeReconcilesOnce(t *testing.T) {
	epochs := &fakeEpoch{value: "4"}
	runner := &Runner{
		epoch:      epochs,
		lock:       fakeScheduleLock{checkErr: errors.New("should not check")},
		reconciler: NewReconciler(nil, nil, time.UTC),
		jobMetrics: metrics.NewJobRegistry(),
	}
	seen, err := runner.syncIfEpochChanged(context.Background(), 4)
	if err != nil || seen != 4 {
		t.Fatalf("unchanged epoch = %d, %v", seen, err)
	}

	epochs.value = "5"
	runner.lock = fakeScheduleLock{}
	seen, err = runner.syncIfEpochChanged(context.Background(), seen)
	if err != nil || seen != 5 {
		t.Fatalf("changed epoch = %d, %v", seen, err)
	}
}

func TestNonLeaderRequeuesSchedulerSync(t *testing.T) {
	enqueued := &fakeEnqueuer{}
	runner := &Runner{client: enqueued}
	if err := runner.handleSchedulerSync(context.Background(), nil); err != nil {
		t.Fatalf("requeue: %v", err)
	}
	if enqueued.task == nil || enqueued.task.Type() != jobasynq.TaskSchedulerSync {
		t.Fatalf("unexpected task: %+v", enqueued.task)
	}
	var sawQueue, sawID, sawDelay, sawRetry bool
	for _, opt := range enqueued.opts {
		switch opt.Type() {
		case asynq.QueueOpt:
			sawQueue = opt.Value() == jobasynq.DefaultQueue
		case asynq.TaskIDOpt:
			sawID = opt.Value() == jobasynq.SchedulerSyncTaskID
		case asynq.ProcessInOpt:
			sawDelay = opt.Value() == time.Second
		case asynq.MaxRetryOpt:
			sawRetry = opt.Value() == 0
		}
	}
	if !sawQueue || !sawID || !sawDelay || !sawRetry {
		t.Fatalf("requeue options = %v", enqueued.opts)
	}
}

func TestNonLeaderTreatsExistingReconcileAsSuccess(t *testing.T) {
	runner := &Runner{client: &fakeEnqueuer{err: asynq.ErrTaskIDConflict}}
	if err := runner.handleSchedulerSync(context.Background(), nil); err != nil {
		t.Fatalf("conflict should be ignored, got %v", err)
	}
}

func TestLeaderReconcilesWithoutRequeue(t *testing.T) {
	enqueued := &fakeEnqueuer{}
	runner := &Runner{
		client:     enqueued,
		lock:       fakeScheduleLock{},
		reconciler: NewReconciler(nil, nil, time.UTC),
		jobMetrics: metrics.NewJobRegistry(),
	}
	runner.leader.Store(true)
	if err := runner.handleSchedulerSync(context.Background(), nil); err != nil {
		t.Fatalf("leader reconcile: %v", err)
	}
	if enqueued.task != nil {
		t.Fatal("leader must reconcile in process")
	}
}

func TestOverlapSkipIsCounted(t *testing.T) {
	registry := metrics.NewJobRegistry()
	payload := []byte(`{"jobId":42,"tenantId":7,"triggerType":"scheduled"}`)
	noteSchedulerEnqueueError(registry, asynq.NewTask(jobasynq.TaskScheduledJob, payload), asynq.ErrDuplicateTask)
	var output strings.Builder
	if _, err := registry.WriteTo(&output); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "dragz_job_overlap_skipped_total 1") {
		t.Fatalf("missing overlap metric:\n%s", output.String())
	}
}

type recordingGate struct {
	calls int
	ok    bool
}

func (g *recordingGate) Acquire(context.Context, uint64) (func(), bool) {
	g.calls++
	return func() {}, g.ok
}

type fakeEpoch struct {
	value string
}

func (f *fakeEpoch) GetCtx(context.Context, string) (string, error) {
	return f.value, nil
}

type fakeEnqueuer struct {
	task *asynq.Task
	opts []asynq.Option
	err  error
}

func (f *fakeEnqueuer) Enqueue(task *asynq.Task, opts ...asynq.Option) (*asynq.TaskInfo, error) {
	f.task = task
	f.opts = append([]asynq.Option(nil), opts...)
	if f.err != nil {
		return nil, f.err
	}
	return &asynq.TaskInfo{ID: "requeued"}, nil
}

func (f *fakeEnqueuer) Close() error { return nil }
