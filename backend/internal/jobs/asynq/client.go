package jobasynq

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/hibiken/asynq"
	"github.com/zeromicro/go-zero/core/stores/redis"

	"dragz-admin/backend/internal/pkg/ctxkey"
)

// serverLister is the subset of *asynq.Inspector used for worker discovery.
type serverLister interface {
	Servers() ([]*asynq.ServerInfo, error)
	Close() error
}

// epochCounter is the Redis INCR used to wake the scheduler leader.
type epochCounter interface {
	IncrCtx(ctx context.Context, key string) (int64, error)
}

// Client is the producer half of asynq: it enqueues tasks and inspects the running servers. The API process holds one and never consumes.
type Client struct {
	inner     *asynq.Client
	inspector serverLister
	epoch     epochCounter
}

// NewClient builds the client and its inspector from the shared Redis configuration.
func NewClient(conf redis.RedisConf) *Client {
	opt := RedisOpt(conf)
	client := &Client{inner: asynq.NewClient(opt), inspector: asynq.NewInspector(opt)}
	if cache, err := redis.NewRedis(conf); err == nil {
		client.epoch = cache
	}
	return client
}

// Close releases the inspector and the client. A nil client is tolerated so tests can run without Redis.
func (c *Client) Close() error {
	if c == nil {
		return nil
	}
	var err error
	if c.inspector != nil {
		err = c.inspector.Close()
	}
	if c.inner != nil {
		if closeErr := c.inner.Close(); closeErr != nil && err == nil {
			err = closeErr
		}
	}
	return err
}

// ActiveWorkers counts running asynq servers that consume the given queue.
// It is used to fail fast when jobs-runner is not running, instead of
// enqueuing a task nobody will ever process.
func (c *Client) ActiveWorkers(queue string) (int, error) {
	if c == nil || c.inspector == nil {
		return 0, fmt.Errorf("asynq inspector is not initialized")
	}
	servers, err := c.inspector.Servers()
	if err != nil {
		return 0, err
	}
	count := 0
	for _, server := range servers {
		if server == nil {
			continue
		}
		if queue == "" {
			count++
			continue
		}
		// A server whose reported queues are unknown cannot be verified as a
		// consumer of this queue, so it does not count; enqueuing to a queue
		// nobody consumes is worse than a transient "no worker" response.
		if _, ok := server.Queues[queue]; ok {
			count++
		}
	}
	return count, nil
}

// QueueStats returns the live queue snapshot used by the admin runtime panel.
func (c *Client) QueueStats(queue string) (*asynq.QueueInfo, error) {
	if c == nil || c.inspector == nil {
		return nil, fmt.Errorf("asynq inspector is not initialized")
	}
	type queueInfoReader interface {
		GetQueueInfo(string) (*asynq.QueueInfo, error)
	}
	inspector, ok := c.inspector.(queueInfoReader)
	if !ok {
		return nil, fmt.Errorf("asynq inspector does not expose queue stats")
	}
	return inspector.GetQueueInfo(queue)
}

// manualEnqueueOptions builds a manual run. It deliberately omits Unique so an
// operator can start a job while its scheduled occurrence is still running.
func manualEnqueueOptions(queue string, maxRetry, timeoutSeconds int) []asynq.Option {
	if queue == "" {
		queue = DefaultQueue
	}
	opts := []asynq.Option{
		asynq.Queue(queue),
		asynq.MaxRetry(maxRetry),
	}
	if timeoutSeconds > 0 {
		opts = append(opts, asynq.Timeout(time.Duration(timeoutSeconds)*time.Second))
	}
	return opts
}

// EnqueueJob enqueues one job execution with the job's own retry budget and timeout. A non-positive timeout falls back to the asynq default. queue selects platform or default; an empty queue uses default.
func (c *Client) EnqueueJob(ctx context.Context, jobID uint64, triggerType string, maxRetry int, timeoutSeconds int, queue string) (*asynq.TaskInfo, error) {
	if c == nil || c.inner == nil {
		return nil, fmt.Errorf("asynq client is not initialized")
	}
	tenantID, _ := ctxkey.TenantIDFrom(ctx)
	payload, err := json.Marshal(JobPayload{JobID: jobID, TriggerType: triggerType, TenantID: tenantID})
	if err != nil {
		return nil, err
	}
	task := asynq.NewTask(TaskScheduledJob, payload)
	return c.inner.EnqueueContext(ctx, task, manualEnqueueOptions(queue, maxRetry, timeoutSeconds)...)
}

// RequestReconcile asks the scheduler leader to re-read the job table. It increments a Redis counter; the leader polls that counter. A failure leaves the 60-second full reconcile as the fallback.
func (c *Client) RequestReconcile(ctx context.Context) (*asynq.TaskInfo, error) {
	if c == nil || c.epoch == nil {
		return nil, fmt.Errorf("asynq client is not initialized")
	}
	if _, err := c.epoch.IncrCtx(ctx, SchedulerEpochKey); err != nil {
		return nil, err
	}
	return nil, nil
}
