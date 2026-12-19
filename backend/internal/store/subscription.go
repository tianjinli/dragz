package store

import (
	"context"
	"database/sql"
	"errors"

	sqlcstore "dragz-admin/backend/internal/store/sqlc"
)

const (
	// SubscriptionTrial is a subscription that has not been paid yet.
	SubscriptionTrial = "trial"
	// SubscriptionActive is a paid subscription inside its term.
	SubscriptionActive = "active"
	// SubscriptionOverdue is past trial_ends_at or ended_at and still inside grace.
	SubscriptionOverdue = "overdue"
	// SubscriptionCancelled is terminal. A later plan needs a new row.
	SubscriptionCancelled = "cancelled"
)

// ValidSubscriptionStatus reports whether status is one of the four lifecycle values.
func ValidSubscriptionStatus(status string) bool {
	switch status {
	case SubscriptionTrial, SubscriptionActive, SubscriptionOverdue, SubscriptionCancelled:
		return true
	default:
		return false
	}
}

// ValidSubscriptionTransition reports whether from → to is legal.
//
//	trial    → active | overdue | cancelled
//	active   → overdue | cancelled
//	overdue  → active | cancelled
//	cancelled → (none)
//
// Staying on trial, active, or overdue is allowed so a plan change can keep
// the current status. Cancelled cannot stay put: that needs a new row.
func ValidSubscriptionTransition(from, to string) bool {
	if !ValidSubscriptionStatus(from) || !ValidSubscriptionStatus(to) {
		return false
	}
	if from == to {
		return from != SubscriptionCancelled
	}
	switch from {
	case SubscriptionTrial:
		return to == SubscriptionActive || to == SubscriptionOverdue || to == SubscriptionCancelled
	case SubscriptionActive:
		return to == SubscriptionOverdue || to == SubscriptionCancelled
	case SubscriptionOverdue:
		return to == SubscriptionActive || to == SubscriptionCancelled
	default:
		return false
	}
}

// ReplaceTenantSubscription points the tenant at planID with status.
// An open trial, active, or overdue row is updated in place when the move is
// legal. After cancelled, or when the tenant has no open row, a new row is
// inserted. A missing tenant or plan is ErrNotFound. An illegal move is
// ErrInvalidSubscriptionTransition.
func (r *TenantRepository) ReplaceTenantSubscription(ctx context.Context, tenantID, planID uint64, status string) (uint64, error) {
	if status == "" {
		status = SubscriptionActive
	}
	if !ValidSubscriptionStatus(status) {
		return 0, ErrInvalidSubscriptionTransition
	}
	var id uint64
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		if err := requireTenantAndPlan(ctx, tx, tenantID, planID); err != nil {
			return err
		}
		if err := requireEnabledPlan(ctx, tx, planID); err != nil {
			return err
		}
		// Every path below ends here: the tenant's grants are trimmed to the new
		// plan's menu bound before the quotas are recomputed, so a downgrade
		// revokes the API surface as well as the sidebar entries.
		settle := func() error {
			if err := pruneTenantGrantsOutsideBound(ctx, tx, tenantID, planID); err != nil {
				return err
			}
			return applyPlanQuotas(ctx, sqlcstore.New(tx), tenantID, planID)
		}
		versionID, snapshot, err := planSnapshotFor(ctx, tx, planID)
		if err != nil {
			return err
		}
		open, err := loadOpenSubscription(ctx, tx, tenantID)
		if errors.Is(err, sql.ErrNoRows) {
			if err := retireOtherActive(ctx, tx, tenantID, 0, status); err != nil {
				return err
			}
			if err := tx.QueryRowContext(ctx, sqlQuery("ReplaceTenantSubscriptionInsertSysTenantSubscription"), tenantID, planID, status, versionID, string(snapshot), actorID(ctx)).Scan(&id); err != nil {
				return err
			}
			if err := syncTenantGateFromSubscription(ctx, tx, tenantID, status); err != nil {
				return err
			}
			// Quotas follow the live catalogue: a plan edit is meant to reach
			// its tenants, so there is nothing to protect behind a snapshot.
			return settle()
		}
		if err != nil {
			return err
		}
		if !ValidSubscriptionTransition(open.Status, status) {
			return ErrInvalidSubscriptionTransition
		}
		if err := retireOtherActive(ctx, tx, tenantID, open.ID, status); err != nil {
			return err
		}
		if open.PlanID == planID {
			// Same plan: a status change must not re-pin the subscription to
			// a newer catalog version. The tenant keeps what it bought.
			if err := updateSubscriptionRow(ctx, tx, open.ID, planID, status); err != nil {
				return err
			}
			id = open.ID
			if err := syncTenantGateFromSubscription(ctx, tx, tenantID, status); err != nil {
				return err
			}
			return settle()
		}
		if err := updateSubscriptionRowWithPlan(ctx, tx, open.ID, planID, status, versionID, snapshot); err != nil {
			return err
		}
		id = open.ID
		if err := syncTenantGateFromSubscription(ctx, tx, tenantID, status); err != nil {
			return err
		}
		return settle()
	})
	return id, err
}

// TransitionSubscription moves the open trial, active, or overdue row to
// status without changing the plan. No open row is ErrNotFound. Cancelled is
// not updated here; ReplaceTenantSubscription inserts the next row.
func (r *TenantRepository) TransitionSubscription(ctx context.Context, tenantID uint64, status string) (uint64, error) {
	if !ValidSubscriptionStatus(status) {
		return 0, ErrInvalidSubscriptionTransition
	}
	var id uint64
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		open, err := loadOpenSubscription(ctx, tx, tenantID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if !ValidSubscriptionTransition(open.Status, status) {
			return ErrInvalidSubscriptionTransition
		}
		if err := retireOtherActive(ctx, tx, tenantID, open.ID, status); err != nil {
			return err
		}
		if err := updateSubscriptionRow(ctx, tx, open.ID, open.PlanID, status); err != nil {
			return err
		}
		if err := syncTenantGateFromSubscription(ctx, tx, tenantID, status); err != nil {
			return err
		}
		id = open.ID
		return nil
	})
	return id, err
}

// syncTenantGateFromSubscription mirrors subscription lifecycle onto
// tenant.enabled: cancelled suspends the workspace; active/trial restores
// access after a cancel (including a new row after cancelled). overdue leaves
// the gate alone so grace-period tenants stay usable.
func syncTenantGateFromSubscription(ctx context.Context, tx *Tx, tenantID uint64, status string) error {
	var enabled bool
	switch status {
	case SubscriptionCancelled:
		enabled = false
	case SubscriptionActive, SubscriptionTrial:
		enabled = true
	default:
		return nil
	}
	_, err := tx.ExecContext(ctx, sqlQuery("syncTenantGateFromSubscriptionUpdateSysTenant"), tenantID, enabled)
	return err
}

type openSubscription struct {
	ID     uint64
	PlanID uint64
	Status string
}

func requireTenantAndPlan(ctx context.Context, tx *Tx, tenantID, planID uint64) error {
	var tenantExists, planExists bool
	if err := tx.QueryRowContext(ctx, sqlQuery("requireTenantAndPlanSelectSysTenant"), tenantID).Scan(&tenantExists); err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, sqlQuery("requireTenantAndPlanSelectSysPlan"), planID).Scan(&planExists); err != nil {
		return err
	}
	if !tenantExists || !planExists {
		return ErrNotFound
	}
	return nil
}

func loadOpenSubscription(ctx context.Context, tx *Tx, tenantID uint64) (openSubscription, error) {
	var row openSubscription
	err := tx.QueryRowContext(ctx, sqlQuery("loadOpenSubscriptionSelectSysTenantSubscription"), tenantID).Scan(&row.ID, &row.PlanID, &row.Status)
	return row, err
}

// retireOtherActive cancels a different active row before this one becomes
// active, so the partial unique index still holds.
func retireOtherActive(ctx context.Context, tx *Tx, tenantID, keepID uint64, status string) error {
	if status != SubscriptionActive {
		return nil
	}
	_, err := tx.ExecContext(ctx, sqlQuery("retireOtherActiveUpdateSysTenantSubscription"), tenantID, keepID, actorID(ctx))
	return err
}

// updateSubscriptionRowWithPlan is updateSubscriptionRow for a plan change: it
// also replaces the pinned version and snapshot.
func updateSubscriptionRowWithPlan(ctx context.Context, tx *Tx, id, planID uint64, status string, versionID uint64, snapshot []byte) error {
	if err := updateSubscriptionRow(ctx, tx, id, planID, status); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, sqlQuery("updateSubscriptionRowWithPlanUpdateSysTenantSubscription"), id, versionID, string(snapshot))
	return err
}

// updateSubscriptionRow writes status onto an existing row.
// Becoming overdue starts a 7-day grace when grace_ends_at is still null.
// Returning to active or trial clears ended_at and grace_ends_at so the row
// does not keep stale overdue/cancel timestamps.
func updateSubscriptionRow(ctx context.Context, tx *Tx, id, planID uint64, status string) error {
	_, err := tx.ExecContext(ctx, sqlQuery("updateSubscriptionRowUpdateSysTenantSubscription"), id, planID, status, actorID(ctx))
	return err
}
