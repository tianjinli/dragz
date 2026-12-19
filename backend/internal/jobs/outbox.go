package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"

	"dragz-admin/backend/internal/pkg/ctxkey"
	"dragz-admin/backend/internal/store"
	"dragz-admin/backend/platform/eventbus"
)

// publishOutbox delivers pending sys_outbox rows. The list runs with row-level
// security bypassed so every tenant is visible. Each row is published on the
// process bus when one is wired, then marked sent. MarkOutboxSent only updates
// status 0, so a second worker that loses the race treats the row as sent.
//
// A failing event is marked failed (backoff, then dead-letter after 8 tries)
// and the loop moves on: returning on the first error left the row in
// "processing" for a full lease, never incremented attempts, and — because the
// batch is ordered by id — blocked every later event behind one poison row.
func publishOutbox(ctx context.Context, env HandlerEnv) (string, error) {
	if env.DB == nil || env.Tenants == nil {
		return "", errors.New("outbox relay is not configured")
	}
	// A worker that died mid-delivery left its rows in "processing". Return
	// them before claiming, otherwise they stay invisible for good.
	if _, err := env.Tenants.ReclaimStaleOutbox(ctx, outboxLeaseSeconds); err != nil {
		return "", fmt.Errorf("reclaim stale outbox claims: %w", err)
	}
	events, err := listPendingOutbox(ctx, env)
	if err != nil {
		return "", err
	}
	sent, failed := 0, 0
	for _, event := range events {
		if err := deliverOutbox(ctx, env, event); err != nil {
			// The marker runs on the tenant's own row-security session, so the
			// context has to be scoped before the transaction opens: BeginTx
			// stamps app.tenant_id / app.rls_bypass on the connection.
			if markErr := markOutboxFailed(tenantCtx(ctx, event.TenantID), env, event, err); markErr != nil {
				// Losing the failure marker is worse than a stuck row: bail out
				// so the lease reclaim eventually retries it.
				return "", fmt.Errorf("mark outbox event %d failed: %w", event.ID, markErr)
			}
			failed++
			continue
		}
		sent++
	}
	return fmt.Sprintf("published %d outbox event(s), failed %d", sent, failed), nil
}

// markOutboxFailed records the error and schedules the next attempt. The SQL
// owns the backoff curve and the dead-letter threshold (store.OutboxDead after 8 tries).
// ctx must already be scoped to the event's tenant, exactly like markOutboxSent:
// the row-security session is fixed when the transaction opens.
func markOutboxFailed(ctx context.Context, env HandlerEnv, event store.OutboxEvent, cause error) error {
	tx, err := env.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := env.Tenants.MarkOutboxFailed(ctxkey.WithTx(ctx, tx.Tx), event.ID, cause.Error()); err != nil {
		return err
	}
	return tx.Commit()
}

func listPendingOutbox(ctx context.Context, env HandlerEnv) ([]store.OutboxEvent, error) {
	// Claims, not lists. The claim moves each row to "processing" with
	// FOR UPDATE SKIP LOCKED, so a second relay running at the same time skips
	// these events instead of delivering them again.
	return env.Tenants.ClaimPendingOutbox(ctx, outboxWorkerID(), 100)
}

// outboxLeaseSeconds is how long a claim stays valid before a stale row is
// handed back to a new worker.
const outboxLeaseSeconds = 900

// outboxWorkerID identifies this relay process in sys_outbox.claimed_by, so a
// stuck claim can be traced back to the worker that took it.
func outboxWorkerID() string {
	host, err := os.Hostname()
	if err != nil || host == "" {
		host = "worker"
	}
	return host + "/" + strconv.Itoa(os.Getpid())
}

func deliverOutbox(ctx context.Context, env HandlerEnv, event store.OutboxEvent) error {
	// The jobs-runner process has its own bus. Publish when one is wired so
	// in-process subscribers (tests, a future shared worker) can react. An
	// unwired bus is not an error: the outbox row is still consumed.
	if env.Bus != nil {
		data, err := outboxData(event.Payload)
		if err != nil {
			return err
		}
		if err := env.Bus.Publish(tenantCtx(ctx, event.TenantID), eventbus.Event{
			Name:   event.EventType,
			Source: "outbox",
			Payload: map[string]any{
				"id":       event.ID,
				"tenantId": event.TenantID,
				"payload":  data,
			},
		}); err != nil {
			return err
		}
	}
	return markOutboxSent(tenantCtx(ctx, event.TenantID), env, event.ID)
}

// tenantCtx scopes a derived context to one tenant with row-level security
// enforced, so repository calls see only that tenant's rows.
func tenantCtx(ctx context.Context, tenantID uint64) context.Context {
	return ctxkey.WithRLSBypass(ctxkey.WithTenantID(ctx, tenantID), false)
}

func outboxData(payload []byte) (any, error) {
	if len(payload) == 0 {
		return map[string]any{}, nil
	}
	var data any
	if err := json.Unmarshal(payload, &data); err != nil {
		return nil, fmt.Errorf("outbox payload: %w", err)
	}
	return data, nil
}

func markOutboxSent(ctx context.Context, env HandlerEnv, id uint64) error {
	tx, err := env.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	err = env.Tenants.MarkOutboxSent(ctxkey.WithTx(ctx, tx.Tx), id)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}
