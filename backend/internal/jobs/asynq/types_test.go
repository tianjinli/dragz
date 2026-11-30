package jobasynq

import (
	"encoding/json"
	"testing"
	"time"
)

func TestScheduledTaskIDIsStablePerCronMinute(t *testing.T) {
	first := time.Date(2026, 11, 29, 3, 30, 0, 0, time.FixedZone("CST", 8*60*60))
	sameMinute := first.Add(45 * time.Second)
	if ScheduledTaskID(42, first) != ScheduledTaskID(42, sameMinute) {
		t.Fatal("the same cron occurrence must have the same task ID")
	}
	if ScheduledTaskID(42, first) == ScheduledTaskID(43, first) {
		t.Fatal("different jobs must not share a task ID")
	}
	if ScheduledTaskID(42, first) == ScheduledTaskID(42, first.Add(time.Minute)) {
		t.Fatal("different cron minutes must not share a task ID")
	}
}

func TestJobPayloadRoundTrip(t *testing.T) {
	payload, err := json.Marshal(JobPayload{JobID: 42, TriggerType: "manual", TenantID: 7})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded JobPayload
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if decoded.JobID != 42 || decoded.TriggerType != "manual" || decoded.TenantID != 7 {
		t.Fatalf("unexpected payload: %+v", decoded)
	}
}
