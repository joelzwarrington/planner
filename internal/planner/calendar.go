package planner

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/todotxt"
)

// A Day is a date of a calendar, with the events on it and the tasks due on it.
type Day struct {
	Date  time.Time // at midnight
	Items []DayItem // all-day events, then tasks, then events with a time
}

// A DayItem is an event on a day, or a task due on it.
type DayItem struct {
	Event *calendartxt.Occurrence // nil for a task
	Task  *todotxt.Task           // nil for an event
	// Time is when an event is on the day, such as "10:30", "10:30–11:00" or
	// "until 13:00". It's empty for tasks and all-day events, and on the days
	// in between the first and last of an event.
	Time string

	rank int
}

// Clock is how times of day are shown, as a layout for [time.Time.Format].
type Clock string

const (
	Clock24 Clock = "15:04"
	Clock12 Clock = "3:04 PM"
)

func (c Clock) format(t time.Time) string { return t.Format(string(c)) }

// span formats the times that something begins and ends on the same day. AM or PM
// is only there once if it's the same for both.
func (c Clock) span(begin, end time.Time) string {
	first := c.format(begin)
	if c == Clock12 && begin.Format("PM") == end.Format("PM") {
		first = begin.Format("3:04")
	}
	return first + "–" + c.format(end)
}

// WeekStart returns the last day on or before a date that weeks start on, at
// midnight.
func WeekStart(date time.Time, first time.Weekday) time.Time {
	y, m, d := date.Date()
	return time.Date(y, m, d-(int(date.Weekday()-first)+7)%7, 0, 0, 0, 0, date.Location())
}

// MonthWeeks returns the day that the weeks with the days of a month start on, and
// how many days there are in those weeks.
func MonthWeeks(month time.Time, weekStart time.Weekday) (start time.Time, days int) {
	first := time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, month.Location())
	start = WeekStart(first, weekStart)
	n := DaysBetween(start, first.AddDate(0, 1, -1)) + 1
	return start, (n + 6) / 7 * 7
}

// OccurrenceSpan returns when an occurrence begins and ends in the time zone
// loc, and the last day it's on. All-day events end on that day, and others
// just before the time they end.
func OccurrenceSpan(o calendartxt.Occurrence, loc *time.Location) (begin, end, lastDay time.Time) {
	begin, end = o.Start, o.End
	if !o.AllDay {
		begin = begin.In(loc)
	}
	lastDay = begin
	switch {
	case o.AllDay && !end.IsZero():
		lastDay = end
	case !o.AllDay && end.After(begin):
		end = end.In(loc)
		lastDay = end.Add(-time.Nanosecond)
	}
	if !o.AllDay && end.IsZero() {
		end = begin
	}
	return begin, end, lastDay
}

// EventOver reports whether an occurrence is cancelled or has ended, as of now. One
// without an end is over once it starts, and all-day events when their last day is.
func EventOver(o calendartxt.Occurrence, now time.Time) bool {
	if o.Status == calendartxt.Cancelled {
		return true
	}
	_, end, lastDay := OccurrenceSpan(o, now.Location())
	if o.AllDay {
		return DaysBetween(lastDay, now) > 0
	}
	return !end.After(now)
}

// Days returns n days from the date of start, with the events on each of them and
// the tasks due on them, in the time zone of start. An event that lasts more than
// a day is on each of its days. Their times are shown as clock says.
func Days(events []calendartxt.Event, tasks []todotxt.Task, start time.Time, n int, clock Clock) []Day {
	loc := start.Location()
	start = time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, loc)
	days := make([]Day, n)
	for i := range days {
		days[i].Date = start.AddDate(0, 0, i)
	}
	add := func(i int, item DayItem) {
		if i >= 0 && i < len(days) {
			days[i].Items = append(days[i].Items, item)
		}
	}

	for _, o := range calendartxt.Between(events, start, start.AddDate(0, 0, n)) {
		begin, end, lastDay := OccurrenceSpan(o, loc)
		from, to := DaysBetween(start, begin), DaysBetween(start, lastDay)
		for i := max(from, 0); i <= min(to, len(days)-1); i++ {
			item := DayItem{Event: &o}
			switch {
			case o.AllDay:
			case i == from && from == to && !end.Equal(begin):
				item.Time, item.rank = clock.span(begin, end), 2
			case i == from:
				item.Time, item.rank = clock.format(begin), 2
			case i == to:
				item.Time = "until " + clock.format(end)
			}
			add(i, item)
		}
	}
	for i := range tasks {
		if date, ok := Due(tasks[i]); ok {
			add(DaysBetween(start, date), DayItem{Task: &tasks[i], rank: 1})
		}
	}

	for i := range days {
		slices.SortStableFunc(days[i].Items, func(a, b DayItem) int { return cmp.Compare(a.rank, b.rank) })
	}
	return days
}

// DueLabel says when a task is due, as of now, and reports whether that's
// already passed.
func DueLabel(due, now time.Time) (label string, late bool) {
	switch days := DaysBetween(now, due); {
	case days < 0:
		return "Late · " + ShortDate(due, now), true
	case days == 0:
		return "Today", false
	case days <= 7:
		return due.Format("Mon, Jan 2"), false
	}
	return ShortDate(due, now), false
}

// ShortDate formats a date, leaving out the year if it's that of now.
func ShortDate(date, now time.Time) string {
	if date.Year() == now.Year() {
		return date.Format("Jan 2")
	}
	return date.Format("Jan 2, 2006")
}

// EventLabel says when an event is, on the day that it's listed under, as of
// now. Those that began earlier are listed under today.
func EventLabel(start, end time.Time, allDay bool, today, now time.Time, clock Clock) string {
	began := DaysBetween(start, today) > 0
	lasts := !end.IsZero() && DaysBetween(start, end) > 0
	switch {
	case allDay && lasts:
		return "Until " + ShortDate(end, now)
	case allDay:
		return "All day"
	case began:
		return "Until " + ShortDate(end, now) + " " + clock.format(end)
	case lasts:
		return clock.format(start) + " – " + ShortDate(end, now) + " " + clock.format(end)
	case end.IsZero():
		return clock.format(start)
	}
	return clock.span(start, end)
}

// TaskTitle returns what to call a task, and its projects and contexts.
func TaskTitle(t todotxt.Task) (title, details string) {
	return titled(t.Description, names(t.Projects, t.Contexts))
}

// EventTitle returns what to call an event, and the details to show beside it:
// its status if it's tentative or cancelled, its location, and its projects and
// contexts.
func EventTitle(e calendartxt.Event) (title, details string) {
	title, details = titled(e.Description, names(e.Projects, e.Contexts))
	if e.Location != "" {
		details = join(strings.Join(strings.Fields(e.Location), " "), details)
	}
	if e.Status == calendartxt.Cancelled || e.Status == calendartxt.Tentative {
		details = join(string(e.Status), details)
	}
	return title, details
}

// titled uses the names as the title if there are no other words.
func titled(words, names string) (title, details string) {
	if words == "" {
		return names, ""
	}
	return words, names
}

func names(projects, contexts []string) string {
	var words []string
	for _, name := range projects {
		words = append(words, "+"+name)
	}
	for _, name := range contexts {
		words = append(words, "@"+name)
	}
	return strings.Join(words, " ")
}

func join(a, b string) string {
	if b == "" {
		return a
	}
	return a + " · " + b
}
