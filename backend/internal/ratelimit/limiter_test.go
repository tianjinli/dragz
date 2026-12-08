package ratelimit

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// The limiter is the only thing standing between an unauthenticated endpoint
// and a password-guessing loop, so the fallback path (Redis unavailable) must
// keep counting instead of failing open on every request.
func TestAllowCountsAgainstTheBudget(t *testing.T) {
	l := New(nil)
	ctx := context.Background()

	for i := 1; i <= 3; i++ {
		allowed, retry := l.Allow(ctx, "route|ip:1.2.3.4", 3)
		if !allowed {
			t.Fatalf("request %d denied, want allowed", i)
		}
		if retry <= 0 || retry > windowSeconds {
			t.Fatalf("request %d retryAfter = %d, want 1..%d", i, retry, windowSeconds)
		}
	}
	allowed, retry := l.Allow(ctx, "route|ip:1.2.3.4", 3)
	if allowed {
		t.Fatal("request over the budget was allowed")
	}
	if retry <= 0 || retry > windowSeconds {
		t.Fatalf("retryAfter = %d, want 1..%d", retry, windowSeconds)
	}
}

func TestAllowKeysCallersApart(t *testing.T) {
	l := New(nil)
	ctx := context.Background()

	if allowed, _ := l.Allow(ctx, "login|ip:1.1.1.1", 1); !allowed {
		t.Fatal("first caller denied")
	}
	if allowed, _ := l.Allow(ctx, "login|ip:1.1.1.1", 1); allowed {
		t.Fatal("same caller allowed twice on a budget of 1")
	}
	// A different address has its own budget: one NAT must not throttle
	// everyone behind it into the same counter.
	if allowed, _ := l.Allow(ctx, "login|ip:2.2.2.2", 1); !allowed {
		t.Fatal("second caller denied by the first caller's counter")
	}
	// Same caller, different route: also independent.
	if allowed, _ := l.Allow(ctx, "signup|ip:1.1.1.1", 1); !allowed {
		t.Fatal("route did not get its own budget")
	}
}

// A nil limiter or a non-positive budget means "no limit configured"; the
// middleware relies on this so an empty route table cannot lock the API out.
func TestAllowIsPermissiveWithoutConfiguration(t *testing.T) {
	ctx := context.Background()
	var nilLimiter *Limiter
	if allowed, retry := nilLimiter.Allow(ctx, "k", 1); !allowed || retry != 0 {
		t.Fatalf("nil limiter: allowed=%v retry=%d, want true/0", allowed, retry)
	}
	l := New(nil)
	if allowed, _ := l.Allow(ctx, "", 10); !allowed {
		t.Fatal("empty key must not be limited")
	}
	if allowed, _ := l.Allow(ctx, "k", 0); !allowed {
		t.Fatal("zero budget must not be limited")
	}
	if allowed, _ := l.Allow(ctx, "k", -5); !allowed {
		t.Fatal("negative budget must not be limited")
	}
}

// The fallback map must not grow one entry per caller forever: expired windows
// are pruned once the map passes 4096 entries.
func TestLocalCounterPrunesOldWindows(t *testing.T) {
	l := New(nil)
	ctx := context.Background()

	// A previous window's key, as if the process had been running for a while.
	l.local["stale"] = localWindow{window: time.Now().Unix()/windowSeconds - 1, count: 7}
	for i := 0; i < 4097; i++ {
		l.Allow(ctx, fmt.Sprintf("caller-%d", i), 10)
	}
	if _, ok := l.local["stale"]; ok {
		t.Fatal("expired window survived the prune")
	}
	// Current-window entries must survive the prune, otherwise the budget
	// resets mid-window and a flood slips through.
	if len(l.local) < 4097 {
		t.Fatalf("prune dropped current-window entries: %d left", len(l.local))
	}
}

func TestRetryAfterStaysInsideTheWindow(t *testing.T) {
	got := retryAfter()
	if got <= 0 || got > windowSeconds {
		t.Fatalf("retryAfter = %d, want 1..%d", got, windowSeconds)
	}
}

func TestToInt64AcceptsEveryRedisReplyShape(t *testing.T) {
	cases := []struct {
		in   any
		want int64
		ok   bool
	}{
		{int64(5), 5, true},
		{int(6), 6, true},
		{[]byte("7"), 7, true},
		{"8", 8, true},
		{"not-a-number", 0, false},
		{[]byte("x"), 0, false},
		{3.5, 0, false},
		{nil, 0, false},
	}
	for _, tc := range cases {
		got, ok := toInt64(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Fatalf("toInt64(%#v) = (%d, %v), want (%d, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}
