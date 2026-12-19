package jobs

import (
	"fmt"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

// ParseSchedule parses a five-field cron expression with the standard syntax
// plus one extension: "L" in the day-of-month or day-of-week field means the
// last day of the month. The other day field must stay wildcarded, because a
// cron day match is an OR and combining L with a second constraint would make
// the schedule ambiguous.
//
// robfig's standard parser does not know L, so those expressions are parsed
// with both day fields wildcarded and wrapped in lastDaySchedule, which only
// matches the final day of a month.
func ParseSchedule(expression string) (cron.Schedule, error) {
	fields, ok := cronFields(expression)
	if !ok {
		// Descriptors (@daily, @every 1h) and malformed input are left to the
		// standard parser so its error messages stay unchanged.
		return cron.ParseStandard(expression)
	}
	lastDay := false
	for _, index := range []int{2, 4} {
		if !strings.EqualFold(fields[index], "L") {
			continue
		}
		other := 2
		if index == 2 {
			other = 4
		}
		if !isWildcard(fields[other]) {
			return nil, fmt.Errorf("cron: L cannot be combined with %q", fields[other])
		}
		lastDay = true
	}
	if !lastDay {
		return cron.ParseStandard(expression)
	}
	fields[2], fields[4] = "*", "*"
	base, err := cron.ParseStandard(strings.Join(fields[:], " "))
	if err != nil {
		return nil, err
	}
	return lastDaySchedule{base: base}, nil
}

// RequiresLastDay reports whether expression uses L, so the runner can drop the
// extra occurrences it rings for while probing the last days of the month.
func RequiresLastDay(expression string) bool {
	fields, ok := cronFields(expression)
	if !ok {
		return false
	}
	return strings.EqualFold(fields[2], "L") || strings.EqualFold(fields[4], "L")
}

// SchedulerCron rewrites L into an asynq-registerable window. The asynq
// scheduler only accepts standard cron specs, so an L job is registered for
// days 28-31 and the runner decides on execution whether the day really is the
// last one. Every month's final day falls in that window.
func SchedulerCron(expression string) (string, error) {
	fields, ok := cronFields(expression)
	if !ok {
		return expression, nil
	}
	changed := false
	for _, index := range []int{2, 4} {
		if !strings.EqualFold(fields[index], "L") {
			continue
		}
		changed = true
		if index == 2 {
			fields[2] = "28-31"
			continue
		}
		// A weekday L means the same day as a day-of-month L, so the window
		// moves to the day field and the weekday goes back to wildcard.
		fields[4] = "*"
		fields[2] = "28-31"
	}
	if !changed {
		return expression, nil
	}
	return strings.Join(fields[:], " "), nil
}

// IsLastDayOfMonth reports whether t is the final day of its month.
func IsLastDayOfMonth(t time.Time) bool {
	year, month, _ := t.Date()
	last := time.Date(year, month+1, 0, 0, 0, 0, 0, t.Location())
	return t.Day() == last.Day()
}

// cronFields splits a five-field expression, reporting false for descriptors
// and anything the standard parser should read itself.
func cronFields(expression string) ([5]string, bool) {
	var fields [5]string
	parts := strings.Fields(expression)
	if len(parts) != len(fields) {
		return fields, false
	}
	copy(fields[:], parts)
	return fields, true
}

func isWildcard(field string) bool {
	return field == "*" || field == "?"
}

// lastDaySchedule matches the base minute/hour/month pattern only on the last
// day of the month. Non-matching days are skipped whole, so a monthly pattern
// costs at most one base lookup per day.
type lastDaySchedule struct {
	base cron.Schedule
}

func (s lastDaySchedule) Next(t time.Time) time.Time {
	current := t
	// ~11 years of daily skips: enough for any month restriction (February
	// with a 28-day gap is the worst case) without looping forever.
	for i := 0; i < 4000; i++ {
		next := s.base.Next(current)
		if next.IsZero() {
			return next
		}
		if IsLastDayOfMonth(next) {
			return next
		}
		year, month, day := next.Date()
		current = time.Date(year, month, day, 0, 0, 0, 0, next.Location()).AddDate(0, 0, 1)
	}
	return time.Time{}
}
