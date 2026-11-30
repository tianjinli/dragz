package store

import (
	"context"
	"database/sql/driver"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestSetSourceTextDictTypeAndItemKeys(t *testing.T) {
	tests := []struct {
		name string
		code string
		sql  string
		args []driver.Value
	}{
		{
			name: "type key writes the dictionary name",
			code: "dict.priority",
			sql:  `UPDATE sys_dict_type SET name`,
			args: []driver.Value{"Priority", int64(0), "priority"},
		},
		{
			name: "item key writes the item label",
			code: "dict.priority.low",
			sql:  `UPDATE sys_dict_item SET label`,
			args: []driver.Value{"Low", int64(0), "priority", "low"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatalf("sqlmock: %v", err)
			}
			defer db.Close()
			repo := NewAuthRepository(&DB{DB: db})
			mock.ExpectExec(tc.sql).WithArgs(tc.args...).
				WillReturnResult(sqlmock.NewResult(0, 1))

			if err := repo.SetSourceText(context.Background(), tc.code, tc.args[0].(string)); err != nil {
				t.Fatalf("SetSourceText(%q): %v", tc.code, err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatalf("expectations: %v", err)
			}
		})
	}
}

func TestSetSourceTextRejectsBrokenDictKey(t *testing.T) {
	db, _, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	defer db.Close()
	repo := NewAuthRepository(&DB{DB: db})
	for _, code := range []string{"dict.", "dict..low"} {
		if err := repo.SetSourceText(context.Background(), code, "x"); err != ErrUnknownCode {
			t.Fatalf("SetSourceText(%q) error = %v, want ErrUnknownCode", code, err)
		}
	}
}
