package server

import (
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
	Kind      string // "calendar", to share the navigation with listPage
	Today     string // YYYY-MM-DD
	Month     string // such as "December 2026"
	Prev      string // months, as monthParam
	Next      string
	ThisMonth bool // the month shown is the current one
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
	itemRef
	Task     bool
	Priority string
	Time     string // empty for all-day events and tasks
	Title    string
	Details  string
	Late     bool
	Struck   bool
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
	prefs, err := s.calendarPreferences(r.Context(), userID)
	if err != nil {
		return err
	}
	items, err := s.spaceItems(r.Context(), spaceID)
	if err != nil {
		return err
	}

	data := calendarPage{Space: space, Kind: "calendar"}
	if err := data.fill(items.events, items.tasks, month, now, prefs); err != nil {
		return err
	}
	for _, week := range data.Weeks {
		for _, day := range week {
			for i := range day.Items {
				day.Items[i].Revision = items.revision(day.Items[i].itemRef)
			}
		}
	}
	return render(w, http.StatusOK, "calendar", page{
		Title:    "Calendar",
		SignedIn: true,
		Notice:   s.takeNotice(w, r),
		Menu:     &spaceMenu{Current: space, Spaces: spaces, View: data.Kind},
		Data:     data,
	})
}

// fill lays out the weeks of the month that has the date month, with the events
// and tasks in them, in the time zone of now.
func (p *calendarPage) fill(eventsText, tasksText string, month, now time.Time, prefs calendarPreferences) error {
	events, tasks, err := parseItems(eventsText, tasksText, now.Location())
	if err != nil {
		return err
	}
	loc := now.Location()
	first := time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, loc)
	p.Today = planner.FormatDate(now)
	p.Month = first.Format(monthTitle)
	p.Prev = first.AddDate(0, -1, 0).Format(monthParam)
	p.Next = first.AddDate(0, 1, 0).Format(monthParam)
	p.ThisMonth = first.Year() == now.Year() && first.Month() == now.Month()

	start, n := planner.MonthWeeks(first, prefs.weekStart)
	last := first.AddDate(0, 1, -1)
	days := layoutDays(events, tasks, p.Space.ID, start, n, now, prefs.clock)
	for i := range days {
		days[i].Outside = days[i].Date < planner.FormatDate(first) || days[i].Date > planner.FormatDate(last)
	}
	for _, d := range days[:7] {
		p.Weekdays = append(p.Weekdays, d.Label[:3])
	}

	for _, t := range tasks {
		if _, ok := planner.Due(t); !ok && !t.Done {
			p.Undated++
		}
	}

	for week := range slices.Chunk(days, 7) {
		p.Weeks = append(p.Weeks, week)
	}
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

// layoutDays returns n days from start, with the events on them and the tasks due
// on them, in the time zone of now.
func layoutDays(events []calendartxt.Event, tasks []todotxt.Task, spaceID string, start time.Time, n int, now time.Time, clock planner.Clock) []calendarDay {
	var days []calendarDay
	for _, d := range planner.Days(events, tasks, start.In(now.Location()), n, clock) {
		day := calendarDay{
			Date:   d.Date.Format(time.DateOnly),
			Number: d.Date.Day(),
			Label:  d.Date.Format(dayDate),
			Today:  planner.DaysBetween(d.Date, now) == 0,
		}
		for _, item := range d.Items {
			if item.Task != nil {
				day.Items = append(day.Items, taskItem(*item.Task, d.Date, now, spaceID))
				continue
			}
			c := eventItem(*item.Event, events, spaceID, now)
			c.Time = item.Time
			day.Items = append(day.Items, c)
		}
		days = append(days, day)
	}
	return days
}

// eventItem returns an occurrence of an event, without its time.
func eventItem(o calendartxt.Occurrence, events []calendartxt.Event, spaceID string, now time.Time) calendarItem {
	title, details := planner.EventTitle(o.Event)
	return calendarItem{itemRef: eventRef(events[o.Index], spaceID), Title: title, Details: details, Struck: planner.EventOver(o, now)}
}

// taskItem returns a task that's due on a date.
func taskItem(t todotxt.Task, due, now time.Time, spaceID string) calendarItem {
	row := taskRow(t)
	item := calendarItem{
		itemRef: taskRef(t, spaceID),
		Task:    true,
		Title:   row.Title,
		Details: row.Details,
		Late:    !t.Done && planner.DaysBetween(now, due) < 0,
		Struck:  t.Done,
	}
	item.Priority = row.Priority
	return item
}
