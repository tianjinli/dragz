// Package runner implements jobs-runner: an asynq server, an asynq scheduler
// and the reconciler that keeps them in step with the job table.
package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/hibiken/asynq"
	"github.com/zeromicro/go-zero/core/logx"
	redisstore "github.com/zeromicro/go-zero/core/stores/redis"

	"dragz-admin/backend/internal/config"
	"dragz-admin/backend/internal/fairgate"
	"dragz-admin/backend/internal/jobs"
	jobasynq "dragz-admin/backend/internal/jobs/asynq"
	"dragz-admin/backend/internal/metrics"
	"dragz-admin/backend/internal/pkg/ctxkey"
	"dragz-admin/backend/internal/store"
)

// Runner is the jobs-runner process: an asynq server, an asynq scheduler and the reconciler that keeps the two in step with the database.
type Runner struct {
	server     *asynq.Server
	scheduler  *asynq.Scheduler
	reconciler *Reconciler
	mux        *asynq.ServeMux
	executor   *jobs.Executor
	repo       *store.AuthRepository
	// gate bounds one tenant's concurrent scheduled runs. It is what makes the
	// scheduler fair across tenants: a tenant that enqueues a slow job at :00
	// cannot occupy every worker and delay everyone else.
	gate tenantGate
	// client re-enqueues a job that the gate turned away. The original task
	// completes successfully, so asynq's retry budget is untouched.
	client taskEnqueuer

	db          *store.DB
	cache       *redisstore.Redis
	epoch       schedulerEpoch
	lock        scheduleLock
	location    *time.Location
	inspector   queueInspector
	httpMetrics *metrics.Registry
	jobMetrics  *metrics.JobRegistry
	running     atomic.Bool
	leader      atomic.Bool
}

// tenantGate is the per-tenant admission check. *fairgate.Gate implements it.
type tenantGate interface {
	Acquire(ctx context.Context, tenantID uint64) (release func(), ok bool)
}

// taskEnqueuer is the subset of *asynq.Client the runner uses to put a task back.
type taskEnqueuer interface {
	Enqueue(task *asynq.Task, opts ...asynq.Option) (*asynq.TaskInfo, error)
	Close() error
}

// schedulerEpoch is the Redis counter the API increments after a job change.
type schedulerEpoch interface {
	GetCtx(ctx context.Context, key string) (string, error)
}

func defaultQueues() map[string]int {
	return map[string]int{
		jobasynq.PlatformQueue: 6,
		jobasynq.DefaultQueue:  3,
	}
}

// NewRunner builds the server, the scheduler and the handler mux. Configuration defaults are applied here so an empty asynq block still yields a working runner.
func NewRunner(c config.Config, repo *store.AuthRepository, executor *jobs.Executor, db *store.DB) (*Runner, error) {
	if db == nil {
		return nil, fmt.Errorf("jobs-runner database is required")
	}
	redisOpt := jobasynq.RedisOpt(c.Redis)
	concurrency := c.Asynq.Concurrency
	if concurrency <= 0 {
		concurrency = 10
	}
	queues := c.Asynq.Queues
	if len(queues) == 0 {
		queues = defaultQueues()
	}
	shutdown := time.Duration(c.Asynq.ShutdownTimeoutSeconds) * time.Second
	if shutdown <= 0 {
		shutdown = 60 * time.Second
	}
	server := asynq.NewServer(redisOpt, asynq.Config{
		Concurrency:     concurrency,
		Queues:          queues,
		ShutdownTimeout: shutdown,
	})
	location := time.Local
	if name := strings.TrimSpace(c.Asynq.Location); name != "" {
		loaded, err := time.LoadLocation(name)
		if err != nil {
			return nil, fmt.Errorf("load scheduler timezone %q: %w", name, err)
		}
		location = loaded
	}
	jobMetrics := metrics.NewJobRegistry()
	scheduler := asynq.NewScheduler(redisOpt, &asynq.SchedulerOpts{
		Location: location,
		PreEnqueueFunc: func(task *asynq.Task, opts []asynq.Option) {
			if len(opts) == 0 {
				return
			}
			if taskID, ok := scheduledTaskID(task, time.Now()); ok {
				opts[0] = asynq.TaskID(taskID)
			}
		},
		EnqueueErrorHandler: func(task *asynq.Task, _ []asynq.Option, err error) {
			noteSchedulerEnqueueError(jobMetrics, task, err)
		},
	})
	// The gate shares the Redis instance asynq already uses. A second pool is
	// cheap compared with the cost of a tenant starving the queue, and keeping
	// it here means the runner owns its own lifecycle.
	cache, err := redisstore.NewRedis(c.Redis)
	if err != nil {
		return nil, fmt.Errorf("connect redis for the fairness gate: %w", err)
	}
	gate := fairgate.New(cache, c.Asynq.PerTenantConcurrency, time.Hour)
	r := &Runner{
		server:      server,
		scheduler:   scheduler,
		reconciler:  NewReconciler(repo, scheduler, location),
		mux:         asynq.NewServeMux(),
		executor:    executor,
		repo:        repo,
		gate:        gate,
		client:      asynq.NewClient(redisOpt),
		db:          db,
		cache:       cache,
		lock:        newPostgresScheduleLock(db.DB),
		location:    location,
		epoch:       cache,
		inspector:   asynq.NewInspector(redisOpt),
		httpMetrics: metrics.New(),
		jobMetrics:  jobMetrics,
	}
	r.mux.HandleFunc(jobasynq.TaskScheduledJob, r.handleScheduledJob)
	r.mux.HandleFunc(jobasynq.TaskSchedulerSync, r.handleSchedulerSync)
	return r, nil
}

func scheduledTaskID(task *asynq.Task, now time.Time) (string, bool) {
	if task == nil || task.Type() != jobasynq.TaskScheduledJob {
		return "", false
	}
	var payload jobasynq.JobPayload
	if json.Unmarshal(task.Payload(), &payload) != nil || payload.TriggerType != "scheduled" {
		return "", false
	}
	return jobasynq.ScheduledTaskID(payload.JobID, now), true
}

// Run starts every instance as a worker, but only the advisory-lock owner runs
// the cron scheduler. It blocks until cancellation or a component failure.
func (r *Runner) Run(ctx context.Context) error {
	r.running.Store(true)
	defer func() {
		r.running.Store(false)
		r.scheduler.Shutdown()
		r.leader.Store(false)
		r.jobMetrics.SetLeader(false)
		if r.lock != nil {
			_ = r.lock.Release()
		}
		r.server.Shutdown()
		if r.client != nil {
			_ = r.client.Close()
		}
		if r.inspector != nil {
			_ = r.inspector.Close()
		}
	}()
	errCh := make(chan error, 3)
	go func() {
		if err := r.runScheduler(ctx); err != nil && ctx.Err() == nil {
			errCh <- fmt.Errorf("scheduler stopped: %w", err)
		}
	}()
	go func() {
		if err := r.server.Run(r.mux); err != nil && !errors.Is(err, asynq.ErrServerClosed) {
			errCh <- fmt.Errorf("worker stopped: %w", err)
		}
	}()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-errCh:
		return err
	}
}

var errSchedulerLeadershipLost = errors.New("scheduler leadership lock was lost")

func (r *Runner) runScheduler(ctx context.Context) error {
	if err := r.lock.Acquire(ctx); err != nil {
		return err
	}
	r.leader.Store(true)
	r.jobMetrics.SetLeader(true)
	defer func() {
		r.scheduler.Shutdown()
		r.leader.Store(false)
		r.jobMetrics.SetLeader(false)
		_ = r.lock.Release()
	}()
	if err := r.reconcileScheduler(ctx); err != nil {
		return err
	}
	seen, err := r.readSchedulerEpoch(ctx)
	if err != nil {
		logx.Errorw("read scheduler epoch failed", logx.Field("error", err.Error()))
		seen = 0
	}
	reconcileErr := make(chan error, 1)
	schedulerErr := make(chan error, 1)
	go r.reconcileLoop(ctx, seen, reconcileErr)
	go func() { schedulerErr <- r.scheduler.Run() }()
	select {
	case <-ctx.Done():
		return nil
	case err := <-reconcileErr:
		return err
	case err := <-schedulerErr:
		return err
	}
}

func (r *Runner) readSchedulerEpoch(ctx context.Context) (int64, error) {
	if r == nil || r.epoch == nil {
		return 0, nil
	}
	value, err := r.epoch.GetCtx(ctx, jobasynq.SchedulerEpochKey)
	if err != nil || strings.TrimSpace(value) == "" {
		return 0, err
	}
	return strconv.ParseInt(strings.TrimSpace(value), 10, 64)
}

// syncIfEpochChanged reconciles when the API has bumped the scheduler counter
// since the leader last looked. An unchanged counter does not touch the database.
func (r *Runner) syncIfEpochChanged(ctx context.Context, seen int64) (int64, error) {
	current, err := r.readSchedulerEpoch(ctx)
	if err != nil {
		return seen, err
	}
	if current == seen {
		return seen, nil
	}
	if err := r.reconcileScheduler(ctx); err != nil {
		return seen, err
	}
	return current, nil
}

func (r *Runner) reconcileScheduler(ctx context.Context) error {
	if err := r.lock.Check(ctx); err != nil {
		return fmt.Errorf("%w: %v", errSchedulerLeadershipLost, err)
	}
	err := r.reconciler.SyncAll(ctx)
	r.jobMetrics.ObserveReconcile(err == nil)
	return err
}

func (r *Runner) reconcileLoop(ctx context.Context, seen int64, failed chan<- error) {
	epochTick := time.NewTicker(2 * time.Second)
	fullTick := time.NewTicker(60 * time.Second)
	defer epochTick.Stop()
	defer fullTick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-epochTick.C:
			next, err := r.syncIfEpochChanged(ctx, seen)
			if err != nil {
				logx.Errorw("scheduled job reconcile failed", logx.Field("error", err.Error()))
				if errors.Is(err, errSchedulerLeadershipLost) {
					failed <- err
					return
				}
				continue
			}
			seen = next
		case <-fullTick.C:
			if err := r.reconcileScheduler(ctx); err != nil {
				logx.Errorw("scheduled job reconcile failed", logx.Field("error", err.Error()))
				if errors.Is(err, errSchedulerLeadershipLost) {
					failed <- err
					return
				}
				continue
			}
			if current, err := r.readSchedulerEpoch(ctx); err == nil {
				seen = current
			}
		}
	}
}

func (r *Runner) handleSchedulerSync(ctx context.Context, _ *asynq.Task) error {
	if !r.leader.Load() {
		return r.requeueSchedulerSync()
	}
	return r.reconcileScheduler(ctx)
}

// requeueSchedulerSync hands a reconcile task to the leader. A follower that
// acked it would drop the CRUD signal until the next full reconcile.
func (r *Runner) requeueSchedulerSync() error {
	if r == nil || r.client == nil {
		return fmt.Errorf("asynq client is not initialized")
	}
	_, err := r.client.Enqueue(
		asynq.NewTask(jobasynq.TaskSchedulerSync, nil),
		asynq.Queue(jobasynq.DefaultQueue),
		asynq.ProcessIn(time.Second),
		asynq.TaskID(jobasynq.SchedulerSyncTaskID),
		asynq.MaxRetry(0),
	)
	if err == nil || errors.Is(err, asynq.ErrTaskIDConflict) || errors.Is(err, asynq.ErrDuplicateTask) {
		return nil
	}
	return err
}

// maxDeferrals bounds how long a job may keep waiting for a tenant slot.
// Fifteen deferrals at ~30s is roughly eight minutes; a tenant that is still
// saturated after that is better served by a logged skip than by an unbounded
// re-enqueue loop.
const maxDeferrals = 15

// deferralDelay spreads retries so N deferred jobs do not all wake at once.
func deferralDelay(attempt int) time.Duration {
	base := 20 * time.Second
	if attempt > 1 {
		base += time.Duration(attempt) * 5 * time.Second
	}
	if base > 2*time.Minute {
		base = 2 * time.Minute
	}
	return base
}

func (r *Runner) handleScheduledJob(ctx context.Context, task *asynq.Task) error {
	var payload jobasynq.JobPayload
	if err := json.Unmarshal(task.Payload(), &payload); err != nil {
		return err
	}
	if payload.TriggerType == "" {
		payload.TriggerType = "scheduled"
	}
	enabled, err := r.repo.FeatureEnabled(ctx, "feature.scheduler.enabled", true)
	if err != nil {
		return err
	}
	if !enabled {
		return nil
	}
	// The runner is not inside one tenant. Bypass is required to load the job
	// row; the handler sets the tenant itself when a row carries one.
	job, err := r.repo.JobByID(ctxkey.WithRLSBypass(ctx, true), payload.JobID)
	if err != nil {
		return err
	}
	if !jobs.CanRun(job, payload.TriggerType) {
		return nil
	}
	// Admission control per tenant. Platform handlers scan every tenant, so
	// they do not take a slot. A tenant run that cannot take a slot is put
	// back with a delay: the alternative is that one tenant's long job delays
	// every other tenant's cron for as long as it runs.
	release, admitted := r.admit(ctx, job, payload.TenantID)
	if !admitted {
		r.jobMetrics.ObserveDeferred()
		if payload.Deferred >= maxDeferrals {
			logx.Errorw("scheduled job skipped: tenant is at its concurrency limit",
				logx.Field("jobId", payload.JobID), logx.Field("tenantId", payload.TenantID))
			return nil
		}
		payload.Deferred++
		body, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		opts := []asynq.Option{
			asynq.Queue(jobs.QueueFor(job.Handler)),
			asynq.ProcessIn(deferralDelay(payload.Deferred)),
			asynq.MaxRetry(job.MaxRetries),
			asynq.Timeout(time.Duration(job.TimeoutSeconds) * time.Second),
		}
		if taskID, ok := asynq.GetTaskID(ctx); ok {
			opts = append(opts, asynq.TaskID(fmt.Sprintf("%s:defer:%d", taskID, payload.Deferred)))
		}
		_, err = r.client.Enqueue(asynq.NewTask(jobasynq.TaskScheduledJob, body), opts...)
		return err
	}
	defer release()
	attempt := 1
	if retryCount, ok := asynq.GetRetryCount(ctx); ok {
		attempt = retryCount + 1
	}
	runCtx := ctx
	if payload.TenantID != 0 {
		runCtx = ctxkey.WithTenantID(ctx, payload.TenantID)
	}
	started := time.Now()
	r.jobMetrics.JobInFlight(1)
	defer r.jobMetrics.JobInFlight(-1)
	result, runErr := r.executor.ExecuteOnce(runCtx, job, payload.TriggerType, attempt)
	r.jobMetrics.ObserveJob(job.Handler, payload.TriggerType, runErr == nil, time.Since(started))
	if runErr != nil {
		return errors.New(result.Error)
	}
	return nil
}

// admit takes one tenant slot. Platform handlers skip the gate so a busy
// tenant cannot postpone outbox delivery, billing, or purge.
func (r *Runner) admit(ctx context.Context, job store.ScheduledJob, tenantID uint64) (func(), bool) {
	if jobs.IsPlatformHandler(job.Handler) || r == nil || r.gate == nil {
		return func() {}, true
	}
	return r.gate.Acquire(ctx, tenantID)
}

func noteSchedulerEnqueueError(registry *metrics.JobRegistry, task *asynq.Task, err error) {
	if err == nil {
		return
	}
	if errors.Is(err, asynq.ErrDuplicateTask) {
		var payload jobasynq.JobPayload
		if task != nil {
			_ = json.Unmarshal(task.Payload(), &payload)
		}
		logx.Infow("scheduled job skipped: previous run still active",
			logx.Field("jobId", payload.JobID),
			logx.Field("tenantId", payload.TenantID),
		)
		registry.ObserveOverlapSkip()
		return
	}
	logx.Errorw("scheduler enqueue failed", logx.Field("error", err.Error()))
}
