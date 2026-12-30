package planner

import (
	"cmp"
	"maps"
	"slices"
	"time"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/todotxt"
)

// AgendaKind says what the items of an [AgendaGroup] have in common.
type AgendaKind int

const (
	AgendaOverdue AgendaKind = iota
	AgendaDay                // they're on the group's date
	AgendaNoDate
	AgendaCompleted
)

// An AgendaGroup has some of the items of an agenda, of which there's at least one.
type AgendaGroup struct {
	Kind  AgendaKind
	Date  time.Time // for AgendaDay
	Items []DayItem // without their Time
}

// Agenda groups tasks and events by when they matter in the time zone loc, given
// the date there: overdue tasks, today, each of the next days, tasks without a
// date and completed tasks. Events that began earlier are on today. Within a group,
// tasks keep their order and are between the all-day events and those with a time,
// as in [Days].
func Agenda(tasks []todotxt.Task, events []calendartxt.Occurrence, today time.Time, loc *time.Location) []AgendaGroup {
	var overdue, noDate, completed []DayItem
	days := make(map[int][]DayItem) // by how far they are from today
	for i := range events {
		o := &events[i]
		start := o.Start
		if !o.AllDay {
			start = start.In(loc)
		}
		day, item := DaysBetween(today, start), DayItem{Event: o}
		if !o.AllDay && day >= 0 {
			item.rank = 2
		}
		day = max(0, day)
		days[day] = append(days[day], item)
	}
	for i := range tasks {
		item := DayItem{Task: &tasks[i], rank: 1}
		due, ok := Due(tasks[i])
		day := DaysBetween(today, due)
		switch {
		case tasks[i].Done:
			completed = append(completed, item)
		case !ok:
			noDate = append(noDate, item)
		case day < 0:
			overdue = append(overdue, item)
		default:
			days[day] = append(days[day], item)
		}
	}

	var groups []AgendaGroup
	add := func(g AgendaGroup) {
		if len(g.Items) > 0 {
			groups = append(groups, g)
		}
	}
	addDay := func(day int) {
		slices.SortStableFunc(days[day], func(a, b DayItem) int { return cmp.Compare(a.rank, b.rank) })
		add(AgendaGroup{Kind: AgendaDay, Date: today.AddDate(0, 0, day), Items: days[day]})
	}
	add(AgendaGroup{Kind: AgendaOverdue, Items: overdue})
	addDay(0)
	for _, day := range slices.Sorted(maps.Keys(days)) {
		if day > 0 {
			addDay(day)
		}
	}
	add(AgendaGroup{Kind: AgendaNoDate, Items: noDate})
	add(AgendaGroup{Kind: AgendaCompleted, Items: completed})
	return groups
}
