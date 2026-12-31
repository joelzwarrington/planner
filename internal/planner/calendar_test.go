package planner

import (
	"testing"
	"time"
)

func TestWeekStart(t *testing.T) {
	for _, test := range []struct {
		date  string
		first time.Weekday
		want  string
	}{
		{"2026-12-27", time.Monday, "2026-12-21"}, // a Sunday
		{"2026-12-27", time.Sunday, "2026-12-27"},
		{"2026-12-28", time.Monday, "2026-12-28"},
		{"2026-12-28", time.Sunday, "2026-12-27"},
		{"2027-01-02", time.Sunday, "2026-12-27"},
	} {
		date, err := time.Parse(time.DateOnly, test.date)
		if err != nil {
			t.Fatal(err)
		}
		if got := WeekStart(date, test.first).Format(time.DateOnly); got != test.want {
			t.Errorf("WeekStart(%s, %s) = %s, want %s", test.date, test.first, got, test.want)
		}
	}
}

func TestMonthWeeks(t *testing.T) {
	month := time.Date(2026, 8, 15, 0, 0, 0, 0, time.UTC) // starts on a Saturday
	for first, want := range map[time.Weekday]string{time.Monday: "2026-07-27", time.Sunday: "2026-07-26"} {
		if start, n := MonthWeeks(month, first); start.Format(time.DateOnly) != want || n != 42 {
			t.Errorf("from %s: got %s and %d days, want %s and 42", first, start.Format(time.DateOnly), n, want)
		}
	}
}

func TestClockSpan(t *testing.T) {
	at := func(hour, minute int) time.Time { return time.Date(2026, 12, 21, hour, minute, 0, 0, time.UTC) }
	for _, test := range []struct {
		clock      Clock
		begin, end time.Time
		want       string
	}{
		{Clock24, at(9, 5), at(13, 0), "09:05–13:00"},
		{Clock12, at(9, 5), at(11, 0), "9:05–11:00 AM"},
		{Clock12, at(9, 5), at(13, 0), "9:05 AM–1:00 PM"},
		{Clock12, at(0, 0), at(12, 0), "12:00 AM–12:00 PM"},
	} {
		if got := test.clock.span(test.begin, test.end); got != test.want {
			t.Errorf("got %q, want %q", got, test.want)
		}
	}
}
