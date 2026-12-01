// Package jobasynq wraps the asynq client, task types and queue options used
// by both the API process and jobs-runner.
package jobasynq

import (
	"fmt"
	"time"
)

// LeaseBuffer extends the asynq task lease beyond the handler's own deadline.
// The executor opens its timeout context slightly after asynq starts the lease
// timer (a job log insert happens in between), so with identical durations the
// lease can expire first and asynq would retry a task whose handler is still
// finishing. The buffer makes the handler context the sole authority.
const LeaseBuffer = 30 * time.Second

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
	// PlatformQueue carries every scheduled job. Jobs are a platform catalog.
	PlatformQueue = "platform"
	// DefaultQueue is retained for older deployments that still declare it in
	// asynq config; new work is enqueued on PlatformQueue.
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
type JobPayload struct {
	JobID       uint64 `json:"jobId"`
	TriggerType string `json:"triggerType"`
}
