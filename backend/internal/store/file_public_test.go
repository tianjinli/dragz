package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func publicFileTestRow(accessType, status string) *sqlmock.Rows {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	return sqlmock.NewRows([]string{
		"id", "storage_id", "storage_name", "storage_type", "original_name", "object_key",
		"extension", "mime_type", "size", "sha256", "access_type", "status", "quota_consumed",
		"uploader_id", "uploader_name", "uploaded_at", "recycle_at", "purge_after",
		"reference_count", "created_at", "updated_at",
	}).AddRow(
		int64(7), uint64(1), "local", "local", "avatar.jpg", "t1/avatar.jpg",
		"jpg", "image/jpeg", uint64(1024), "digest", accessType, status, true,
		uint64(3), "Admin", nil, nil, nil, uint64(0), now, now,
	)
}

func TestPublicFileByIDUsesPlatformIdentity(t *testing.T) {
	appDB, appMock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("app sqlmock: %v", err)
	}
	defer appDB.Close()
	platformDB, platformMock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("platform sqlmock: %v", err)
	}
	defer platformDB.Close()

	repo := NewAuthRepository(&DB{DB: appDB})
	repo.SetPlatformDB(&DB{DB: platformDB})

	platformMock.ExpectQuery(`FROM sys_file f`).
		WithArgs(int64(7)).
		WillReturnRows(publicFileTestRow("public", "ready"))

	item, err := repo.PublicFileByID(context.Background(), 7)
	if err != nil {
		t.Fatalf("PublicFileByID: %v", err)
	}
	if item.ID != 7 || item.AccessType != "public" || item.Status != "ready" {
		t.Fatalf("unexpected file: %#v", item)
	}
	if err := platformMock.ExpectationsWereMet(); err != nil {
		t.Fatalf("platform expectations: %v", err)
	}
	if err := appMock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unexpected query on tenant-bound pool: %v", err)
	}
}

func TestPublicFileByIDHidesNonPublicFiles(t *testing.T) {
	for _, tc := range []struct {
		name       string
		accessType string
		status     string
	}{
		{name: "private", accessType: "private", status: "ready"},
		{name: "recycled", accessType: "public", status: "recycled"},
		{name: "pending", accessType: "public", status: "pending"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			appDB, _, err := sqlmock.New()
			if err != nil {
				t.Fatalf("app sqlmock: %v", err)
			}
			defer appDB.Close()
			platformDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatalf("platform sqlmock: %v", err)
			}
			defer platformDB.Close()

			repo := NewAuthRepository(&DB{DB: appDB})
			repo.SetPlatformDB(&DB{DB: platformDB})
			mock.ExpectQuery(`FROM sys_file f`).
				WithArgs(int64(7)).
				WillReturnRows(publicFileTestRow(tc.accessType, tc.status))

			if _, err := repo.PublicFileByID(context.Background(), 7); !errors.Is(err, sql.ErrNoRows) {
				t.Fatalf("PublicFileByID(%s/%s) error = %v, want sql.ErrNoRows", tc.accessType, tc.status, err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("platform expectations: %v", err)
			}
		})
	}
}
