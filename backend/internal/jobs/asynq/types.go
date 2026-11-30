// Package jobasynq wraps the asynq client, task types and queue options used
// by both the API process and jobs-runner.
package jobasynq

import (
	"fmt"
	"time"
)

// ScheduledTaskID identifies one cron occurrence, so competing schedulers and
// failover around the same minute can enqueue only one copy.
func ScheduledTaskID(jobID uint64, scheduledAt time.Time) string {
	return fmt.Sprintf("scheduled:%d:%s", jobID, scheduledAt.UTC().Truncate(time.Minute).Format("20060102T150405Z"))
}

const (
	// TaskScheduledJob is the task type that executes one job.
	TaskScheduledJob = "scheduled:job"
	// TaskSchedulerSync is the task type that asks jobs-runner to re-read the job table after a CRUD change.
	TaskSchedulerSync = "scheduler:reconcile"
	// TaskOutboxRelay names the outbox relay. jobs-runner performs it as the
	// scheduled handler outbox.publish (see internal/jobs), which is registered
	// on TaskScheduledJob like every other maintenance job.
	TaskOutboxRelay = "outbox.relay"
	// PlatformQueue carries cross-tenant maintenance. It is not subject to the
	// per-tenant fairness gate.
	PlatformQueue = "platform"
	// DefaultQueue carries tenant-scoped jobs.
	DefaultQueue = "default"
	// SchedulerEpochKey is incremented by the API after a job CRUD change.
	// The scheduler leader watches it so a new cron does not wait for the
	// full reconcile interval.
	SchedulerEpochKey = "jobs:scheduler:epoch"
	// SchedulerSyncTaskID is the stable id of a reconcile task that a
	// non-leader handed back. One delayed copy is enough.
	SchedulerSyncTaskID = "scheduler:reconcile"
)

// JobPayload is the body of a scheduled job task.
// TenantID is set when the enqueueing request is inside a tenant. Zero means
// the task is not scoped; the outbox handler still sets the tenant per row.
type JobPayload struct {
	JobID       uint64 `json:"jobId"`
	TriggerType string `json:"triggerType"`
	TenantID    uint64 `json:"tenantId,omitempty"`
	// Deferred counts how many times the runner postponed this job because the
	// tenant was already at its concurrency limit. It bounds the deferral loop
	// so a permanently saturated tenant cannot enqueue copies forever.
	Deferred int `json:"deferred,omitempty"`
}
