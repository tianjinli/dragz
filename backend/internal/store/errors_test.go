package store

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestWrapDuplicatePostgresUniqueViolation(t *testing.T) {
	err := wrapDuplicate(&pgconn.PgError{Code: "23505", Message: "duplicate key value violates unique constraint"})
	if !errors.Is(err, ErrDuplicateEntry) {
		t.Fatalf("expected ErrDuplicateEntry, got %v", err)
	}
}

func TestWrapDuplicateLeavesOtherErrorsUntouched(t *testing.T) {
	want := errors.New("connection unavailable")
	if got := wrapDuplicate(want); got != want {
		t.Fatalf("expected original error, got %v", got)
	}
}

func TestWrapAuthProviderDuplicateMapsOneEnabledIndex(t *testing.T) {
	err := wrapAuthProviderDuplicate(&pgconn.PgError{
		Code:           "23505",
		ConstraintName: "uk_social_provider_one_enabled",
		Message:        "duplicate key value violates unique constraint",
	})
	if !errors.Is(err, ErrAuthProviderDuplicateEnabled) {
		t.Fatalf("expected ErrAuthProviderDuplicateEnabled, got %v", err)
	}
}

func TestWrapAuthProviderDuplicateLeavesOtherIndexesUntouched(t *testing.T) {
	want := &pgconn.PgError{
		Code:           "23505",
		ConstraintName: "sys_social_provider_pkey",
		Message:        "duplicate key value violates unique constraint",
	}
	if got := wrapAuthProviderDuplicate(want); got != want {
		t.Fatalf("expected original error, got %v", got)
	}
}
