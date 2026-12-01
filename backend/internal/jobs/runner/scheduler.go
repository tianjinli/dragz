package runner

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/hibiken/asynq"
	"github.com/zeromicro/go-zero/core/logx"

	"dragz-admin/backend/internal/jobs"
	jobasynq "dragz-admin/backend/internal/jobs/asynq"
	"dragz-admin/backend/internal/metrics"
	"dragz-admin/backend/internal/store"
)

type scheduledEntry struct {
	cron    string
	entryID string
}

// Reconciler keeps the asynq scheduler in step with the job table. The table is the source of truth; the scheduler is a derived view, rebuilt from scratch on every sync.
//
// Entries are keyed by job id: it is the primary key and the only identity a
// job has. Renaming a job therefore leaves its schedule untouched.
type Reconciler struct {
	repo       *store.AuthRepository
	scheduler  *asynq.Scheduler
	location   *time.Location
	jobMetrics *metrics.JobRegistry
	mu         sync.Mutex
	entries    map[uint64]scheduledEntry // job id -> cron + asynq entryID
}

// NewReconciler builds a reconciler with an empty entry registry. jobMetrics
// may be nil (tests); a failed registration is the signal that a cron stops
// firing, so non-nil production registries should wire it in.
func NewReconciler(repo *store.AuthRepository, scheduler *asynq.Scheduler, location *time.Location, jobMetrics *metrics.JobRegistry) *Reconciler {
	return &Reconciler{
		repo:       repo,
		scheduler:  scheduler,
		location:   location,
		jobMetrics: jobMetrics,
		entries:    make(map[uint64]scheduledEntry),
	}
}

// SyncAll diffs the desired set of enabled jobs against the registered entries and applies the difference: an unchanged cron is left alone, a changed cron is re-registered, and a removed or disabled job is unregistered. When the scheduler feature is off, every entry is dropped.
func (r *Reconciler) SyncAll(ctx context.Context) error {
	if r == nil || r.scheduler == nil {
		return nil
	}
	enabled, err := r.repo.FeatureEnabled(ctx, "feature.scheduler.enabled", true)
	if err != nil {
		return err
	}
	jobs, err := r.repo.ListEnabledJobs(ctx)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	desired := make(map[uint64]store.ScheduledJob, len(jobs))
	for _, job := range jobs {
		desired[job.ID] = job
	}

	if !enabled {
		for key := range r.entries {
			r.unregisterLocked(key)
		}
		return nil
	}

	for key, job := range desired {
		if current, ok := r.entries[key]; ok && current.cron == job.CronExpression {
			if err := r.updateNextRunAt(ctx, job); err != nil {
				logx.Errorw("update job next run failed", logx.Field("jobId", job.ID), logx.Field("error", err.Error()))
			}
			continue
		}
		if _, ok := r.entries[key]; ok {
			if !r.unregisterLocked(key) {
				continue
			}
		}
		if err := r.registerLocked(ctx, job); err != nil {
			logx.Errorw("register scheduled job failed",
				logx.Field("jobId", job.ID),
				logx.Field("error", err.Error()),
			)
			r.jobMetrics.ObserveRegisterFailure()
		}
	}

	for key := range r.entries {
		if _, ok := desired[key]; !ok {
			r.unregisterLocked(key)
		}
	}
	return nil
}

func (r *Reconciler) registerLocked(ctx context.Context, job store.ScheduledJob) error {
	payload, err := json.Marshal(jobasynq.JobPayload{JobID: job.ID, TriggerType: "scheduled"})
	if err != nil {
		return err
	}
	task := asynq.NewTask(jobasynq.TaskScheduledJob, payload,
		asynq.Queue(jobs.QueueFor(job.Handler)),
		asynq.MaxRetry(job.MaxRetries),
		asynq.Timeout(time.Duration(job.TimeoutSeconds)*time.Second+jobasynq.LeaseBuffer),
	)
	// PreEnqueueFunc can only replace options passed to Register. TaskID stays
	// first so the occurrence id overwrites that slot and Unique stays put.
	// asynq's scheduler only accepts standard cron specs, so an L job is
	// registered as the days 28-31 window and filtered at execution time.
	spec, err := jobs.SchedulerCron(job.CronExpression)
	if err != nil {
		return err
	}
	entryID, err := r.scheduler.Register(spec, task, scheduledRegisterOptions(job.TimeoutSeconds)...)
	if err != nil {
		return err
	}
	r.entries[job.ID] = scheduledEntry{
		cron:    job.CronExpression,
		entryID: entryID,
	}
	return r.updateNextRunAt(ctx, job)
}

func (r *Reconciler) unregisterLocked(jobID uint64) bool {
	entry, ok := r.entries[jobID]
	if !ok {
		return true
	}
	if err := r.scheduler.Unregister(entry.entryID); err != nil {
		logx.Errorw("unregister scheduled job failed", logx.Field("jobId", jobID), logx.Field("error", err.Error()))
		return false
	}
	delete(r.entries, jobID)
	return true
}

// scheduledRegisterOptions is the option list passed to Scheduler.Register.
// The empty task ID must stay first: PreEnqueueFunc replaces opts[0] with the
// occurrence ID and cannot insert a new option. Unique keeps a scheduled run
// from being enqueued again while the previous one is still active. The lock
// is released when that run finishes; the extra minute only covers a crash.
func scheduledRegisterOptions(timeoutSeconds int) []asynq.Option {
	window := time.Duration(timeoutSeconds) * time.Second
	if window < time.Second {
		window = time.Second
	}
	return []asynq.Option{
		asynq.TaskID(""),
		asynq.Unique(window + time.Minute),
	}
}

func (r *Reconciler) updateNextRunAt(ctx context.Context, job store.ScheduledJob) error {
	schedule, err := jobs.ParseSchedule(job.CronExpression)
	if err != nil {
		return err
	}
	next := schedule.Next(time.Now().In(r.location))
	return r.repo.UpdateJobNextRunAt(ctx, job.ID, next)
}
