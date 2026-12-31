package server

import (
	"cmp"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	"joelw.dev/planner/internal/api"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/todotxt"
)

// How long the dashboard shows each page, in seconds, unless the query says.
const (
	dashboardInterval    = 15
	minDashboardInterval = 5
	maxDashboardInterval = 3600
)

// dashboardPage is a page for a screen that's always on. It goes through the
// day, the open tasks and the next two weeks of a space.
type dashboardPage struct {
	Space    api.Space
	Interval int // seconds for each page
	Date     string
	Summary  string // of the open tasks
	Hour12   bool   // times have AM or PM, which need more room

	// Today
	Now          []agendaRow // late tasks, and today's tasks and events
	Soon         []agendaRow // the next 7 days
	Month        calendarPage
	DoneThisWeek int
	PriorityA    int

	// Open tasks
	Tasks []itemGroup

	// This week and next
	Range    string
	Weekdays []string
	Days     []calendarDay
}

// agendaRow is a task or event in a list, with when it is.
type agendaRow struct {
	When string
	calendarItem
}

func (s *Server) dashboardPage(w http.ResponseWriter, r *http.Request, userID, spaceID string) error {
	space, _, err := s.space(r.Context(), userID, spaceID)
	if err != nil {
		return err
	}
	prefs, err := s.calendarPreferences(r.Context(), userID)
	if err != nil {
		return err
	}
	items, err := s.spaceItems(r.Context(), spaceID)
	if err != nil {
		return err
	}
	data := dashboardPage{Space: space, Interval: dashboardInterval}
	if v, err := strconv.Atoi(r.FormValue("interval")); err == nil {
		data.Interval = min(max(v, minDashboardInterval), maxDashboardInterval)
	}
	if err := data.fill(items.events, items.tasks, s.now(r), prefs); err != nil {
		return err
	}
	return render(w, http.StatusOK, "dashboard", page{Title: space.Name, SignedIn: true, Data: data})
}

func (p *dashboardPage) fill(eventsText, tasksText string, now time.Time, prefs calendarPreferences) error {
	events, tasks, err := parseItems(eventsText, tasksText, now.Location())
	if err != nil {
		return err
	}
	p.Date = now.Format("Monday, January 2")
	p.Hour12 = prefs.clock == planner.Clock12

	p.addTasks(tasks, now)

	p.Month.Space = p.Space
	if err := p.Month.fill(eventsText, tasksText, now, now, prefs); err != nil {
		return err
	}

	// Two weeks from the start of this one, which has today and the 7 days after it.
	start := planner.WeekStart(now, prefs.weekStart)
	p.Days = layoutDays(events, tasks, p.Space.ID, start, 14, now, prefs.clock)
	for _, d := range p.Days[:7] {
		p.Weekdays = append(p.Weekdays, d.Label[:3])
	}
	end := start.AddDate(0, 0, 13)
	p.Range = start.Format(shortDate) + " – " + end.Format(shortDate)
	if start.Month() == end.Month() {
		p.Range = start.Format(shortDate) + " – " + strconv.Itoa(end.Day())
	}

	// Late tasks come first, as the days before don't have them.
	var late []todotxt.Task
	for _, t := range tasks {
		if due, ok := planner.Due(t); ok && !t.Done && planner.DaysBetween(now, due) < 0 {
			late = append(late, t)
		}
		if !t.Done && t.Priority == 'A' {
			p.PriorityA++
		}
		if t.Done && !t.CompletedOn.IsZero() && planner.DaysBetween(start, t.CompletedOn) >= 0 && planner.DaysBetween(t.CompletedOn, now) >= 0 {
			p.DoneThisWeek++
		}
	}
	slices.SortStableFunc(late, func(a, b todotxt.Task) int {
		da, _ := planner.Due(a)
		db, _ := planner.Due(b)
		return cmp.Or(da.Compare(db), planner.CompareTasks(a, b))
	})
	for _, t := range late {
		due, _ := planner.Due(t)
		p.Now = append(p.Now, agendaRow{When: formatDate(due, now), calendarItem: taskItem(t, due, now, p.Space.ID)})
	}

	today := planner.DaysBetween(start, now)
	for i, d := range p.Days[today : today+8] {
		for _, item := range d.Items {
			if item.Task && item.Struck {
				continue // done
			}
			row := agendaRow{When: d.Label[:3] + " " + strconv.Itoa(d.Number), calendarItem: item}
			if i == 0 {
				row.When = item.Time
				switch {
				case item.Task:
					row.When = "Today"
				case row.When == "":
					row.When = "All day"
				}
				row.Time = ""
				p.Now = append(p.Now, row)
			} else {
				p.Soon = append(p.Soon, row)
			}
		}
	}
	return nil
}

// addTasks groups the open tasks by priority, with those due first at the top.
func (p *dashboardPage) addTasks(tasks []todotxt.Task, now time.Time) {
	open := slices.DeleteFunc(slices.Clone(tasks), func(t todotxt.Task) bool { return t.Done })
	slices.SortStableFunc(open, planner.CompareTasks)
	late := 0
	for _, t := range open {
		row := taskRow(t)
		title := "No priority"
		if row.Priority != "" {
			title = "Priority " + row.Priority
		}
		if due, ok := planner.Due(t); ok {
			row.When, row.Late = planner.DueLabel(due, now)
		}
		if row.Late {
			late++
		}
		if n := len(p.Tasks); n == 0 || p.Tasks[n-1].Title != title {
			p.Tasks = append(p.Tasks, itemGroup{Title: title})
		}
		g := &p.Tasks[len(p.Tasks)-1]
		g.Rows = append(g.Rows, row)
	}
	p.Summary = fmt.Sprintf("%d open", len(open))
	if late > 0 {
		p.Summary += fmt.Sprintf(" · %d overdue", late)
	}
}
