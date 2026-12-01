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
	"dragz-admin/backend/internal/jobs"
	jobasynq "dragz-admin/backend/internal/jobs/asynq"
	"dragz-admin/backend/internal/metrics"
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
	client     taskEnqueuer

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

// taskEnqueuer is the subset of *asynq.Client the runner uses to requeue sync work.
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
		jobasynq.PlatformQueue: 10,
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
	location, err := c.SchedulerLocation()
	if err != nil {
		return nil, err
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
	cache, err := redisstore.NewRedis(c.Redis)
	if err != nil {
		return nil, fmt.Errorf("connect redis for scheduler epoch: %w", err)
	}
	r := &Runner{
		server:      server,
		scheduler:   scheduler,
		reconciler:  NewReconciler(repo, scheduler, location, jobMetrics),
		mux:         asynq.NewServeMux(),
		executor:    executor,
		repo:        repo,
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

// staleRunGrace is the extra window past a job's own timeout before the
// reaper marks an unfinished attempt row as failed. A worker that died
// mid-run can no longer be writing the row by then; the same grace covers
// the lease buffer asynq gets for its own timeout.
const staleRunGrace = time.Minute

// reapStaleJobLogs closes the attempt rows a crashed worker left open, so
// they stop showing as "running" and stop blocking future manual runs.
// ReapStaleJobLogs scopes its own session; the runner context carries no tenant.
func (r *Runner) reapStaleJobLogs(ctx context.Context) {
	affected, err := r.repo.ReapStaleJobLogs(ctx, staleRunGrace)
	if err != nil {
		logx.Errorw("reap stale job logs failed", logx.Field("error", err.Error()))
		return
	}
	if affected > 0 {
		logx.Infow("reaped stale job logs", logx.Field("count", affected))
	}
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
			r.reapStaleJobLogs(ctx)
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
		asynq.Queue(jobasynq.PlatformQueue),
		asynq.ProcessIn(time.Second),
		asynq.TaskID(jobasynq.SchedulerSyncTaskID),
		asynq.MaxRetry(0),
	)
	if err == nil || errors.Is(err, asynq.ErrTaskIDConflict) || errors.Is(err, asynq.ErrDuplicateTask) {
		return nil
	}
	return err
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
	job, err := r.repo.JobByID(ctx, payload.JobID)
	if err != nil {
		return err
	}
	if !jobs.CanRun(job, payload.TriggerType) {
		return nil
	}
	// L jobs are registered as a 28-31 window because asynq's scheduler cannot
	// parse L; drop the probe days so only the real last day executes. A manual
	// run deliberately bypasses this and always executes.
	if payload.TriggerType == "scheduled" &&
		jobs.RequiresLastDay(job.CronExpression) &&
		!jobs.IsLastDayOfMonth(time.Now().In(r.location)) {
		return nil
	}
	attempt := 1
	if retryCount, ok := asynq.GetRetryCount(ctx); ok {
		attempt = retryCount + 1
	}
	started := time.Now()
	r.jobMetrics.JobInFlight(1)
	defer r.jobMetrics.JobInFlight(-1)
	result, runErr := r.executor.ExecuteOnce(ctx, job, payload.TriggerType, attempt)
	r.jobMetrics.ObserveJob(job.Handler, payload.TriggerType, runErr == nil, time.Since(started))
	if runErr != nil {
		return errors.New(result.Error)
	}
	return nil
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
		)
		registry.ObserveOverlapSkip()
		return
	}
	logx.Errorw("scheduler enqueue failed", logx.Field("error", err.Error()))
}
