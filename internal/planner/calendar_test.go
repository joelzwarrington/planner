package planner

import (
	"strings"
	"testing"
	"time"

	"joelw.dev/planner/calendartxt"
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

func TestEventOver(t *testing.T) {
	loc := time.FixedZone("", -5*3600)
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, loc)
	for line, want := range map[string]bool{
		"2026-12-21 10:00-11:00 Ended today":            true,
		"2026-12-21 11:00-12:00 Ends now":               true,
		"2026-12-21 11:00-13:00 Ongoing":                false,
		"2026-12-21 13:00-14:00 Later":                  false,
		"2026-12-21 11:00 Without an end":               true,
		"2026-12-21 13:00 Later without an end":         false,
		"2026-12-21 17:30-18:30 Elsewhere tz:UTC":       false,
		"2026-12-21 15:30-16:30 Ended elsewhere tz:UTC": true,
		"2026-12-20 All day yesterday":                  true,
		"2026-12-21 All day":                            false,
		"2026-12-22 13:00-14:00 Off status:cancelled":   true,
		"2026-12-22 13:00-14:00 Maybe status:tentative": false,
	} {
		events, err := calendartxt.Parse(strings.NewReader(line), loc)
		if err != nil {
			t.Fatal(err)
		}
		if got := EventOver(calendartxt.Occurrence{Event: events[0]}, now); got != want {
			t.Errorf("%s: got %v, want %v", line, got, want)
		}
	}

	// The last day of an all-day event is included.
	trip := calendartxt.Occurrence{Event: calendartxt.Event{AllDay: true, Start: now.AddDate(0, 0, -3), End: DateOf(now)}}
	if EventOver(trip, now) {
		t.Error("a trip is over on its last day")
	}
	if !EventOver(trip, now.AddDate(0, 0, 1)) {
		t.Error("a trip isn't over after its last day")
	}
}
