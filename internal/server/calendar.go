package server

import (
	"cmp"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/internal/api"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/todotxt"
)

const (
	monthParam = "2006-01" // the month shown, in the query
	monthTitle = "January 2006"
)

// calendarPage shows the events and due tasks of a space in a month.
type calendarPage struct {
	Space     api.Space
	Spaces    []api.Space
	Kind      string // "calendar", to share the navigation with itemsPage
	Month     string // such as "December 2026"
	Prev      string // months, as monthParam
	Next      string
	ThisMonth bool // the month shown is the current one
	Summary   string
	Weekdays  []string
	Weeks     [][]calendarDay
	Undated   int // open tasks without a due date
}

// calendarDay is a day of the grid, which may be in the months around it.
type calendarDay struct {
	Date    string // YYYY-MM-DD
	Number  int
	Label   string // such as "Mon, Dec 21"
	Outside bool   // isn't in the month shown
	Today   bool
	Items   []calendarItem
}

// calendarItem is a task due on a day, or an event on it.
type calendarItem struct {
	Task     bool
	Href     string // to edit a task
	Priority string
	Time     string // empty for all-day events and tasks
	Title    string
	Details  string
	Late     bool
	Struck   bool

	rank int // all-day events, then tasks, then events with a time
}

func (s *Server) calendarPage(w http.ResponseWriter, r *http.Request, userID, spaceID string) error {
	space, spaces, err := s.space(r.Context(), userID, spaceID)
	if err != nil {
		return err
	}
	now := s.now(r)
	month := now
	if v := r.FormValue("month"); v != "" {
		month, err = time.ParseInLocation(monthParam, v, now.Location())
		if err != nil {
			return &statusError{status: http.StatusBadRequest, message: fmt.Sprintf("invalid month %q, want YYYY-MM", v)}
		}
	}
	events, err := s.itemsText(r.Context(), spaceID, planner.KindEvents)
	if err != nil {
		return err
	}
	tasks, err := s.itemsText(r.Context(), spaceID, planner.KindTasks)
	if err != nil {
		return err
	}

	data := calendarPage{Space: space, Spaces: spaces, Kind: "calendar"}
	if err := data.fill(events, tasks, month, now); err != nil {
		return err
	}
	return render(w, http.StatusOK, "calendar", page{Title: "Calendar", SignedIn: true, Data: data})
}

// fill lays out the weeks of the month that has the date month, with the events
// and tasks in them, in the time zone of now.
func (p *calendarPage) fill(eventsText, tasksText string, month, now time.Time) error {
	events, tasks, err := parseItems(eventsText, tasksText, now.Location())
	if err != nil {
		return err
	}
	loc := now.Location()
	first := time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, loc)
	p.Month = first.Format(monthTitle)
	p.Prev = first.AddDate(0, -1, 0).Format(monthParam)
	p.Next = first.AddDate(0, 1, 0).Format(monthParam)
	p.ThisMonth = first.Year() == now.Year() && first.Month() == now.Month()

	start := weekStart(first)
	last := first.AddDate(0, 1, -1)
	n := planner.DaysBetween(start, last) + 1
	days := layoutDays(events, tasks, p.Space.ID, start, (n+6)/7*7, now)
	for i := range days {
		days[i].Outside = days[i].Date < planner.FormatDate(first) || days[i].Date > planner.FormatDate(last)
	}
	for _, d := range days[:7] {
		p.Weekdays = append(p.Weekdays, d.Label[:3])
	}

	inMonth := 0
	for _, o := range calendartxt.Between(events, start, start.AddDate(0, 0, len(days))) {
		begin, _, lastDay := occurrenceSpan(o, loc)
		if planner.DaysBetween(first, lastDay) >= 0 && planner.DaysBetween(begin, last) >= 0 {
			inMonth++
		}
	}
	due := 0
	for _, t := range tasks {
		date, ok := planner.Due(t)
		switch {
		case t.Done:
		case !ok:
			p.Undated++
		case planner.DaysBetween(first, date) >= 0 && planner.DaysBetween(date, last) >= 0:
			due++
		}
	}

	for week := range slices.Chunk(days, 7) {
		p.Weeks = append(p.Weeks, week)
	}
	p.Summary = fmt.Sprintf("%s · %s · %s", p.Month, plural(inMonth, "event"), plural(due, "task")+" due")
	return nil
}

func parseItems(eventsText, tasksText string, loc *time.Location) ([]calendartxt.Event, []todotxt.Task, error) {
	events, err := calendartxt.Parse(strings.NewReader(eventsText), loc)
	if err != nil {
		return nil, nil, err
	}
	tasks, err := todotxt.Parse(strings.NewReader(tasksText))
	return events, tasks, err
}

// weekStart returns the Monday on or before a date, at midnight.
func weekStart(date time.Time) time.Time {
	y, m, d := date.Date()
	return time.Date(y, m, d-(int(date.Weekday())+6)%7, 0, 0, 0, 0, date.Location())
}

// occurrenceSpan returns when an occurrence begins and ends in the time zone
// loc, and the last day it's on. All-day events end on that day, and others
// just before the time they end.
func occurrenceSpan(o calendartxt.Occurrence, loc *time.Location) (begin, end, lastDay time.Time) {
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

// layoutDays returns n days from start, with the events on them and the tasks due
// on them, in the time zone of now.
func layoutDays(events []calendartxt.Event, tasks []todotxt.Task, spaceID string, start time.Time, n int, now time.Time) []calendarDay {
	days := make([]calendarDay, n)
	for i := range days {
		date := start.AddDate(0, 0, i)
		days[i] = calendarDay{
			Date:   date.Format(time.DateOnly),
			Number: date.Day(),
			Label:  date.Format(dayDate),
			Today:  planner.DaysBetween(date, now) == 0,
		}
	}
	add := func(i int, item calendarItem) {
		if i >= 0 && i < len(days) {
			days[i].Items = append(days[i].Items, item)
		}
	}

	for _, o := range calendartxt.Between(events, start, start.AddDate(0, 0, n)) {
		begin, end, lastDay := occurrenceSpan(o, now.Location())
		from, to := planner.DaysBetween(start, begin), planner.DaysBetween(start, lastDay)
		item := eventItem(o)
		for i := max(from, 0); i <= min(to, len(days)-1); i++ {
			day := item
			switch {
			case o.AllDay:
			case i == from && from == to && !end.Equal(begin):
				day.Time, day.rank = begin.Format(clockTime)+"–"+end.Format(clockTime), 2
			case i == from:
				day.Time, day.rank = begin.Format(clockTime), 2
			case i == to:
				day.Time = "until " + end.Format(clockTime)
			}
			add(i, day)
		}
	}
	for _, t := range tasks {
		if date, ok := planner.Due(t); ok {
			add(planner.DaysBetween(start, date), taskItem(t, date, now, spaceID))
		}
	}

	for i := range days {
		slices.SortStableFunc(days[i].Items, func(a, b calendarItem) int { return cmp.Compare(a.rank, b.rank) })
	}
	return days
}

// eventItem returns an occurrence of an event, without its time.
func eventItem(o calendartxt.Occurrence) calendarItem {
	item := calendarItem{
		Title:   o.Description,
		Details: names(o.Projects, o.Contexts),
		Struck:  o.Status == calendartxt.Cancelled,
	}
	if item.Title == "" {
		item.Title, item.Details = item.Details, ""
	}
	if o.Location != "" {
		item.Details = join(strings.Join(strings.Fields(o.Location), " "), item.Details)
	}
	if o.Status == calendartxt.Cancelled || o.Status == calendartxt.Tentative {
		item.Details = join(string(o.Status), item.Details)
	}
	return item
}

// taskItem returns a task that's due on a date.
func taskItem(t todotxt.Task, due, now time.Time, spaceID string) calendarItem {
	row := taskRow(t)
	item := calendarItem{
		Task:    true,
		Title:   row.Title,
		Details: row.Details,
		Late:    !t.Done && planner.DaysBetween(now, due) < 0,
		Struck:  t.Done,
		rank:    1,
	}
	if t.Priority != todotxt.NoPriority {
		item.Priority = string(rune(t.Priority))
	}
	if row.ID != "" {
		item.Href = "/spaces/" + spaceID + "/tasks/edit?id=" + row.ID
	}
	return item
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
