package runner

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/hibiken/asynq"

	jobasynq "dragz-admin/backend/internal/jobs/asynq"
)

func TestScheduledTaskIDUsesJobAndOccurrence(t *testing.T) {
	now := time.Date(2026, 11, 29, 3, 30, 0, 0, time.FixedZone("CST", 8*60*60))
	payload, err := json.Marshal(jobasynq.JobPayload{JobID: 42, TriggerType: "scheduled", TenantID: 7})
	if err != nil {
		t.Fatal(err)
	}
	task := asynq.NewTask(jobasynq.TaskScheduledJob, payload)
	taskID, ok := scheduledTaskID(task, now)
	if !ok {
		t.Fatal("scheduled task must receive an occurrence ID")
	}
	if want := jobasynq.ScheduledTaskID(42, now); taskID != want {
		t.Fatalf("task ID = %q, want %q", taskID, want)
	}
}

func TestScheduledTaskIDSkipsOtherTasksAndInvalidPayloads(t *testing.T) {
	now := time.Date(2026, 11, 29, 3, 30, 0, 0, time.UTC)
	for _, task := range []*asynq.Task{
		nil,
		asynq.NewTask(jobasynq.TaskSchedulerSync, nil),
		asynq.NewTask(jobasynq.TaskScheduledJob, []byte("not-json")),
		asynq.NewTask(jobasynq.TaskScheduledJob, []byte(`{"jobId":42,"triggerType":"manual"}`)),
	} {
		if taskID, ok := scheduledTaskID(task, now); ok {
			t.Fatalf("unexpected occurrence ID %q", taskID)
		}
	}
}
