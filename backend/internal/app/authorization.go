package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/zeromicro/go-zero/core/logx"

	"dragz-admin/backend/internal/pkg/casbinx"
	"dragz-admin/backend/internal/pkg/ctxkey"
)

const (
	permissionCachePrefix = "cache:perm:user:"

	// permissionEpochKey tracks the enforcer's policy generation. Every
	// ReloadAuthorization publishes a new epoch; each replica polls it on the
	// plugin watch tick and rebuilds its enforcer when it moved, so a grant,
	// plan or plugin change served by one replica converges everywhere within
	// one interval instead of living forever on the replicas that never serve
	// a mutation themselves.
	permissionEpochKey = "cache:perm:epoch"
)

// epochStore is the cache surface the permission epoch needs. *redisstore.Redis
// satisfies it; tests inject a fake through Context.epochStoreOverride.
type epochStore interface {
	Get(key string) (string, error)
	Set(key, value string) error
}

// ReloadAuthorization rebuilds the Casbin policy set from the database. It must run after the plugin startup DDL, because the policy query joins sys_plugin.
// The reload always bypasses row-level security and ignores any request transaction, so one tenant's session cannot replace the enforcer with a partial policy set.
func (c *Context) ReloadAuthorization(ctx context.Context) error {
	if err := c.reloadPolicies(ctx); err != nil {
		return err
	}
	c.publishPermissionEpoch()
	return nil
}

// reloadPolicies rebuilds the in-memory Casbin policy set from the database
// without publishing an epoch. The reload always bypasses row-level security
// and ignores any request transaction, so one tenant's session cannot replace
// the enforcer with a partial policy set.
func (c *Context) reloadPolicies(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx = ctxkey.WithTx(ctx, nil)
	ctx = ctxkey.WithRLSBypass(ctx, true)
	policies, err := c.Auth.ListCasbinPolicies(ctx)
	if err != nil {
		return err
	}
	if c.Casbin == nil {
		return fmt.Errorf("casbin enforcer is not initialized")
	}
	casbinPolicies := make([]casbinx.Policy, 0, len(policies))
	for _, policy := range policies {
		casbinPolicies = append(casbinPolicies, casbinx.Policy{
			RoleID:         policy.RoleID,
			TenantID:       policy.TenantID,
			PermissionCode: policy.PermissionCode,
		})
	}
	return c.Casbin.ReplacePolicies(casbinPolicies)
}

// publishPermissionEpoch stamps a new policy generation locally and (best
// effort) into Redis, where the other replicas' watchers pick it up.
func (c *Context) publishPermissionEpoch() {
	epoch := strconv.FormatInt(time.Now().UnixNano(), 10)
	if store := c.epochStore(); store != nil {
		if err := store.Set(permissionEpochKey, epoch); err != nil {
			logx.Errorf("publish permission epoch: %v", err)
		}
	}
	c.authzEpoch.Store(epoch)
}

// epochStore resolves the cache used for the epoch: tests may inject a fake
// through epochStoreOverride; production falls back to the shared Redis.
func (c *Context) epochStore() epochStore {
	if c.epochStoreOverride != nil {
		return c.epochStoreOverride
	}
	return c.Cache
}

// RefreshAuthorizationIfStale rebuilds the enforcer when another replica has
// published a newer policy epoch. It runs on the plugin watch tick; a
// transient cache error or an absent key keeps the current policy set. The
// observed epoch is stored WITHOUT re-publishing, so replicas converge instead
// of ping-ponging reloads at each other.
func (c *Context) RefreshAuthorizationIfStale(ctx context.Context) error {
	store := c.epochStore()
	if store == nil {
		return nil
	}
	epoch, err := store.Get(permissionEpochKey)
	if err != nil || epoch == "" {
		return nil
	}
	if current, ok := c.authzEpoch.Load().(string); ok && current == epoch {
		return nil
	}
	if err := c.reloadPolicies(ctx); err != nil {
		return err
	}
	c.authzEpoch.Store(epoch)
	return nil
}

// UserRoleIDs returns the enabled roles of a user inside the tenant on ctx,
// which is the subject set the enforcer is asked about.
func (c *Context) UserRoleIDs(ctx context.Context, userID uint64) ([]uint64, error) {
	tenantID, _ := ctxkey.TenantIDFrom(ctx)
	return c.Auth.UserRoleIDs(ctx, userID, tenantID)
}

// PermissionAllowed decides whether a user holds a permission code. A super administrator short-circuits to true; otherwise the user's role list is read from a short-lived Redis cache and evaluated against the in-memory enforcer.
func (c *Context) PermissionAllowed(ctx context.Context, userID uint64, superAdmin bool, permission string) (bool, error) {
	if superAdmin {
		return true, nil
	}
	tenantID, _ := ctxkey.TenantIDFrom(ctx)
	if cached, ok, err := c.cachedPermissionAllowed(ctx, userID, tenantID, permission); err != nil {
		return false, err
	} else if ok {
		return cached, nil
	}
	roleIDs, err := c.Auth.UserRoleIDs(ctx, userID, tenantID)
	if err != nil {
		return false, err
	}
	allowed := c.Casbin != nil && c.Casbin.AllowAny(roleIDs, tenantID, permission)
	if err := c.cacheUserPermissions(ctx, userID, tenantID, roleIDs); err != nil {
		return allowed, err
	}
	return allowed, nil
}

// PermissionCacheKeyPattern is the scan pattern that matches every permission
// cache entry of one tenant. Tenant comes before user in the key so the pattern
// cannot reach into another tenant's namespace.
func PermissionCacheKeyPattern(tenantID uint64) string {
	return fmt.Sprintf("%s%d:*", permissionCachePrefix, tenantID)
}

// PermissionCacheKeyPrefix is the literal namespace of one tenant's cache keys.
func PermissionCacheKeyPrefix(tenantID uint64) string {
	return fmt.Sprintf("%s%d:", permissionCachePrefix, tenantID)
}

// permissionCacheKey namespaces by tenant first. The cache administration
// endpoints scan by prefix, so a user-first key would let one tenant list and
// delete another tenant's entries.
func permissionCacheKey(userID, tenantID uint64) string {
	return fmt.Sprintf("%s%d:%d", permissionCachePrefix, tenantID, userID)
}

func (c *Context) cachedPermissionAllowed(ctx context.Context, userID, tenantID uint64, permission string) (bool, bool, error) {
	if c.Cache == nil {
		return false, false, nil
	}
	value, err := c.Cache.Get(permissionCacheKey(userID, tenantID))
	if err != nil || value == "" {
		return false, false, nil
	}
	var roleIDs []uint64
	if err := json.Unmarshal([]byte(value), &roleIDs); err != nil {
		return false, false, nil
	}
	return c.Casbin.AllowAny(roleIDs, tenantID, permission), true, nil
}

func (c *Context) cacheUserPermissions(ctx context.Context, userID, tenantID uint64, roleIDs []uint64) error {
	if c.Cache == nil {
		return nil
	}
	payload, err := json.Marshal(roleIDs)
	if err != nil {
		return err
	}
	return c.Cache.Setex(permissionCacheKey(userID, tenantID), string(payload), 300)
}

// InvalidateUserPermissionCache drops the cached role list of one user, which is how a grant change takes effect immediately.
func (c *Context) InvalidateUserPermissionCache(userID uint64) {
	if c.Cache == nil {
		return
	}
	if keys, err := c.Cache.Keys(permissionCachePrefix + "*:" + fmt.Sprint(userID)); err == nil && len(keys) > 0 {
		_, _ = c.Cache.Del(keys...)
	}
}

// InvalidateTenantPermissionCache drops every cached role list of one tenant.
// A role status flip changes which roles UserRoleIDs returns, so a user whose
// cache was filled while the role was disabled would keep getting an empty
// role set — and therefore be denied — after the role is enabled again until
// the TTL expires. Status flips are rare, so clearing the tenant namespace is
// cheaper than tracking every holder of the role.
func (c *Context) InvalidateTenantPermissionCache(tenantID uint64) {
	if c.Cache == nil || tenantID == 0 {
		return
	}
	keys, err := c.Cache.Keys(PermissionCacheKeyPattern(tenantID))
	if err != nil || len(keys) == 0 {
		return
	}
	_, _ = c.Cache.Del(keys...)
}

// AfterRoleGrantsChanged reloads the policies and drops the cache of the given users. It is the single entry point every grant mutation calls.
func (c *Context) AfterRoleGrantsChanged(ctx context.Context, userIDs ...uint64) error {
	if err := c.ReloadAuthorization(ctx); err != nil {
		return err
	}
	for _, userID := range userIDs {
		c.InvalidateUserPermissionCache(userID)
	}
	return nil
}
