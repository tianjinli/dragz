package jobs

import (
	"testing"
	"time"
)

func TestParseScheduleLastDayOfMonth(t *testing.T) {
	// March 2027: the 31st is the last day, so the next run after the 5th must
	// land on it, not on the 28-31 probe window's first day.
	from := time.Date(2027, 3, 5, 4, 0, 0, 0, time.UTC)
	for _, expression := range []string{"0 3 L * *", "0 3 * * L"} {
		schedule, err := ParseSchedule(expression)
		if err != nil {
			t.Fatalf("ParseSchedule(%q): %v", expression, err)
		}
		next := schedule.Next(from)
		want := time.Date(2027, 3, 31, 3, 0, 0, 0, time.UTC)
		if !next.Equal(want) {
			t.Fatalf("ParseSchedule(%q).Next = %v, want %v", expression, next, want)
		}
	}
}

func TestParseScheduleFebruaryLastDay(t *testing.T) {
	schedule, err := ParseSchedule("0 0 L 2 *")
	if err != nil {
		t.Fatalf("ParseSchedule: %v", err)
	}
	next := schedule.Next(time.Date(2028, 1, 1, 0, 0, 0, 0, time.UTC))
	want := time.Date(2028, 2, 29, 0, 0, 0, 0, time.UTC)
	if !next.Equal(want) {
		t.Fatalf("Next = %v, want %v", next, want)
	}
}

func TestParseScheduleRejectsCombinedLastDay(t *testing.T) {
	if _, err := ParseSchedule("0 0 L * L"); err == nil {
		t.Fatal("want an error for L in both day fields")
	}
}

func TestSchedulerCronRewritesLastDay(t *testing.T) {
	for _, expression := range []string{"0 3 L * *", "0 3 * * L"} {
		spec, err := SchedulerCron(expression)
		if err != nil {
			t.Fatalf("SchedulerCron(%q): %v", expression, err)
		}
		if spec != "0 3 28-31 * *" {
			t.Fatalf("SchedulerCron(%q) = %q, want %q", expression, spec, "0 3 28-31 * *")
		}
	}
	if !RequiresLastDay("0 3 L * *") || RequiresLastDay("0 3 * * *") {
		t.Fatal("RequiresLastDay did not detect L")
	}
}

func TestParseScheduleUnspecifiedDay(t *testing.T) {
	if _, err := ParseSchedule("0 3 ? * *"); err != nil {
		t.Fatalf("ParseSchedule(?): %v", err)
	}
}
