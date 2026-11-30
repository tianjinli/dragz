package store

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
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
