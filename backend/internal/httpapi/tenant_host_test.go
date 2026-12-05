package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/rest/pathvar"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/pkg/ctxkey"
	"dragz-admin/backend/internal/store"
)

func TestIsConfiguredPlatformHost(t *testing.T) {
	ctx := &app.Context{Config: app.ConfigView{PlatformHosts: []string{"api.saas.local"}}}
	if isConfiguredPlatformHost(ctx, "10.0.0.8:5280") {
		t.Fatal("an IP[:port] must be bindable as a tenant domain")
	}
	if !isConfiguredPlatformHost(ctx, "localhost:5280") {
		t.Fatal("localhost must stay reserved for the platform")
	}
	if !isConfiguredPlatformHost(ctx, "API.saas.local") {
		t.Fatal("configured platform host must match")
	}
	if isConfiguredPlatformHost(ctx, "acme.localhost") {
		t.Fatal("slug host must not be a platform host")
	}
	if !isConfiguredPlatformHost(ctx, "127.0.0.1") {
		t.Fatal("loopback must stay reserved for the platform")
	}
	if !isConfiguredPlatformHost(ctx, "LOCALHOST:5279") {
		t.Fatal("localhost with a port must stay reserved for the platform")
	}
}

func TestAddPlatformTenantDomainRejectsReservedHost(t *testing.T) {
	tests := []struct {
		name string
		host string
		key  string
	}{
		{name: "loopback", host: "127.0.0.1", key: "errors.tenant_domain_reserved"},
		{name: "localhost with port", host: "localhost:5279", key: "errors.tenant_domain_reserved"},
		{name: "bad syntax", host: "not_a_host", key: "errors.tenant_domain_invalid"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/platform/tenants/1/domains",
				strings.NewReader(`{"host":"`+test.host+`"}`))
			req.Header.Set("Content-Type", "application/json")
			req = pathvar.WithVars(req, map[string]string{"id": "1"})
			addPlatformTenantDomainHandler(&app.Context{})(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400; body = %s", rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), test.key) {
				t.Fatalf("body = %s, want %s", rec.Body.String(), test.key)
			}
		})
	}
}

func TestHostTenantHookResolvesBoundIP(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()
	mock.ExpectBegin()
	expectTenantSession(mock, "0", "true")
	mock.ExpectQuery(`FROM sys_tenant_domain d`).
		WithArgs("10.0.0.8").
		WillReturnRows(sqlmock.NewRows([]string{"id", "slug", "name"}).
			AddRow(int64(9), "acme", "Acme"))
	mock.ExpectCommit()

	appCtx := &app.Context{
		DB:      &store.DB{DB: db},
		Tenants: store.NewTenantRepository(&store.DB{DB: db}),
	}
	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	req.Host = "10.0.0.8:5280"
	rec := httptest.NewRecorder()
	var got uint64
	hostTenantHook(appCtx)(func(w http.ResponseWriter, r *http.Request) {
		id, present := ctxkey.HostTenantIDFrom(r.Context())
		if present {
			got = id
		}
		w.WriteHeader(http.StatusNoContent)
	})(rec, req)
	if got != 9 {
		t.Fatalf("host tenant = %d, want 9", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestResolveTenantHostMismatch(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.ExpectBegin()
	expectTenantSession(mock, "4", "true")
	mock.ExpectQuery(`FROM sys_tenant_member`).
		WithArgs(uint64(7), uint64(4)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "code", "name"}).
			AddRow(int64(4), "other", "Other"))
	mock.ExpectCommit()

	appCtx := &app.Context{
		DB:      &store.DB{DB: db},
		Tenants: store.NewTenantRepository(&store.DB{DB: db}),
	}
	handler := resolveTenant(appCtx, func(http.ResponseWriter, *http.Request) {
		t.Fatal("handler must not run when the host tenant disagrees")
	})
	req := withClaimedTenant(httptest.NewRequest(http.MethodGet, "/api/auth/profile", nil), 7, "admin", 4)
	req = req.WithContext(ctxkey.WithHostTenantID(req.Context(), 9))
	rec := httptest.NewRecorder()
	handler(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409; body = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "errors.tenant_host_mismatch") {
		t.Fatalf("body = %s, want host mismatch", rec.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestIssueTenantIDRequiresHostMembership(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.ExpectBegin()
	expectTenantSession(mock, "0", "true")
	mock.ExpectQuery(`FROM sys_tenant_member`).
		WithArgs(uint64(7), uint64(9)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "code", "name"}))
	mock.ExpectRollback()

	appCtx := &app.Context{Tenants: store.NewTenantRepository(&store.DB{DB: db})}
	handler := func(w http.ResponseWriter, r *http.Request) {
		id, issueErr := issueTenantID(r.Context(), appCtx, 7)
		if failIssuedTenant(w, r, issueErr) {
			return
		}
		ok(w, r, map[string]uint64{"tenantId": id})
	}
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
	req = req.WithContext(ctxkey.WithHostTenantID(req.Context(), 9))
	rec := httptest.NewRecorder()
	handler(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403; body = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "errors.tenant_forbidden") {
		t.Fatalf("body = %s, want tenant forbidden", rec.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

// A non-platform account without a tenant gets no workspace context at all; it
// must not be issued a session. The platform administrator may stay on tenant 0.
func TestFailNoTenant(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
	cases := []struct {
		name       string
		tenantID   uint64
		superAdmin bool
		want       bool
	}{
		{name: "platform admin stays on tenant 0", tenantID: 0, superAdmin: true, want: false},
		{name: "active member", tenantID: 3, superAdmin: false, want: false},
		{name: "zero-tenant account", tenantID: 0, superAdmin: false, want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			got := failNoTenant(rec, req, tc.tenantID, tc.superAdmin)
			if got != tc.want {
				t.Fatalf("failNoTenant = %v, want %v", got, tc.want)
			}
			if tc.want {
				if rec.Code != http.StatusForbidden {
					t.Fatalf("status = %d, want 403", rec.Code)
				}
				if !strings.Contains(rec.Body.String(), "errors.user_no_tenant") {
					t.Fatalf("body = %s, want errors.user_no_tenant", rec.Body.String())
				}
			}
		})
	}
}

func TestIssueTenantIDUsesHostTenant(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.ExpectBegin()
	expectTenantSession(mock, "0", "true")
	mock.ExpectQuery(`FROM sys_tenant_member`).
		WithArgs(uint64(7), uint64(9)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "code", "name"}).
			AddRow(int64(9), "acme", "Acme"))
	mock.ExpectCommit()

	appCtx := &app.Context{Tenants: store.NewTenantRepository(&store.DB{DB: db})}
	handler := func(w http.ResponseWriter, r *http.Request) {
		id, issueErr := issueTenantID(r.Context(), appCtx, 7)
		if failIssuedTenant(w, r, issueErr) {
			return
		}
		ok(w, r, map[string]uint64{"tenantId": id})
	}
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
	req = req.WithContext(ctxkey.WithHostTenantID(req.Context(), 9))
	rec := httptest.NewRecorder()
	handler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"tenantId":9`) {
		t.Fatalf("body = %s, want tenant 9", rec.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

// Platform / shared-host login has no HostTenantID, so issueTenantID takes the
// most recently used live membership (FirstTenantForUser ORDER BY last_used_at).
func TestIssueTenantIDPrefersMostRecentlyUsed(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	mock.ExpectBegin()
	expectTenantSession(mock, "0", "true")
	mock.ExpectQuery(`ORDER BY m\.last_used_at DESC NULLS LAST`).
		WithArgs(uint64(7)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "code", "name"}).
			AddRow(int64(22), "beta", "Beta"))
	mock.ExpectCommit()

	appCtx := &app.Context{Tenants: store.NewTenantRepository(&store.DB{DB: db})}
	id, issueErr := issueTenantID(httptest.NewRequest(http.MethodPost, "/api/auth/login", nil).Context(), appCtx, 7)
	if issueErr != nil {
		t.Fatalf("issueTenantID: %v", issueErr)
	}
	if id != 22 {
		t.Fatalf("tenantId = %d, want 22 (most recently used)", id)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
