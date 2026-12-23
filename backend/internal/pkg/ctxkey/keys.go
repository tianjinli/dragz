// Package ctxkey defines the request-scoped context keys shared by the
// middleware chain and the handlers.
package ctxkey

import (
	"context"
	"database/sql"
	"sync"
)

// key is an unexported type so a context key from this package can never
// collide with one written by another package.
type key int

// Request-scoped context keys. They are set by the middleware chain and read by
// the handlers; nothing else should write them.
const (
	// UserID holds the authenticated user id.
	UserID key = iota + 1
	// Username holds the authenticated username, kept for audit logging.
	Username
	// Translator holds the request-scoped localizer.
	Translator
	// TenantID holds the tenant the request is acting inside. Zero means the
	// platform domain (no tenant selected).
	TenantID
	// HostTenantID is the tenant implied by the request Host. It is absent
	// when the host is a platform host or does not resolve.
	HostTenantID
	// Tx holds the *sql.Tx the store should use for this request.
	Tx
	// RLSBypass is true when the caller may see every tenant. Startup and the
	// bootstrap administrator set it; request handlers do not.
	RLSBypass
	// MustChangePassword is set from the session user on every authenticated
	// request.
	MustChangePassword
	// ImpersonationID is the sys_tenant_impersonation row an access token was
	// minted against (AUDIT-TENANT-004). Absent for normal login tokens.
	ImpersonationID
	// TxOutcome holds the *TxVerdict the tenant hook mutates once the request
	// transaction reaches a verdict. The audit middleware reads it after the
	// whole chain unwinds (AUDIT-500R-001).
	TxOutcome
	// AfterCommit holds the *AfterCommitHooks the tenant hook runs once the
	// request transaction commits. Work that reads committed rows (permission
	// policy reloads) must be deferred here: the hook opens the transaction
	// around the handler, so inside the handler the mutation is still invisible
	// to a reader on another connection.
	AfterCommit
	// AuditFinalizer holds the *AuditFinalizer the tenant hook runs once the
	// request transaction reaches a verdict, so audit rows observe the real
	// commit/rollback outcome (AUDIT-500R-001).
	AuditFinalizerKey
)

// AfterCommitHooks collects work that may only run after the request
// transaction commits. Rollback paths simply drop the holder, so a failed
// request never applies side effects that depend on its writes.
type AfterCommitHooks struct {
	mu    sync.Mutex
	hooks []func()
}

// Do registers fn to run after a successful commit. A nil holder is a no-op.
func (h *AfterCommitHooks) Do(fn func()) {
	if h == nil || fn == nil {
		return
	}
	h.mu.Lock()
	h.hooks = append(h.hooks, fn)
	h.mu.Unlock()
}

// Run executes every registered hook once. It is called by the tenant hook
// after a successful commit; hooks are cleared so a retry cannot run twice.
func (h *AfterCommitHooks) Run() {
	if h == nil {
		return
	}
	h.mu.Lock()
	hooks := h.hooks
	h.hooks = nil
	h.mu.Unlock()
	for _, fn := range hooks {
		fn()
	}
}

// TxVerdict records how the request transaction ended. The tenant hook owns
// the transaction and writes the verdict; the audit middleware reads it from
// a deferred callback that runs after the hook committed or rolled back, so
// the audit row describes the business outcome instead of the handler's
// optimistic status code.
type TxVerdict struct {
	Committed bool
}

// AuditFinalizer carries the deferred audit write from the audit middleware
// out to the tenant hook, which owns the transaction and knows when it has
// committed or rolled back. Run executes the registered write at most once.
type AuditFinalizer struct {
	mu   sync.Mutex
	fn   func()
	done bool
}

func (f *AuditFinalizer) Set(fn func()) {
	if f == nil || fn == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fn = fn
}

func (f *AuditFinalizer) Run() {
	if f == nil {
		return
	}
	f.mu.Lock()
	fn := f.fn
	f.fn = nil
	f.done = true
	f.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func WithAuditFinalizer(ctx context.Context, f *AuditFinalizer) context.Context {
	return context.WithValue(ctx, AuditFinalizerKey, f)
}

func AuditFinalizerFrom(ctx context.Context) *AuditFinalizer {
	if ctx == nil {
		return nil
	}
	f, _ := ctx.Value(AuditFinalizerKey).(*AuditFinalizer)
	return f
}

// WithUserID stores the authenticated user id. The middleware chain sets it
// once per request; audit columns read it through UserIDFrom.
func WithUserID(ctx context.Context, id uint64) context.Context {
	return context.WithValue(ctx, UserID, id)
}

// UserIDFrom reads the user id stored by WithUserID. A missing value reports
// false, which audit columns treat as "no user context" and record as 0.
func UserIDFrom(ctx context.Context) (uint64, bool) {
	if ctx == nil {
		return 0, false
	}
	id, ok := ctx.Value(UserID).(uint64)
	return id, ok && id > 0
}

// WithTenantID stores the tenant the rest of the request should use.
func WithTenantID(ctx context.Context, id uint64) context.Context {
	return context.WithValue(ctx, TenantID, id)
}

// WithHostTenantID stores the tenant resolved from the request Host.
func WithHostTenantID(ctx context.Context, id uint64) context.Context {
	return context.WithValue(ctx, HostTenantID, id)
}

// HostTenantIDFrom reads the tenant stored by WithHostTenantID.
func HostTenantIDFrom(ctx context.Context) (uint64, bool) {
	if ctx == nil {
		return 0, false
	}
	id, ok := ctx.Value(HostTenantID).(uint64)
	return id, ok
}

// TenantIDFrom reads the tenant stored by WithTenantID.
func TenantIDFrom(ctx context.Context) (uint64, bool) {
	if ctx == nil {
		return 0, false
	}
	id, ok := ctx.Value(TenantID).(uint64)
	return id, ok
}

// WithTx attaches the transaction later store calls should run on.
func WithTx(ctx context.Context, tx *sql.Tx) context.Context {
	return context.WithValue(ctx, Tx, tx)
}

// TxFrom returns the transaction stored by WithTx.
func TxFrom(ctx context.Context) (*sql.Tx, bool) {
	if ctx == nil {
		return nil, false
	}
	tx, ok := ctx.Value(Tx).(*sql.Tx)
	return tx, ok && tx != nil
}

// WithoutTx drops any transaction stored by WithTx.
//
// Platform work uses this before opening its own transaction on the platform
// pool. Without it, *DB.BeginTx would see the request transaction and open a
// savepoint on it instead — silently running cross-tenant SQL on the
// application role's connection, which is exactly what the separate platform
// identity exists to prevent.
func WithoutTx(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	if _, ok := TxFrom(ctx); !ok {
		return ctx
	}
	return context.WithValue(ctx, Tx, (*sql.Tx)(nil))
}

// WithRLSBypass marks the context as allowed to ignore tenant row filters.
func WithRLSBypass(ctx context.Context, bypass bool) context.Context {
	return context.WithValue(ctx, RLSBypass, bypass)
}

// RLSBypassFrom reports whether WithRLSBypass stored true.
func RLSBypassFrom(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	bypass, _ := ctx.Value(RLSBypass).(bool)
	return bypass
}

// WithMustChangePassword records whether the session user still needs to
// replace the initial password. Only the JWT authentication branch sets it.
func WithMustChangePassword(ctx context.Context, required bool) context.Context {
	return context.WithValue(ctx, MustChangePassword, required)
}

// WithImpersonationID stores the impersonation grant a token is bound to.
// Only the JWT authentication branch sets it, from the imp claim.
func WithImpersonationID(ctx context.Context, id uint64) context.Context {
	return context.WithValue(ctx, ImpersonationID, id)
}

// ImpersonationIDFrom reports the bound impersonation grant. ok is false for
// tokens that were not minted through the impersonation flow.
func ImpersonationIDFrom(ctx context.Context) (id uint64, ok bool) {
	if ctx == nil {
		return 0, false
	}
	id, ok = ctx.Value(ImpersonationID).(uint64)
	return id, ok
}

// WithTxOutcome stores the transaction outcome holder for this request.
func WithTxOutcome(ctx context.Context, outcome *TxVerdict) context.Context {
	return context.WithValue(ctx, TxOutcome, outcome)
}

// TxOutcomeFrom reports the holder. nil means no request transaction is
// managed by the tenant hook (public routes, tests).
func TxOutcomeFrom(ctx context.Context) *TxVerdict {
	if ctx == nil {
		return nil
	}
	outcome, _ := ctx.Value(TxOutcome).(*TxVerdict)
	return outcome
}

// WithAfterCommit stores the post-commit hook holder for this request.
func WithAfterCommit(ctx context.Context, hooks *AfterCommitHooks) context.Context {
	return context.WithValue(ctx, AfterCommit, hooks)
}

// AfterCommitFrom reports the post-commit holder. nil means no request
// transaction is managed by the tenant hook; callers should run their side
// effect immediately in that case.
func AfterCommitFrom(ctx context.Context) *AfterCommitHooks {
	if ctx == nil {
		return nil
	}
	hooks, _ := ctx.Value(AfterCommit).(*AfterCommitHooks)
	return hooks
}

// MustChangePasswordFrom reports the flag stored by WithMustChangePassword.
// ok is false for unauthenticated requests.
func MustChangePasswordFrom(ctx context.Context) (required bool, ok bool) {
	if ctx == nil {
		return false, false
	}
	required, ok = ctx.Value(MustChangePassword).(bool)
	return required, ok
}
