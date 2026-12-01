package metrics

import (
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type jobSeriesKey struct {
	handler string
	trigger string
	result  string
}

type jobSeries struct {
	count       uint64
	durationSum float64
}

// JobRegistry collects scheduled-job execution and scheduler health metrics.
type JobRegistry struct {
	mu            sync.Mutex
	series        map[jobSeriesKey]*jobSeries
	active        int64
	leader        bool
	reconciles    uint64
	reconcileFail uint64
	overlapSkip   uint64
	registerFail  uint64
}

func NewJobRegistry() *JobRegistry {
	return &JobRegistry{series: make(map[jobSeriesKey]*jobSeries)}
}

func (r *JobRegistry) ObserveJob(handler, trigger string, success bool, duration time.Duration) {
	if r == nil {
		return
	}
	result := "success"
	if !success {
		result = "failure"
	}
	key := jobSeriesKey{handler: handler, trigger: trigger, result: result}
	r.mu.Lock()
	item := r.series[key]
	if item == nil {
		item = &jobSeries{}
		r.series[key] = item
	}
	item.count++
	item.durationSum += duration.Seconds()
	r.mu.Unlock()
}

func (r *JobRegistry) JobInFlight(delta int64) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.active += delta
	r.mu.Unlock()
}

func (r *JobRegistry) SetLeader(leader bool) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.leader = leader
	r.mu.Unlock()
}

func (r *JobRegistry) ObserveReconcile(success bool) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.reconciles++
	if !success {
		r.reconcileFail++
	}
	r.mu.Unlock()
}

// ObserveOverlapSkip counts a scheduled enqueue that asynq rejected because the previous run still holds the uniqueness lock.
func (r *JobRegistry) ObserveOverlapSkip() {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.overlapSkip++
	r.mu.Unlock()
}

// ObserveRegisterFailure counts a job the reconciler could not register with
// the asynq scheduler. A failed registration means the cron silently stops
// firing until the next successful sync, so the counter is the alert signal.
func (r *JobRegistry) ObserveRegisterFailure() {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.registerFail++
	r.mu.Unlock()
}

func (r *JobRegistry) WriteTo(w io.Writer) (int64, error) {
	if r == nil {
		return 0, nil
	}
	r.mu.Lock()
	keys := make([]jobSeriesKey, 0, len(r.series))
	snapshot := make(map[jobSeriesKey]jobSeries, len(r.series))
	for key, item := range r.series {
		keys = append(keys, key)
		snapshot[key] = *item
	}
	active, leader := r.active, r.leader
	reconciles, reconcileFail := r.reconciles, r.reconcileFail
	overlapSkip := r.overlapSkip
	registerFail := r.registerFail
	r.mu.Unlock()
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].handler != keys[j].handler {
			return keys[i].handler < keys[j].handler
		}
		if keys[i].trigger != keys[j].trigger {
			return keys[i].trigger < keys[j].trigger
		}
		return keys[i].result < keys[j].result
	})

	var b strings.Builder
	b.WriteString("# HELP dragz_job_executions_total Scheduled job attempts by result.\n")
	b.WriteString("# TYPE dragz_job_executions_total counter\n")
	for _, key := range keys {
		item := snapshot[key]
		fmt.Fprintf(&b, "dragz_job_executions_total{handler=%q,trigger=%q,result=%q} %d\n", key.handler, key.trigger, key.result, item.count)
		fmt.Fprintf(&b, "dragz_job_duration_seconds_sum{handler=%q,trigger=%q,result=%q} %s\n", key.handler, key.trigger, key.result, strconv.FormatFloat(item.durationSum, 'f', 6, 64))
		fmt.Fprintf(&b, "dragz_job_duration_seconds_count{handler=%q,trigger=%q,result=%q} %d\n", key.handler, key.trigger, key.result, item.count)
	}
	fmt.Fprintf(&b, "# HELP dragz_job_executions_in_flight Job attempts running right now.\n# TYPE dragz_job_executions_in_flight gauge\ndragz_job_executions_in_flight %d\n", active)
	fmt.Fprintf(&b, "# HELP dragz_job_scheduler_leader Whether this instance owns cron scheduling.\n# TYPE dragz_job_scheduler_leader gauge\ndragz_job_scheduler_leader %d\n", boolInt(leader))
	fmt.Fprintf(&b, "# HELP dragz_job_scheduler_reconciles_total Scheduler reconciliation attempts.\n# TYPE dragz_job_scheduler_reconciles_total counter\ndragz_job_scheduler_reconciles_total %d\n", reconciles)
	fmt.Fprintf(&b, "# HELP dragz_job_scheduler_reconcile_failures_total Failed scheduler reconciliations.\n# TYPE dragz_job_scheduler_reconcile_failures_total counter\ndragz_job_scheduler_reconcile_failures_total %d\n", reconcileFail)
	fmt.Fprintf(&b, "# HELP dragz_job_overlap_skipped_total Scheduled enqueues skipped because the previous run is still active.\n# TYPE dragz_job_overlap_skipped_total counter\ndragz_job_overlap_skipped_total %d\n", overlapSkip)
	fmt.Fprintf(&b, "# HELP dragz_job_scheduler_register_failures_total Scheduled jobs that failed to register with the asynq scheduler.\n# TYPE dragz_job_scheduler_register_failures_total counter\ndragz_job_scheduler_register_failures_total %d\n", registerFail)
	written, err := io.WriteString(w, b.String())
	return int64(written), err
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}
