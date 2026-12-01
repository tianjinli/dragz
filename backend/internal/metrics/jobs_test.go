package metrics

import (
	"strings"
	"testing"
	"time"
)

func TestJobRegistryRunsAndSchedulerHealth(t *testing.T) {
	registry := NewJobRegistry()
	registry.ObserveJob("maintenance.cleanup_audit_logs", "scheduled", false, 1500*time.Millisecond)
	registry.JobInFlight(1)
	registry.SetLeader(true)
	registry.ObserveReconcile(true)
	registry.ObserveReconcile(false)
	registry.ObserveOverlapSkip()
	registry.ObserveRegisterFailure()

	var output strings.Builder
	if _, err := registry.WriteTo(&output); err != nil {
		t.Fatalf("WriteTo: %v", err)
	}
	for _, want := range []string{
		`dragz_job_executions_total{handler="maintenance.cleanup_audit_logs",trigger="scheduled",result="failure"} 1`,
		`dragz_job_duration_seconds_sum{handler="maintenance.cleanup_audit_logs",trigger="scheduled",result="failure"} 1.500000`,
		"dragz_job_executions_in_flight 1",
		"dragz_job_scheduler_leader 1",
		"dragz_job_scheduler_reconciles_total 2",
		"dragz_job_scheduler_reconcile_failures_total 1",
		"dragz_job_overlap_skipped_total 1",
		"dragz_job_scheduler_register_failures_total 1",
	} {
		if !strings.Contains(output.String(), want) {
			t.Errorf("metrics output missing %q:\n%s", want, output.String())
		}
	}
}
