package jobasynq

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hibiken/asynq"
)

type fakeServerLister struct {
	servers []*asynq.ServerInfo
	err     error
}

func (f fakeServerLister) Servers() ([]*asynq.ServerInfo, error) { return f.servers, f.err }
func (f fakeServerLister) Close() error                          { return nil }
func (f fakeServerLister) GetQueueInfo(name string) (*asynq.QueueInfo, error) {
	return &asynq.QueueInfo{Queue: name, Pending: 4, Active: 2}, nil
}

func TestQueueStatsUsesInspectorSnapshot(t *testing.T) {
	client := &Client{inspector: fakeServerLister{}}
	stats, err := client.QueueStats("default")
	if err != nil {
		t.Fatalf("QueueStats: %v", err)
	}
	if stats.Pending != 4 || stats.Active != 2 {
		t.Fatalf("unexpected queue stats: %+v", stats)
	}
}

func TestActiveWorkersCountsQueueConsumers(t *testing.T) {
	client := &Client{inspector: fakeServerLister{servers: []*asynq.ServerInfo{
		{ID: "a", Queues: map[string]int{"default": 3}},
		{ID: "b", Queues: map[string]int{"default": 1, "critical": 2}},
		{ID: "c", Queues: map[string]int{"critical": 1}},
		nil,
	}}}
	count, err := client.ActiveWorkers("default")
	if err != nil {
		t.Fatalf("ActiveWorkers returned error: %v", err)
	}
	if count != 2 {
		t.Fatalf("expected 2 workers on default queue, got %d", count)
	}
	all, err := client.ActiveWorkers("")
	if err != nil {
		t.Fatalf("ActiveWorkers(all) returned error: %v", err)
	}
	if all != 3 {
		t.Fatalf("expected 3 servers, got %d", all)
	}
}

func TestActiveWorkersSkipsUnknownQueues(t *testing.T) {
	// A server that does not report its queues cannot be verified as a
	// consumer of a specific queue, so it must not count for one.
	client := &Client{inspector: fakeServerLister{servers: []*asynq.ServerInfo{
		{ID: "known", Queues: map[string]int{"default": 1}},
		{ID: "unknown", Queues: map[string]int{}},
	}}}
	count, err := client.ActiveWorkers("default")
	if err != nil {
		t.Fatalf("ActiveWorkers returned error: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected 1 known default consumer, got %d", count)
	}
}

type recordingEpoch struct {
	key string
	err error
}

func (r *recordingEpoch) IncrCtx(_ context.Context, key string) (int64, error) {
	r.key = key
	if r.err != nil {
		return 0, r.err
	}
	return 8, nil
}

func TestRequestReconcileIncrementsEpoch(t *testing.T) {
	epoch := &recordingEpoch{}
	client := &Client{epoch: epoch}
	if _, err := client.RequestReconcile(context.Background()); err != nil {
		t.Fatalf("RequestReconcile: %v", err)
	}
	if epoch.key != SchedulerEpochKey {
		t.Fatalf("epoch key = %q", epoch.key)
	}
}

func TestRequestReconcileRequiresEpoch(t *testing.T) {
	client := &Client{}
	if _, err := client.RequestReconcile(context.Background()); err == nil {
		t.Fatal("expected an error without an epoch counter")
	}
}

func TestManualEnqueueOptionsDoNotUseUnique(t *testing.T) {
	opts := manualEnqueueOptions(PlatformQueue, 2, 30)
	if len(opts) != 3 {
		t.Fatalf("expected queue, retry and timeout, got %d", len(opts))
	}
	for _, opt := range opts {
		if opt.Type() == asynq.UniqueOpt {
			t.Fatal("manual runs must not take a uniqueness lock")
		}
	}
	if opts[0].Type() != asynq.QueueOpt || opts[0].Value() != PlatformQueue {
		t.Fatalf("queue option = %s", opts[0])
	}
	if opts[2].Value() != 30*time.Second+LeaseBuffer {
		t.Fatalf("timeout = %v, want handler deadline + lease buffer", opts[2].Value())
	}
}

func TestActiveWorkersPropagatesError(t *testing.T) {
	client := &Client{inspector: fakeServerLister{err: errors.New("redis down")}}
	if _, err := client.ActiveWorkers("default"); err == nil {
		t.Fatal("expected inspector error to propagate")
	}
}
