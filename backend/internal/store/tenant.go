package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	sqlcstore "dragz-admin/backend/internal/store/sqlc"
)

// TenantMembership is one tenant a user may act inside.
type TenantMembership struct {
	ID   uint64
	Code string
	Name string
}

// Outbox delivery states (sys_outbox.status).
const (
	OutboxPending    = "pending"
	OutboxProcessing = "processing"
	OutboxSent       = "sent"
	OutboxDead       = "dead"
)

// OutboxEvent is one unpublished row from sys_outbox.
type OutboxEvent struct {
	ID        uint64
	TenantID  uint64
	EventType string
	Payload   []byte
	CreatedAt time.Time
}

// TenantRepository reads membership, entitlements, quotas and the outbox.
// Queries run on the transaction stored in ctx when one is present.
type TenantRepository struct {
	db *DB
	// platformDB is the BYPASSRLS identity used for membership resolution,
	// outbox relaying and platform-console work. Nil falls back to db for local
	// development and tests.
	platformDB *DB
	// baseDomain is the parent of {slug}.{base} hosts. Empty disables slug
	// subdomains. Set once at startup via SetBaseDomain.
	baseDomain string
}

// NewTenantRepository binds the tenant queries to a database handle.
func NewTenantRepository(db *DB) *TenantRepository {
	return &TenantRepository{db: db}
}

func (r *TenantRepository) q(ctx context.Context) *sqlcstore.Queries {
	return Queries(ctx, r.db)
}

// Membership returns the caller's active membership in one tenant.
// sql.ErrNoRows means the user is not a member.
// Membership is resolved before the request tenant is known, and a switch
// must see a tenant other than the one on the request transaction, so the
// read bypasses row-level security. The SQL still filters by user and tenant.
func (r *TenantRepository) Membership(ctx context.Context, userID, tenantID uint64) (TenantMembership, error) {
	var out TenantMembership
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		row, err := sqlcstore.New(tx).GetTenantMembership(ctx, sqlcstore.GetTenantMembershipParams{
			UserID: userID, TenantID: tenantID,
		})
		if err != nil {
			return err
		}
		out = membershipFrom(row.ID, row.Code, row.Name)
		return nil
	})
	return out, err
}

// ListForUser returns every active tenant the user belongs to, oldest id first
// so the switcher order stays stable. Login still prefers last-used via
// FirstForUser. The list spans tenants, so it bypasses the request tenant filter.
func (r *TenantRepository) ListForUser(ctx context.Context, userID uint64) ([]TenantMembership, error) {
	var items []TenantMembership
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		rows, err := sqlcstore.New(tx).ListTenantsForUser(ctx, userID)
		if err != nil {
			return err
		}
		items = make([]TenantMembership, 0, len(rows))
		for _, row := range rows {
			items = append(items, membershipFrom(row.ID, row.Code, row.Name))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []TenantMembership{}
	}
	return items, nil
}

// FirstForUser returns the user's most recently used active membership.
// Never-used memberships sort after used ones; sql.ErrNoRows means none.
// The call runs before a tenant is selected, so it cannot use that tenant's filter.
func (r *TenantRepository) FirstForUser(ctx context.Context, userID uint64) (TenantMembership, error) {
	var out TenantMembership
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		row, err := sqlcstore.New(tx).FirstTenantForUser(ctx, userID)
		if err != nil {
			return err
		}
		out = membershipFrom(row.ID, row.Code, row.Name)
		return nil
	})
	return out, err
}

// TouchLastUsed stamps the membership the user just entered (login / switch /
// invite). Zero rows is not an error: platform admins on tenant 0 and
// impersonation without a membership row skip quietly.
func (r *TenantRepository) TouchLastUsed(ctx context.Context, userID, tenantID uint64) error {
	if userID == 0 || tenantID == 0 {
		return nil
	}
	return r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		_, err := sqlcstore.New(tx).TouchTenantMemberLastUsed(ctx, sqlcstore.TouchTenantMemberLastUsedParams{
			TenantID: tenantID, UserID: userID,
		})
		return err
	})
}

// SubscriptionStatus returns the latest subscription status for the tenant.
// sql.ErrNoRows means the tenant has no subscription row.
func (r *TenantRepository) SubscriptionStatus(ctx context.Context, tenantID uint64) (string, error) {
	return r.q(ctx).GetTenantSubscriptionStatus(ctx, tenantID)
}

// HasActiveImpersonation reports an open, unexpired impersonation grant.
func (r *TenantRepository) HasActiveImpersonation(ctx context.Context, tenantID, actorUserID uint64) (bool, error) {
	var ok bool
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		var err error
		ok, err = sqlcstore.New(tx).HasActiveImpersonation(ctx, sqlcstore.HasActiveImpersonationParams{
			TenantID: tenantID, ActorUserID: actorUserID,
		})
		return err
	})
	return ok, err
}

// ImpersonationGrantActive re-checks the specific row a token was minted
// against (AUDIT-TENANT-004). Called once per request for impersonation
// tokens, so revoking the row cuts them off immediately.
func (r *TenantRepository) ImpersonationGrantActive(ctx context.Context, impersonationID, actorUserID, tenantID uint64) (bool, error) {
	var ok bool
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		var err error
		ok, err = sqlcstore.New(tx).ImpersonationGrantActive(ctx, sqlcstore.ImpersonationGrantActiveParams{
			ImpersonationID: int64(impersonationID), ActorUserID: actorUserID, TenantID: tenantID,
		})
		return err
	})
	return ok, err
}

// RevokeImpersonation ends an open impersonation grant. ErrNotFound means the
// row does not exist or was already ended.
func (r *TenantRepository) RevokeImpersonation(ctx context.Context, impersonationID uint64) error {
	return r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		rows, err := sqlcstore.New(tx).RevokeImpersonation(ctx, int64(impersonationID))
		if err != nil {
			return err
		}
		if rows == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// TryConsumeQuota adds amount to the used counter when the tenant still has
// room. ErrQuotaExceeded means the quota row is missing or the increment
// would pass the limit.
func (r *TenantRepository) TryConsumeQuota(ctx context.Context, tenantID uint64, quotaKey string, amount uint64) error {
	if amount == 0 {
		return fmt.Errorf("quota amount must be positive")
	}
	_, err := r.q(ctx).TryConsumeQuota(ctx, sqlcstore.TryConsumeQuotaParams{
		Amount: amount, TenantID: tenantID, QuotaKey: quotaKey,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return ErrQuotaExceeded
	}
	return err
}

// ConsumeQuotaIfConfigured is TryConsumeQuota when a quota row exists.
// A missing row means the plan does not meter that key, so the call succeeds.
func (r *TenantRepository) ConsumeQuotaIfConfigured(ctx context.Context, tenantID uint64, quotaKey string, amount uint64) error {
	err := r.TryConsumeQuota(ctx, tenantID, quotaKey, amount)
	if errors.Is(err, ErrQuotaExceeded) {
		// Distinguish "no row" from "full": retry a zero-amount probe is not
		// available, so read the row directly.
		_, getErr := r.q(ctx).GetTenantQuota(ctx, sqlcstore.GetTenantQuotaParams{
			TenantID: tenantID, QuotaKey: quotaKey,
		})
		if errors.Is(getErr, sql.ErrNoRows) {
			return nil
		}
		if getErr != nil {
			return getErr
		}
		return ErrQuotaExceeded
	}
	return err
}

// releaseQuota gives quota back after a seat or a resource is removed.
// It runs on the caller's queries so it can join an existing transaction;
// a tenant without a row for that key is a no-op.
func releaseQuota(ctx context.Context, q *sqlcstore.Queries, tenantID uint64, quotaKey string, amount uint64) error {
	if tenantID == 0 || quotaKey == "" || amount == 0 {
		return nil
	}
	return q.ReleaseQuota(ctx, sqlcstore.ReleaseQuotaParams{
		Amount: amount, TenantID: tenantID, QuotaKey: quotaKey,
	})
}

// ReleaseQuota gives quota back after a reservation is abandoned (a failed
// upload, a rolled-back member creation). It never goes below zero.
func (r *TenantRepository) ReleaseQuota(ctx context.Context, tenantID uint64, quotaKey string, amount uint64) error {
	if amount == 0 {
		return nil
	}
	return releaseQuota(ctx, r.q(ctx), tenantID, quotaKey, amount)
}

// InsertOutbox appends one event. An empty payload is stored as {}.
func (r *TenantRepository) InsertOutbox(ctx context.Context, tenantID uint64, eventType string, payload []byte) (uint64, error) {
	if len(payload) == 0 {
		payload = []byte(`{}`)
	}
	id, err := r.q(ctx).InsertOutboxEvent(ctx, sqlcstore.InsertOutboxEventParams{
		TenantID: tenantID, EventType: eventType, Payload: json.RawMessage(payload),
	})
	if err != nil {
		return 0, err
	}
	return uint64(id), nil
}

// ClaimPendingOutbox claims up to limit pending events for one worker and
// returns them. limit <= 0 means 100.
//
// The claim is the concurrency control. Two relays running at once must not
// deliver the same event twice, so this is an UPDATE ... FOR UPDATE SKIP LOCKED
// rather than a SELECT: the row moves to "processing" inside the same
// statement, and a competing worker skips it. The worker publishes every
// tenant's events, so the claim runs on the platform identity.
func (r *TenantRepository) ClaimPendingOutbox(ctx context.Context, workerID string, limit int32) ([]OutboxEvent, error) {
	if limit <= 0 {
		limit = 100
	}
	if workerID == "" {
		return nil, fmt.Errorf("outbox claim requires a worker id")
	}
	var items []OutboxEvent
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		rows, err := sqlcstore.New(tx).ClaimPendingOutbox(ctx, sqlcstore.ClaimPendingOutboxParams{
			WorkerID: workerID, BatchSize: limit,
		})
		if err != nil {
			return err
		}
		items = make([]OutboxEvent, 0, len(rows))
		for _, row := range rows {
			items = append(items, OutboxEvent{
				ID: uint64(row.ID), TenantID: row.TenantID, EventType: row.EventType,
				Payload: append([]byte(nil), row.Payload...), CreatedAt: row.CreatedAt,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []OutboxEvent{}
	}
	return items, nil
}

// ReclaimStaleOutbox returns events whose worker stopped reporting back, so a
// crashed process cannot strand a row in "processing" forever.
func (r *TenantRepository) ReclaimStaleOutbox(ctx context.Context, leaseSeconds int32) (int64, error) {
	if leaseSeconds <= 0 {
		leaseSeconds = 600
	}
	var affected int64
	err := r.platformTx(ctx, func(ctx context.Context, tx *Tx) error {
		var err error
		affected, err = sqlcstore.New(tx).ReclaimStaleOutbox(ctx, leaseSeconds)
		return err
	})
	return affected, err
}

// MarkOutboxSent marks one pending event as sent. A missing or already-sent
// row is ErrNotFound. The caller supplies the transaction for the event's tenant.
func (r *TenantRepository) MarkOutboxSent(ctx context.Context, id uint64) error {
	affected, err := r.q(ctx).MarkOutboxSent(ctx, int64(id))
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrNotFound
	}
	return nil
}

// MarkOutboxFailed records one failed delivery. The row stays pending with a
// backoff until the eighth failure, which dead-letters it. last_error is
// clipped to the column width. A missing or already-finished row is a no-op.
func (r *TenantRepository) MarkOutboxFailed(ctx context.Context, id uint64, errMsg string) error {
	return r.q(ctx).MarkOutboxFailed(ctx, sqlcstore.MarkOutboxFailedParams{
		ID: int64(id), LastError: clipRunes(errMsg, 1000),
	})
}

// clipRunes keeps at most max characters so a long error still fits a varchar column.
func clipRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	n := 0
	for i := range s {
		if n == max {
			return s[:i]
		}
		n++
	}
	return s
}

func membershipFrom(id int64, code, name string) TenantMembership {
	return TenantMembership{ID: uint64(id), Code: code, Name: name}
}
