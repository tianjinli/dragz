package member

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/pkg/ctxkey"
	"dragz-admin/backend/internal/store"
	sqlcstore "dragz-admin/backend/internal/store/sqlc"
	"dragz-admin/backend/migrations"
	"dragz-admin/backend/platform/eventbus"
)

const (
	pgTestDB = "dragz_member_p1_it"
	tenantA  = uint64(1001)
	tenantB  = uint64(1002)
)

// setupMemberPG applies the core baseline and the member plugin migration into
// a disposable database with production-grade RLS identities:
// dragz_migrate owns the schema, dragz_app is RLS-bound, dragz_platform has
// BYPASSRLS. Skipped unless DRAGZ_VERIFY_DSN points at a disposable server.
func setupMemberPG(t *testing.T) (*app.Context, func()) {
	t.Helper()
	dsn := os.Getenv("DRAGZ_VERIFY_DSN")
	if dsn == "" {
		t.Skip("DRAGZ_VERIFY_DSN not set; skipping member PG integration test")
	}
	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("parse DSN: %v", err)
	}
	password, _ := parsed.User.Password()
	adminUser := parsed.User.Username()

	withIdentity := func(user, pass, dbName string) string {
		u := *parsed
		u.User = url.UserPassword(user, pass)
		u.Path = "/" + dbName
		return u.String()
	}
	adminDSN := withIdentity(adminUser, password, "postgres")
	admin, err := store.OpenPostgres(adminDSN)
	if err != nil {
		t.Fatalf("open admin: %v", err)
	}
	t.Cleanup(func() { _ = admin.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	// A disposable server (CI service container, fresh cluster) only has the
	// bootstrap superuser; the three runtime identities come from
	// deploy/postgres-init.sql. Create any missing role here so the suite is
	// self-contained. Existing roles are left untouched.
	if _, err := admin.ExecContext(ctx, `
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'dragz_app') THEN
    CREATE ROLE dragz_app LOGIN PASSWORD 'dragz_app' NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE;
  END IF;
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'dragz_migrate') THEN
    CREATE ROLE dragz_migrate LOGIN PASSWORD 'dragz_migrate' NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE;
  END IF;
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'dragz_platform') THEN
    CREATE ROLE dragz_platform LOGIN PASSWORD 'dragz_platform' NOSUPERUSER BYPASSRLS NOCREATEDB NOCREATEROLE;
  END IF;
END
$$;`); err != nil {
		t.Fatalf("bootstrap roles: %v", err)
	}
	if _, err := admin.ExecContext(ctx, `DROP DATABASE IF EXISTS `+pgTestDB); err != nil {
		t.Fatalf("drop test db: %v", err)
	}
	if _, err := admin.ExecContext(ctx, `CREATE DATABASE `+pgTestDB); err != nil {
		t.Fatalf("create test db: %v", err)
	}
	cleanup := func() {
		_, _ = admin.ExecContext(context.Background(), `DROP DATABASE IF EXISTS `+pgTestDB)
	}
	t.Cleanup(cleanup)

	// Mirror deploy/postgres-init.sql for this disposable database: hand the
	// public schema to dragz_migrate and pre-grant runtime privileges so
	// objects created by migrations are reachable by dragz_app/platform.
	ownerDB, err := store.OpenPostgres(withIdentity(adminUser, password, pgTestDB))
	if err != nil {
		t.Fatalf("open test db owner: %v", err)
	}
	t.Cleanup(func() { _ = ownerDB.Close() })
	for _, stmt := range []string{
		`ALTER SCHEMA public OWNER TO dragz_migrate`,
		`GRANT CREATE, USAGE ON SCHEMA public TO dragz_migrate`,
		`GRANT USAGE ON SCHEMA public TO dragz_app, dragz_platform`,
		`ALTER DEFAULT PRIVILEGES FOR ROLE dragz_migrate IN SCHEMA public
		   GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO dragz_app, dragz_platform`,
		`ALTER DEFAULT PRIVILEGES FOR ROLE dragz_migrate IN SCHEMA public
		   GRANT USAGE, SELECT ON SEQUENCES TO dragz_app, dragz_platform`,
	} {
		if _, err := ownerDB.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("bootstrap privileges (%s): %v", stmt, err)
		}
	}

	migrateDSN := withIdentity("dragz_migrate", "dragz_migrate", pgTestDB)
	appDSN := withIdentity("dragz_app", "dragz_app", pgTestDB)
	platformDSN := withIdentity("dragz_platform", "dragz_platform", pgTestDB)
	migrateDB, err := store.OpenPostgres(migrateDSN)
	if err != nil {
		t.Fatalf("open migrate identity: %v", err)
	}
	t.Cleanup(func() { _ = migrateDB.Close() })
	appDB, err := store.OpenPostgres(appDSN)
	if err != nil {
		t.Fatalf("open app identity: %v", err)
	}
	t.Cleanup(func() { _ = appDB.Close() })
	platformDB, err := store.OpenPostgres(platformDSN)
	if err != nil {
		t.Fatalf("open platform identity: %v", err)
	}
	t.Cleanup(func() { _ = platformDB.Close() })
	core, err := migrations.List()
	if err != nil {
		t.Fatalf("list core migrations: %v", err)
	}
	for _, file := range core {
		if _, err := migrateDB.ExecContext(ctx, file.SQL); err != nil {
			t.Fatalf("apply core %s: %v", file.Version, err)
		}
	}
	pluginMigs := (Plugin{}).Migrations()
	if len(pluginMigs) == 0 {
		t.Fatal("member plugin has no migrations")
	}
	for _, mig := range pluginMigs {
		script := "BEGIN;\nSELECT set_config('app.rls_bypass', 'on', true);\n" + mig.SQL + "\nCOMMIT;"
		if _, err := migrateDB.ExecContext(ctx, script); err != nil {
			t.Fatalf("apply member migration %s: %v", mig.Version, err)
		}
	}
	for _, role := range []string{"dragz_app", "dragz_platform"} {
		for _, stmt := range []string{
			`GRANT USAGE ON SCHEMA public TO ` + role,
			`GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO ` + role,
			`GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO ` + role,
		} {
			if _, err := migrateDB.ExecContext(ctx, stmt); err != nil {
				t.Fatalf("grant %s: %v", stmt, err)
			}
		}
	}
	// Tenant settings and a default level for both tenants. SET LOCAL is
	// transaction-scoped, so seeding happens inside one bypass transaction.
	seedCtx := ctxkey.WithRLSBypass(ctxkey.WithTenantID(ctx, tenantA), true)
	seedTx, err := migrateDB.BeginTx(seedCtx, nil)
	if err != nil {
		t.Fatalf("seed begin: %v", err)
	}
	seedCtx = ctxkey.WithTx(seedCtx, seedTx.Tx)
	// Base settings as the plugin center would sync them from Meta.TenantSettings.
	for _, pair := range []struct{ key, value string }{
		{SettingPointsPerYuan, "1"}, {SettingGrowthPerYuan, "1"},
	} {
		if _, err := seedTx.ExecContext(seedCtx,
			`INSERT INTO sys_config (config_group, config_key, name, config_value, default_value, tenant_overridable, owner_plugin)
			 VALUES ('member', $1, $1, $2, $2, TRUE, 'member')`, pair.key, pair.value); err != nil {
			t.Fatalf("seed base config: %v", err)
		}
	}
	for _, tenantID := range []uint64{tenantA, tenantB} {
		for _, pair := range []struct{ key, value string }{
			{SettingPointsPerYuan, "2"}, {SettingGrowthPerYuan, "1"},
		} {
			if _, err := seedTx.ExecContext(seedCtx,
				`INSERT INTO sys_tenant_config (tenant_id, config_group, config_key, config_value) VALUES ($1, 'member', $2, $3)`,
				tenantID, pair.key, pair.value); err != nil {
				t.Fatalf("seed config: %v", err)
			}
		}
	}
	q := store.Queries(seedCtx, migrateDB)
	for _, tenantID := range []uint64{tenantA, tenantB} {
		if _, err := q.CreateMemberLevel(seedCtx, sqlcstore.CreateMemberLevelParams{
			TenantID: tenantID, Code: "basic", Name: "普通会员", MinGrowth: 0,
			DiscountRate: "100.00", PointsRate: "1.00", Benefits: []byte(`[]`),
			IsDefault: true, Enabled: true,
		}); err != nil {
			t.Fatalf("seed default level: %v", err)
		}
		if _, err := q.CreateMemberLevel(seedCtx, sqlcstore.CreateMemberLevelParams{
			TenantID: tenantID, Code: "gold", Name: "黄金会员", MinGrowth: 100,
			DiscountRate: "95.00", PointsRate: "2.00", Benefits: []byte(`[]`),
			Enabled: true,
		}); err != nil {
			t.Fatalf("seed gold level: %v", err)
		}
	}
	if err := seedTx.Commit(); err != nil {
		t.Fatalf("seed commit: %v", err)
	}

	appCtx := &app.Context{
		DB:         appDB,
		PlatformDB: platformDB,
		Auth:       store.NewAuthRepository(appDB),
		Bus:        eventbus.New(),
	}
	return appCtx, cleanup
}

func txCtxFor(t *testing.T, db *store.DB, tenantID uint64, bypass bool) (context.Context, *store.Tx) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	ctx = ctxkey.WithRLSBypass(ctxkey.WithTenantID(ctx, tenantID), bypass)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	t.Cleanup(func() { _ = tx.Rollback() })
	return ctxkey.WithTx(ctx, tx.Tx), tx
}

func TestMemberP1EndToEndAgainstPostgres(t *testing.T) {
	appCtx, _ := setupMemberPG(t)
	svc := NewService(appCtx, appCtx.DB)

	// 1. Two tenants create a member with the same mobile: one global account,
	//    two independent tenant relationships.
	ctxA, txA := txCtxFor(t, appCtx.DB, tenantA, false)
	memberA, err := svc.JoinMember(ctxA, tenantA, "13800001111", SourceManual, "A 店会员", 1)
	if err != nil {
		t.Fatalf("join tenant A: %v", err)
	}
	if err := txA.Commit(); err != nil {
		t.Fatalf("commit A: %v", err)
	}
	ctxB, txB := txCtxFor(t, appCtx.DB, tenantB, false)
	memberB, err := svc.JoinMember(ctxB, tenantB, "13800001111", SourceManual, "B 店会员", 1)
	if err != nil {
		t.Fatalf("join tenant B: %v", err)
	}
	if err := txB.Commit(); err != nil {
		t.Fatalf("commit B: %v", err)
	}
	if memberA.ID != memberB.ID {
		t.Fatalf("same mobile created two global accounts: %d vs %d", memberA.ID, memberB.ID)
	}
	memberID := memberA.ID
	if memberA.LevelCode != "basic" || memberB.LevelCode != "basic" {
		t.Fatalf("default level not applied: %+v / %+v", memberA, memberB)
	}

	// 2. RLS: tenant A's app connection cannot see tenant B's membership or ledger.
	readA, readTxA := txCtxFor(t, appCtx.DB, tenantA, false)
	readB, _ := txCtxFor(t, appCtx.DB, tenantB, false)
	var linkCount int
	if err := readTxA.QueryRowContext(readA,
		`SELECT COUNT(*) FROM member_tenant_member WHERE member_user_id = $1`, memberID).Scan(&linkCount); err != nil || linkCount != 1 {
		t.Fatalf("RLS link count for tenant A = %d, err = %v, want 1", linkCount, err)
	}
	var userMobile string
	if err := readTxA.QueryRowContext(readA,
		`SELECT mobile FROM member_user WHERE id = $1`, memberID).Scan(&userMobile); err != nil || userMobile != "13800001111" {
		t.Fatalf("global member_user mobile = %q, err = %v", userMobile, err)
	}

	// 3. ApplyValue: idempotency, upgrade boundary, append-only ledger.
	ctxAdjust, txAdjust := txCtxFor(t, appCtx.DB, tenantA, false)
	qAdjust := store.Queries(ctxAdjust, appCtx.DB)
	res, err := svc.ApplyValue(ctxAdjust, qAdjust, ApplyValueInput{
		TenantID: tenantA, MemberUserID: memberID, BizType: BizAdminAdjust,
		BizNo: "adj-1", PointsDelta: 150, GrowthDelta: 120, Remark: "活动补偿",
	})
	if err != nil || res.GrowthAfter != 120 || !res.LevelChanged || res.LevelIDAfter == 0 {
		t.Fatalf("apply adjust = %+v, err = %v", res, err)
	}
	again, err := svc.ApplyValue(ctxAdjust, qAdjust, ApplyValueInput{
		TenantID: tenantA, MemberUserID: memberID, BizType: BizAdminAdjust,
		BizNo: "adj-1", PointsDelta: 150, GrowthDelta: 120,
	})
	if err != nil || !again.Idempotent || again.PointsAfter != 150 {
		t.Fatalf("idempotent replay = %+v, err = %v", again, err)
	}
	if _, err := svc.ApplyValue(ctxAdjust, qAdjust, ApplyValueInput{
		TenantID: tenantA, MemberUserID: memberID, BizType: BizAdminAdjust,
		PointsDelta: -151,
	}); !errors.Is(err, ErrInsufficientPoints) {
		t.Fatalf("insufficient points error = %v", err)
	}
	if err := txAdjust.Commit(); err != nil {
		t.Fatalf("commit adjust: %v", err)
	}
	detailA, err := svc.Repo().GetMemberDetail(readA, tenantA, memberID)
	if err != nil || detailA.Points != 150 || detailA.Growth != 120 || detailA.LevelCode != "gold" {
		t.Fatalf("tenant A detail after adjust = %+v, err = %v", detailA, err)
	}
	detailB, err := svc.Repo().GetMemberDetail(readB, tenantB, memberID)
	if err != nil || detailB.Points != 0 || detailB.Growth != 0 {
		t.Fatalf("tenant B assets leaked: %+v, err = %v", detailB, err)
	}
	// Ledger is append-only.
	if _, err := appCtx.PlatformDB.ExecContext(context.Background(), `UPDATE member_ledger SET points_after = 0`); err == nil {
		t.Fatal("member_ledger must reject UPDATE")
	}

	// 4. Remove and rejoin revives the same row with assets kept.
	ctxRemove, txRemove := txCtxFor(t, appCtx.DB, tenantA, false)
	if err := svc.Repo().SoftDeleteMemberTenantLink(ctxRemove, tenantA, memberID, 1); err != nil {
		t.Fatalf("remove member: %v", err)
	}
	if err := txRemove.Commit(); err != nil {
		t.Fatalf("commit remove: %v", err)
	}
	ctxRejoin, txRejoin := txCtxFor(t, appCtx.DB, tenantA, false)
	revived, err := svc.JoinMember(ctxRejoin, tenantA, "13800001111", SourceImport, "回归", 1)
	if err != nil {
		t.Fatalf("rejoin member: %v", err)
	}
	if err := txRejoin.Commit(); err != nil {
		t.Fatalf("commit rejoin: %v", err)
	}
	if revived.ID != memberID || revived.Points != 150 || revived.Growth != 120 || revived.Source != SourceImport {
		t.Fatalf("revived member = %+v", revived)
	}
	var liveLinks int
	if err := appCtx.PlatformDB.QueryRowContext(context.Background(),
		`SELECT COUNT(*) FROM member_tenant_member WHERE tenant_id = $1 AND member_user_id = $2`, tenantA, memberID).Scan(&liveLinks); err != nil || liveLinks != 1 {
		t.Fatalf("rejoin created extra rows: %d, err = %v", liveLinks, err)
	}

	// 5. Eventbus: mall.order.paid / refunded with an explicit tenant_id must
	//    only touch that tenant, honour idempotency and clamp refunds at zero.
	svc.SubscribeEvents()
	payload := map[string]any{
		"tenant_id": tenantA, "order_no": "ORD-1", "member_user_id": memberID,
		"pay_amount_fen": uint64(1000), // 10 元 × 2 pointsPerYuan × 2.00 gold rate = 40 points, 10 growth
	}
	if err := appCtx.Bus.Publish(context.Background(), eventbus.Event{Name: EventOrderPaid, Payload: payload}); err != nil {
		t.Fatalf("publish order paid: %v", err)
	}
	if err := appCtx.Bus.Publish(context.Background(), eventbus.Event{Name: EventOrderPaid, Payload: payload}); err != nil {
		t.Fatalf("republish order paid: %v", err)
	}
	afterPaid, err := svc.Repo().GetMemberDetail(readA, tenantA, memberID)
	if err != nil || afterPaid.Points != 190 || afterPaid.Growth != 130 {
		t.Fatalf("after paid (expect 190/130) = %+v, err = %v", afterPaid, err)
	}
	afterPaidB, err := svc.Repo().GetMemberDetail(readB, tenantB, memberID)
	if err != nil || afterPaidB.Points != 0 {
		t.Fatalf("order event leaked into tenant B: %+v", afterPaidB)
	}
	refund := map[string]any{
		"tenant_id": tenantA, "order_no": "ORD-1", "refund_no": "RF-1",
		"member_user_id": memberID, "refund_amount_fen": uint64(100000),
	}
	if err := appCtx.Bus.Publish(context.Background(), eventbus.Event{Name: EventOrderRefunded, Payload: refund}); err != nil {
		t.Fatalf("publish refund: %v", err)
	}
	afterRefund, err := svc.Repo().GetMemberDetail(readA, tenantA, memberID)
	if err != nil || afterRefund.Points != 0 || afterRefund.Growth != 0 {
		t.Fatalf("refund must clamp at zero: %+v, err = %v", afterRefund, err)
	}
}

func TestSocialUserTypeIsolationAgainstPostgres(t *testing.T) {
	appCtx, _ := setupMemberPG(t)
	ctx := ctxkey.WithRLSBypass(context.Background(), true)

	// One admin provider and one member provider.
	var adminProviderID, memberProviderID uint64
	if err := appCtx.PlatformDB.QueryRowContext(ctx,
		`INSERT INTO sys_social_provider (user_type, provider_type, name, client_id, client_secret_encrypted, callback_url)
		 VALUES ('admin', 'wechat', '后台微信', 'admin-id', 'secret', 'https://example.com/admin') RETURNING id`).Scan(&adminProviderID); err != nil {
		t.Fatalf("admin provider: %v", err)
	}
	if err := appCtx.PlatformDB.QueryRowContext(ctx,
		`INSERT INTO sys_social_provider (user_type, provider_type, name, client_id, client_secret_encrypted, callback_url)
		 VALUES ('member', 'wechat_mini', '会员小程序', 'member-id', 'secret', 'https://example.com/member') RETURNING id`).Scan(&memberProviderID); err != nil {
		t.Fatalf("member provider: %v", err)
	}

	// Same numeric user_id (5) in both domains: admin binding must never see
	// the member binding, and vice versa.
	if _, err := appCtx.PlatformDB.ExecContext(ctx,
		`INSERT INTO sys_social_user (user_type, user_id, provider_id, external_user_id, external_username)
		 VALUES ('admin', 5, $1, 'admin-openid', 'admin'), ('member', 5, $2, 'member-openid', 'member')`,
		adminProviderID, memberProviderID); err != nil {
		t.Fatalf("insert bindings: %v", err)
	}
	authRepo := store.NewAuthRepository(appCtx.DB)
	identities, err := authRepo.ListUserIdentities(ctx, 5)
	if err != nil || len(identities) != 1 || identities[0].ExternalUsername != "admin" {
		t.Fatalf("admin identities = %+v, err = %v, want only the admin binding", identities, err)
	}
	count, err := authRepo.CountUserIdentities(ctx, 5)
	if err != nil || count != 1 {
		t.Fatalf("admin identity count = %d, err = %v", count, err)
	}

	// Mismatched user_type vs provider must be rejected by the DB trigger.
	_, err = appCtx.PlatformDB.ExecContext(ctx,
		`INSERT INTO sys_social_user (user_type, user_id, provider_id, external_user_id)
		 VALUES ('member', 6, $1, 'cross-openid')`, adminProviderID)
	if err == nil || !strings.Contains(err.Error(), "does not match provider") {
		t.Fatalf("provider/user_type guard did not fire: %v", err)
	}
	// Updating provider user_type after creation must be rejected by CHECK/trigger
	// combination in the core adapter (HTTP 400); at DB level the CHECK allows
	// both values, but the binding trigger prevents re-pointing existing rows.
	if _, err := appCtx.PlatformDB.ExecContext(ctx,
		`UPDATE sys_social_user SET provider_id = $1 WHERE user_type = 'member' AND external_user_id = 'member-openid'`,
		adminProviderID); err == nil {
		t.Fatal("moving a member binding to an admin provider must fail")
	}

	// Admin unbind removes only the admin row.
	repo := NewRepository(appCtx, appCtx.DB)
	var adminIdentityID uint64
	if err := appCtx.PlatformDB.QueryRowContext(ctx,
		`SELECT id FROM sys_social_user WHERE user_type = 'admin' AND user_id = 5`).Scan(&adminIdentityID); err != nil {
		t.Fatalf("find admin identity: %v", err)
	}
	if err := authRepo.UnbindUserIdentity(ctx, 5, adminIdentityID); err != nil {
		t.Fatalf("admin unbind: %v", err)
	}
	var remaining int
	if err := appCtx.PlatformDB.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sys_social_user WHERE user_id = 5 AND user_type = 'member'`).Scan(&remaining); err != nil || remaining != 1 {
		t.Fatalf("member binding lost on admin unbind: %d, err = %v", remaining, err)
	}

	// A duplicate external id under a different provider type is still unique
	// via uk_social_user_external; the member identity lookup uses union_id.
	var gbID uint64
	if err := appCtx.PlatformDB.QueryRowContext(ctx,
		`INSERT INTO sys_social_provider (user_type, provider_type, name, client_id, client_secret_encrypted, callback_url)
		 VALUES ('member', 'wechat_mp', '会员公众号', 'mp-id', 'secret', 'https://example.com/mp') RETURNING id`).Scan(&gbID); err != nil {
		t.Fatalf("mp provider: %v", err)
	}
	if err := repo.InsertMemberIdentity(ctx, 5, MemberSocialProfile{
		ProviderID: gbID, ExternalUserID: "mp-openid", UnionID: "union-abc",
	}); err != nil {
		t.Fatalf("insert union identity: %v", err)
	}
	found, ok, err := svcResolveUnion(appCtx, "wechat_mp", "union-abc")
	if err != nil || !ok || found != 5 {
		t.Fatalf("union lookup = %d, %v, %v", found, ok, err)
	}
	var check sql.NullInt64
	if err := appCtx.PlatformDB.QueryRowContext(ctx, `SELECT id FROM member_user WHERE id = 999`).Scan(&check); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("unexpected row: %v", err)
	}
}

func svcResolveUnion(appCtx *app.Context, providerType, unionID string) (uint64, bool, error) {
	return NewService(appCtx, appCtx.DB).ResolveSocialIdentity(context.Background(), 0, providerType, "", unionID)
}

func TestMemberSocialRegistrationAndMobileConflictAgainstPostgres(t *testing.T) {
	appCtx, _ := setupMemberPG(t)
	svc := NewService(appCtx, appCtx.DB)
	ctx, tx := txCtxFor(t, appCtx.DB, tenantA, false)

	var providerID uint64
	if err := tx.QueryRowContext(ctx,
		`INSERT INTO sys_social_provider (user_type, provider_type, name, client_id, client_secret_encrypted, callback_url)
		 VALUES ('member', 'wechat_mini', '会员小程序', 'appid', 'secret', 'https://example.com/cb') RETURNING id`).Scan(&providerID); err != nil {
		t.Fatalf("provider: %v", err)
	}
	id, err := svc.RegisterSocialIdentity(ctx, tenantA, MemberSocialProfile{
		ProviderID: providerID, ExternalUserID: "wx-openid-1", ExternalUsername: "微信用户",
	})
	if err != nil {
		t.Fatalf("register social member: %v", err)
	}
	found, ok, err := svc.ResolveSocialIdentity(ctx, providerID, "wechat_mini", "wx-openid-1", "")
	if err != nil || !ok || found != id {
		t.Fatalf("resolve registered identity = %d, %v, %v", found, ok, err)
	}
	if err := svc.BindMemberMobile(ctx, id, "13900002222", 0); err != nil {
		t.Fatalf("bind mobile: %v", err)
	}
	// Another member must not be able to steal the mobile.
	if _, err := svc.Repo().CreateMemberUser(ctx, "13900003333", "", 0); err != nil {
		t.Fatalf("create second member: %v", err)
	}
	var secondID uint64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM member_user WHERE mobile = '13900003333'`).Scan(&secondID); err != nil {
		t.Fatalf("find second member: %v", err)
	}
	if err := svc.BindMemberMobile(ctx, secondID, "13900002222", 0); !errors.Is(err, ErrMobileTaken) {
		t.Fatalf("mobile conflict error = %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
}

// Concurrent ApplyValue calls with the same biz_no must serialise on the
// member_tenant_member row lock and converge on a single ledger entry.
func TestApplyValueConcurrentAgainstPostgres(t *testing.T) {
	appCtx, _ := setupMemberPG(t)
	svc := NewService(appCtx, appCtx.DB)
	ctx, tx := txCtxFor(t, appCtx.DB, tenantA, false)
	m, err := svc.JoinMember(ctx, tenantA, "13700009999", SourceManual, "", 1)
	if err != nil {
		t.Fatalf("join member: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit join: %v", err)
	}

	const workers = 8
	var wg sync.WaitGroup
	errs := make([]error, workers)
	idempotent := make([]bool, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			base := ctxkey.WithRLSBypass(ctxkey.WithTenantID(context.Background(), tenantA), false)
			workerTx, err := appCtx.DB.BeginTx(base, nil)
			if err != nil {
				errs[i] = err
				return
			}
			defer func() { _ = workerTx.Rollback() }()
			c := ctxkey.WithTx(base, workerTx.Tx)
			res, err := svc.ApplyValue(c, store.Queries(c, appCtx.DB), ApplyValueInput{
				TenantID: tenantA, MemberUserID: m.ID, BizType: BizAdminAdjust,
				BizNo: "concurrent-1", PointsDelta: 5, GrowthDelta: 5,
			})
			if err != nil {
				errs[i] = err
				return
			}
			idempotent[i] = res.Idempotent
			errs[i] = workerTx.Commit()
		}(i)
	}
	wg.Wait()
	applied := 0
	for i := range errs {
		if errs[i] != nil {
			t.Fatalf("worker %d: %v", i, errs[i])
		}
		if !idempotent[i] {
			applied++
		}
	}
	if applied != 1 {
		t.Fatalf("concurrent same biz_no applied %d times, want 1", applied)
	}
	readCtx, readTx := txCtxFor(t, appCtx.DB, tenantA, false)
	detail, err := svc.Repo().GetMemberDetail(readCtx, tenantA, m.ID)
	if err != nil || detail.Points != 5 || detail.Growth != 5 {
		t.Fatalf("detail after concurrent apply = %+v, err = %v", detail, err)
	}
	var ledgerCount int
	if err := readTx.QueryRowContext(readCtx,
		`SELECT COUNT(*) FROM member_ledger WHERE tenant_id = $1 AND biz_no = 'concurrent-1'`, tenantA).Scan(&ledgerCount); err != nil || ledgerCount != 1 {
		t.Fatalf("ledger count = %d, err = %v, want 1", ledgerCount, err)
	}
	if _, err := svc.JoinMember(readCtx, tenantA, "13700009998", "smoke", "", 1); !errors.Is(err, ErrFieldsInvalid) {
		t.Fatalf("invalid source error = %v, want ErrFieldsInvalid", err)
	}
}

// Platform console member account management: global listing/detail across
// tenants, profile update, mobile rebinding, enable/disable, social unbind and
// delete guard. The request context mimics a platform route: tenant 0 and RLS
// bypass off, so any cross-tenant read must go through the platform handle.
func TestPlatformMemberAccountManagementAgainstPostgres(t *testing.T) {
	appCtx, _ := setupMemberPG(t)
	svc := NewService(appCtx, appCtx.DB)
	bypassCtx := ctxkey.WithRLSBypass(context.Background(), true)

	// Tenant rows so the membership list can show names.
	for _, tenant := range []struct {
		id         uint64
		code, name string
	}{{tenantA, "tenant-a", "A 店"}, {tenantB, "tenant-b", "B 店"}} {
		if _, err := appCtx.PlatformDB.ExecContext(bypassCtx,
			`INSERT INTO sys_tenant (id, code, name) VALUES ($1, $2, $3)`,
			tenant.id, tenant.code, tenant.name); err != nil {
			t.Fatalf("seed tenant %d: %v", tenant.id, err)
		}
	}

	// One mobile joins both tenants -> one global account, two memberships.
	ctxA, txA := txCtxFor(t, appCtx.DB, tenantA, false)
	joinedA, err := svc.JoinMember(ctxA, tenantA, "13800002222", SourceManual, "A 店", 1)
	if err != nil {
		t.Fatalf("join A: %v", err)
	}
	if err := txA.Commit(); err != nil {
		t.Fatalf("commit A: %v", err)
	}
	ctxB, txB := txCtxFor(t, appCtx.DB, tenantB, false)
	if _, err := svc.JoinMember(ctxB, tenantB, "13800002222", SourceImport, "B 店", 1); err != nil {
		t.Fatalf("join B: %v", err)
	}
	if err := txB.Commit(); err != nil {
		t.Fatalf("commit B: %v", err)
	}
	accountID := joinedA.ID

	// Attach a member social binding to that account.
	var providerID uint64
	if err := appCtx.PlatformDB.QueryRowContext(bypassCtx,
		`INSERT INTO sys_social_provider (user_type, provider_type, name, client_id, client_secret_encrypted, callback_url)
		 VALUES ('member', 'wechat_mini', '会员小程序', 'appid', 'secret', 'https://example.com/cb') RETURNING id`).Scan(&providerID); err != nil {
		t.Fatalf("member provider: %v", err)
	}
	if err := svc.Repo().InsertMemberIdentity(bypassCtx, accountID, MemberSocialProfile{
		ProviderID: providerID, ExternalUserID: "wx-openid-9", ExternalUsername: "微信用户",
	}); err != nil {
		t.Fatalf("insert identity: %v", err)
	}

	// Platform-like request transaction: no tenant, bypass off.
	reqCtx, reqTx := txCtxFor(t, appCtx.DB, 0, false)
	items, total, err := svc.Repo().ListAccounts(reqCtx, MemberAccountFilter{Keyword: "13800002222", Page: 1, PageSize: 20})
	if err != nil || total != 1 || len(items) != 1 {
		t.Fatalf("ListAccounts = %d items, total %d, err = %v", len(items), total, err)
	}
	item := items[0]
	if item.ID != accountID || item.MembershipCount != 2 || len(item.SocialBindings) != 1 || item.SocialBindings[0].ProviderType != "wechat_mini" {
		t.Fatalf("platform account list item = %+v", item)
	}
	detail, err := svc.Repo().GetAccountDetail(reqCtx, accountID)
	if err != nil {
		t.Fatalf("GetAccountDetail: %v", err)
	}
	if len(detail.Memberships) != 2 || detail.MembershipCount != 2 {
		t.Fatalf("detail memberships = %+v", detail.Memberships)
	}
	tenants := map[uint64]MemberAccountMembership{}
	for _, m := range detail.Memberships {
		tenants[m.TenantID] = m
	}
	if tenants[tenantA].TenantName != "A 店" || !tenants[tenantA].TenantLive || tenants[tenantB].TenantCode != "tenant-b" {
		t.Fatalf("detail tenant names = %+v", tenants)
	}

	// Filters: social bound / enabled / provider.
	bound := true
	if _, total, err := svc.Repo().ListAccounts(reqCtx, MemberAccountFilter{SocialBound: &bound, Page: 1, PageSize: 20}); err != nil || total != 1 {
		t.Fatalf("socialBound=true total = %d, err = %v", total, err)
	}
	if _, total, err := svc.Repo().ListAccounts(reqCtx, MemberAccountFilter{SocialProvider: "wechat_mini", Page: 1, PageSize: 20}); err != nil || total != 1 {
		t.Fatalf("socialProvider total = %d, err = %v", total, err)
	}

	// Create a second global account from the platform console; duplicate
	// mobile is refused.
	createdID, err := svc.Repo().CreateAccount(reqCtx, SaveMemberAccountInput{
		Mobile: "13900001111", Nickname: "平台建档", Email: "member@example.com", Gender: 1, Remark: "vip", Enabled: true,
	}, 7)
	if err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	if _, err := svc.Repo().CreateAccount(reqCtx, SaveMemberAccountInput{Mobile: "13900001111"}, 7); !errors.Is(err, ErrMobileTaken) {
		t.Fatalf("duplicate create error = %v, want ErrMobileTaken", err)
	}

	// SaveAccount updates the profile, rebinds mobile and toggles enabled.
	disabled := false
	if err := svc.SaveAccount(reqCtx, createdID, UpdateMemberAccountInput{
		Nickname: "改名", Mobile: "13800002222", Email: "new@example.com", Gender: 2, Remark: "updated", Enabled: &disabled,
	}, 7); !errors.Is(err, ErrMobileTaken) {
		t.Fatalf("mobile conflict error = %v, want ErrMobileTaken", err)
	}
	// The conflict must not have applied the profile change.
	unchanged, err := svc.Repo().GetMemberUser(reqCtx, createdID)
	if err != nil || unchanged.Nickname != "平台建档" || unchanged.Mobile != "13900001111" || !unchanged.Enabled {
		t.Fatalf("conflicting update leaked partial changes: %+v, err = %v", unchanged, err)
	}
	if err := svc.SaveAccount(reqCtx, createdID, UpdateMemberAccountInput{
		Nickname: "改名", Mobile: "13900002223", Email: "new@example.com", Gender: 2, Remark: "updated", Enabled: &disabled,
	}, 7); err != nil {
		t.Fatalf("SaveAccount: %v", err)
	}
	updated, err := svc.Repo().GetMemberUser(reqCtx, createdID)
	if err != nil || updated.Nickname != "改名" || updated.Mobile != "13900002223" || updated.Email != "new@example.com" || updated.Gender != 2 || updated.Enabled {
		t.Fatalf("account after save = %+v, err = %v", updated, err)
	}

	// Unbind: wrong account is not found; a social-only account keeps its last
	// binding; an account with a mobile may lose its last binding.
	if _, err := svc.Repo().UnbindAccountIdentity(reqCtx, createdID, detail.SocialBindings[0].ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-account unbind error = %v, want ErrNotFound", err)
	}
	socialOnlyID, err := svc.Repo().CreateAccount(reqCtx, SaveMemberAccountInput{Nickname: "仅微信"}, 7)
	if err != nil {
		t.Fatalf("create social-only account: %v", err)
	}
	if err := svc.Repo().InsertMemberIdentity(bypassCtx, socialOnlyID, MemberSocialProfile{
		ProviderID: providerID, ExternalUserID: "wx-openid-only", ExternalUsername: "仅微信",
	}); err != nil {
		t.Fatalf("insert social-only identity: %v", err)
	}
	var socialOnlyBindingID uint64
	if err := appCtx.PlatformDB.QueryRowContext(bypassCtx,
		`SELECT id FROM sys_social_user WHERE user_type = 'member' AND user_id = $1`, socialOnlyID).Scan(&socialOnlyBindingID); err != nil {
		t.Fatalf("find social-only binding: %v", err)
	}
	if _, err := svc.Repo().UnbindAccountIdentity(reqCtx, socialOnlyID, socialOnlyBindingID); !errors.Is(err, ErrLastLoginMethod) {
		t.Fatalf("last login method error = %v, want ErrLastLoginMethod", err)
	}
	if _, err := svc.Repo().UnbindAccountIdentity(reqCtx, accountID, detail.SocialBindings[0].ID); err != nil {
		t.Fatalf("unbind account with mobile: %v", err)
	}
	if count, err := svc.Repo().CountMemberIdentities(reqCtx, accountID); err != nil || count != 0 {
		t.Fatalf("identities after unbind = %d, err = %v", count, err)
	}

	// Delete runs in its own platform transaction, so commit the request
	// transaction first and continue with a fresh one.
	if err := reqTx.Commit(); err != nil {
		t.Fatalf("commit request tx: %v", err)
	}
	reqCtx, reqTx = txCtxFor(t, appCtx.DB, 0, false)

	// Delete guard: an account with live memberships is refused; a platform
	// created account with none is soft deleted and its mobile becomes free.
	if err := svc.Repo().DeleteAccount(reqCtx, accountID, 7); !errors.Is(err, ErrMemberInUse) {
		t.Fatalf("delete account with memberships error = %v, want ErrMemberInUse", err)
	}
	if err := svc.Repo().DeleteAccount(reqCtx, createdID, 7); err != nil {
		t.Fatalf("delete empty account: %v", err)
	}
	if _, err := svc.Repo().GetAccountDetail(reqCtx, createdID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted account detail error = %v, want ErrNotFound", err)
	}
	if _, err := svc.Repo().CreateAccount(reqCtx, SaveMemberAccountInput{Mobile: "13900002223"}, 7); err != nil {
		t.Fatalf("reuse mobile after delete: %v", err)
	}
	if err := reqTx.Commit(); err != nil {
		t.Fatalf("commit request tx: %v", err)
	}
}
