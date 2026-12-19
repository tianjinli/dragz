package noticenotify

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"dragz-admin/backend/internal/pkg/ctxkey"
	"dragz-admin/backend/internal/store"
)

type fakePusher struct {
	tenants       []uint64
	calls         []any
	tenantIDs     []uint64
	tenantPayload []any
}

func (p *fakePusher) Push(tenantID uint64, _ []uint64, payload any) error {
	p.tenants = append(p.tenants, tenantID)
	p.calls = append(p.calls, payload)
	return nil
}

func (p *fakePusher) PushTenant(tenantID uint64, payload any) error {
	p.tenantIDs = append(p.tenantIDs, tenantID)
	p.tenantPayload = append(p.tenantPayload, payload)
	return nil
}

func TestDeliverOneSkipsFuturePublishAt(t *testing.T) {
	future := time.Now().Add(time.Hour)
	pusher := &fakePusher{}
	ok, err := DeliverOne(context.Background(), nil, pusher, store.Notice{
		ID: 1, Title: "later", PublishAt: &future,
	})
	if err != nil {
		t.Fatalf("DeliverOne: %v", err)
	}
	if ok {
		t.Fatal("expected future notice to be skipped")
	}
	if len(pusher.calls) != 0 {
		t.Fatalf("pushes = %d, want 0", len(pusher.calls))
	}
}

// A target_type='all' notice must go out as one tenant broadcast without ever
// expanding the audience into user ids, then be marked notified.
func TestDeliverOneBroadcastsAllAudience(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()
	mock.ExpectBegin()
	mock.ExpectExec(`SELECT set_config\('app\.tenant_id'`).WithArgs("3").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`SELECT set_config\('app\.rls_bypass'`).WithArgs("false").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`UPDATE sys_notice SET notified_at`).
		WithArgs(int64(9)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	repo := store.NewAuthRepository(&store.DB{DB: db})
	pusher := &fakePusher{}
	ok, err := DeliverOne(ctxkey.WithTenantID(context.Background(), 3), repo, pusher, store.Notice{
		ID: 9, TenantID: 3, Title: "everyone", TargetType: "all",
	})
	if err != nil {
		t.Fatalf("DeliverOne: %v", err)
	}
	if !ok {
		t.Fatal("expected broadcast notice to be marked notified")
	}
	if len(pusher.tenantIDs) != 1 || pusher.tenantIDs[0] != 3 {
		t.Fatalf("tenant pushes = %v, want [3]", pusher.tenantIDs)
	}
	if len(pusher.calls) != 0 {
		t.Fatalf("per-user pushes = %d, want 0", len(pusher.calls))
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
