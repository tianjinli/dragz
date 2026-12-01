package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"dragz-admin/backend/internal/pkg/ctxkey"
)

func TestDeleteDictionaryItemProtectsSystemTypes(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	mock.ExpectQuery(`FROM sys_dict_item`).
		WithArgs(int64(10)).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "dict_type_id", "label", "value", "color", "css_class",
			"sort", "status", "is_default", "remark",
		}).AddRow(int64(10), int64(1), "男", "1", "blue", "", int32(0), int16(1), true, ""))
	mock.ExpectQuery(`FROM sys_dict_type`).
		WithArgs(int64(1)).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "code", "name", "display_type", "status", "is_system", "remark",
		}).AddRow(int64(1), "gender", "性别", "segmented", int16(1), true, "内置字典"))

	repo := NewAuthRepository(&DB{DB: db})
	err = repo.DeleteDictionaryItem(context.Background(), 10)
	if !errors.Is(err, ErrDictHasItems) {
		t.Fatalf("DeleteDictionaryItem error = %v; want %v", err, ErrDictHasItems)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

// Dictionaries are platform-wide: a read made for one tenant must be reused
// for another, and callers must get a copy because the HTTP layer localizes
// labels in place.
func TestDictionaryItemsByCodeCacheIsGlobal(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()

	mock.ExpectQuery(`FROM sys_dict_type`).
		WithArgs("gender").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(int64(7)))
	mock.ExpectQuery(`FROM sys_dict_item`).
		WithArgs(int64(7)).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "dict_type_id", "label", "value", "color", "css_class",
			"sort", "status", "is_default", "remark", "created_at",
		}).AddRow(int64(10), int64(7), "男", "male", "blue", "", int32(1), int16(1), true, "", time.Now()))

	repo := NewAuthRepository(&DB{DB: db})
	first, err := repo.DictionaryItemsByCode(ctxkey.WithTenantID(context.Background(), 1), "gender")
	if err != nil {
		t.Fatalf("first read: %v", err)
	}
	if len(first) != 1 || first[0].Label != "男" {
		t.Fatalf("first read = %+v", first)
	}

	second, err := repo.DictionaryItemsByCode(ctxkey.WithTenantID(context.Background(), 2), "gender")
	if err != nil {
		t.Fatalf("second read: %v", err)
	}
	if len(second) != 1 || second[0].Label != "男" {
		t.Fatalf("second read = %+v", second)
	}
	second[0].Label = "localized"
	third, err := repo.DictionaryItemsByCode(context.Background(), "gender")
	if err != nil {
		t.Fatalf("third read: %v", err)
	}
	if third[0].Label != "男" {
		t.Fatalf("cached row was mutated by a caller: %q", third[0].Label)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}
