package server

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // the server may not have time zones

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/internal/api"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/todotxt"
)

// How many days of events are shown, starting today.
const eventDays = 30

const (
	shortDate = "Jan 2"
	dayDate   = "Mon, Jan 2"
	fullDate  = "Jan 2, 2006"
	clockTime = "15:04"
)

// itemsPage shows the tasks or events of a space.
type itemsPage struct {
	Space   api.Space
	Spaces  []api.Space
	Kind    string
	Summary string
	Groups  []itemGroup
	Done    []itemRow // tasks
	Empty   string    // shown if there are no groups
	Form    any       // to add an item, a taskForm or eventForm
	Notice  string
}

type itemGroup struct {
	Title string
	Rows  []itemRow
}

// itemRow is a task or an occurrence of an event.
type itemRow struct {
	ID       string // of a task
	Done     bool
	Priority string
	Title    string
	Details  string // such as projects and contexts
	When     string
	Late     bool
	Struck   bool
}

// inSpace is for pages about a space of the user who's signed in.
func (s *Server) inSpace(h memberHandler) handler {
	return s.signedIn(func(w http.ResponseWriter, r *http.Request, sess *session) error {
		return s.owned(h)(w, r, sess.userID)
	})
}

func (s *Server) spacesPage(w http.ResponseWriter, r *http.Request, sess *session) error {
	spaces, err := s.store.spaces(r.Context(), sess.userID)
	if err != nil {
		return err
	}
	return render(w, http.StatusOK, "spaces", page{Title: "Spaces", SignedIn: true, Data: spaces})
}

func (s *Server) itemsPage(kind string) memberHandler {
	return func(w http.ResponseWriter, r *http.Request, userID, spaceID string) error {
		return s.renderItems(w, r, userID, spaceID, kind, http.StatusOK, nil, "")
	}
}

// renderItems shows the items of a space. The form is for adding one, or nil for an
// empty one, and message is an error with it, if any.
func (s *Server) renderItems(w http.ResponseWriter, r *http.Request, userID, spaceID, kind string, status int, form any, message string) error {
	space, spaces, err := s.space(r.Context(), userID, spaceID)
	if err != nil {
		return err
	}
	text, err := s.itemsText(r.Context(), spaceID, kind)
	if err != nil {
		return err
	}

	data := itemsPage{Space: space, Spaces: spaces, Kind: kind, Form: form}
	now := s.now(r)
	title := "Tasks"
	if kind == planner.KindEvents {
		title = "Events"
		if form == nil {
			data.Form = eventForm{Date: planner.FormatDate(planner.DateOf(now))}
		}
		err = data.addEvents(text, now, r.FormValue("added"))
	} else {
		if form == nil {
			data.Form = taskForm{}
		}
		err = data.addTasks(text, now)
	}
	if err != nil {
		return err
	}
	return render(w, status, "items", page{Title: title, SignedIn: true, Error: message, Data: data})
}

// space returns a space of the user, and all of their spaces.
func (s *Server) space(ctx context.Context, userID, spaceID string) (api.Space, []api.Space, error) {
	spaces, err := s.store.spaces(ctx, userID)
	if err != nil {
		return api.Space{}, nil, err
	}
	i := slices.IndexFunc(spaces, func(space api.Space) bool { return space.ID == spaceID })
	if i < 0 {
		return api.Space{}, nil, errNotFound
	}
	return spaces[i], spaces, nil
}

// itemsText returns the items of a kind in a space, one per line.
func (s *Server) itemsText(ctx context.Context, spaceID, kind string) (string, error) {
	all, err := s.store.changes(ctx, spaceID, kind, "")
	if err != nil {
		return "", err
	}
	texts := make([]string, len(all.Items))
	for i, item := range all.Items {
		texts[i] = item.Text
	}
	return strings.Join(texts, "\n"), nil
}

// now returns the time in the time zone of the browser.
func (s *Server) now(r *http.Request) time.Time { return time.Now().In(s.timeZone(r)) }

// timeZone returns the time zone of the browser, which a script puts in a cookie.
// Until it has, that's the server's.
func (s *Server) timeZone(r *http.Request) *time.Location {
	if c, err := r.Cookie("timezone"); err == nil && c.Value != "" {
		if loc, err := time.LoadLocation(c.Value); err == nil {
			return loc
		}
	}
	return time.Local
}

// addTasks groups the open tasks by priority, with those due first at the top.
func (p *itemsPage) addTasks(text string, now time.Time) error {
	tasks, err := todotxt.Parse(strings.NewReader(text))
	if err != nil {
		return err
	}
	var open, done []todotxt.Task
	for _, t := range tasks {
		if t.Done {
			done = append(done, t)
		} else {
			open = append(open, t)
		}
	}
	slices.SortStableFunc(open, planner.CompareTasks)
	slices.SortStableFunc(done, func(a, b todotxt.Task) int { return b.CompletedOn.Compare(a.CompletedOn) })

	late := 0
	for _, t := range open {
		row := taskRow(t)
		title := "No priority"
		if t.Priority != todotxt.NoPriority {
			row.Priority = string(rune(t.Priority))
			title = "Priority " + row.Priority
		}
		if due, ok := planner.Due(t); ok {
			row.When, row.Late = dueLabel(due, now)
		}
		if row.Late {
			late++
		}
		p.add(title, row)
	}
	for _, t := range done {
		row := taskRow(t)
		row.When = "Done"
		if !t.CompletedOn.IsZero() {
			row.When += " " + formatDate(t.CompletedOn, now)
		}
		p.Done = append(p.Done, row)
	}
	p.Summary = fmt.Sprintf("%d open", len(open))
	if late > 0 {
		p.Summary += fmt.Sprintf(" · %d overdue", late)
	}
	p.Empty = "No open tasks."
	return nil
}

func taskRow(t todotxt.Task) itemRow {
	row := itemRow{ID: t.Tags["id"], Done: t.Done, Title: t.Description, Details: names(t.Projects, t.Contexts)}
	if row.Title == "" {
		row.Title, row.Details = row.Details, ""
	}
	return row
}

// addEvents groups upcoming events by day. Those that began earlier are under
// today. If the event with the ID added isn't shown, there's a notice about it.
func (p *itemsPage) addEvents(text string, now time.Time, added string) error {
	events, err := calendartxt.Parse(strings.NewReader(text), now.Location())
	if err != nil {
		return err
	}
	y, m, d := now.Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	occurrences := calendartxt.Between(events, today, today.AddDate(0, 0, eventDays))

	if i := slices.IndexFunc(events, func(e calendartxt.Event) bool { return added != "" && e.ID == added }); i >= 0 &&
		!slices.ContainsFunc(occurrences, func(o calendartxt.Occurrence) bool { return o.Index == i }) {
		p.Notice = fmt.Sprintf("Added %s on %s, which isn't in the next %d days.", events[i].Summary(), events[i].Start.Format(fullDate), eventDays)
	}

	type day struct {
		number int // from today
		rows   []itemRow
	}
	var days []day
	for _, o := range occurrences {
		start, end := o.Start, o.End
		if !o.AllDay {
			start = start.In(now.Location())
			if !end.IsZero() {
				end = end.In(now.Location())
			}
		}
		n := max(planner.DaysBetween(today, start), 0)
		i, exists := slices.BinarySearchFunc(days, n, func(d day, n int) int { return cmp.Compare(d.number, n) })
		if !exists {
			days = slices.Insert(days, i, day{number: n})
		}
		row := itemRow{
			Title:   o.Description,
			Details: names(o.Projects, o.Contexts),
			When:    eventLabel(start, end, o.AllDay, today, now),
			Struck:  o.Status == calendartxt.Cancelled,
		}
		if o.Location != "" {
			row.Details = join(strings.Join(strings.Fields(o.Location), " "), row.Details)
		}
		if o.Status == calendartxt.Cancelled || o.Status == calendartxt.Tentative {
			row.Details = join(string(o.Status), row.Details)
		}
		days[i].rows = append(days[i].rows, row)
	}
	for _, d := range days {
		title := today.AddDate(0, 0, d.number).Format(dayDate)
		switch d.number {
		case 0:
			title = "Today · " + title
		case 1:
			title = "Tomorrow · " + title
		}
		p.Groups = append(p.Groups, itemGroup{title, d.rows})
	}
	p.Summary = fmt.Sprintf("Next %d days", eventDays)
	p.Empty = fmt.Sprintf("No events in the next %d days.", eventDays)
	return nil
}

// add adds a row to the last group, or to a new one if that has another title.
func (p *itemsPage) add(title string, row itemRow) {
	if n := len(p.Groups); n == 0 || p.Groups[n-1].Title != title {
		p.Groups = append(p.Groups, itemGroup{Title: title})
	}
	g := &p.Groups[len(p.Groups)-1]
	g.Rows = append(g.Rows, row)
}

func dueLabel(due, now time.Time) (label string, late bool) {
	switch days := planner.DaysBetween(now, due); {
	case days < 0:
		return "Late · " + formatDate(due, now), true
	case days == 0:
		return "Today", false
	case days <= 7:
		return due.Format(dayDate), false
	}
	return formatDate(due, now), false
}

// eventLabel says when an event is, on the day that it's listed under.
func eventLabel(start, end time.Time, allDay bool, today, now time.Time) string {
	began := planner.DaysBetween(start, today) > 0
	lasts := !end.IsZero() && planner.DaysBetween(start, end) > 0
	switch {
	case allDay && lasts:
		return "Until " + formatDate(end, now)
	case allDay:
		return "All day"
	case began:
		return "Until " + formatDate(end, now) + " " + end.Format(clockTime)
	case lasts:
		return start.Format(clockTime) + " – " + formatDate(end, now) + " " + end.Format(clockTime)
	case end.IsZero():
		return start.Format(clockTime)
	}
	return start.Format(clockTime) + "–" + end.Format(clockTime)
}

// formatDate leaves out the year if it's this one.
func formatDate(date, now time.Time) string {
	if date.Year() == now.Year() {
		return date.Format(shortDate)
	}
	return date.Format(fullDate)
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
