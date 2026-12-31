package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/internal/api"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/internal/syncer"
	"joelw.dev/planner/todotxt"
)

// How many days of events are shown, starting today.
const eventDays = 30

// listPage shows the tasks and events of a space together, like the list of the
// terminal UI.
type listPage struct {
	Space  api.Space
	Kind   string // "list", to share the navigation with calendarPage
	Groups []itemGroup
	Done   []itemRow // tasks
	Names  []string  // projects and contexts in Groups, to filter by
	Form   lineForm
	Notice string
	Sort   preferenceRow // by date if there's no value

	// WeekStart is the day that weeks start on when choosing a date, from 0 for
	// Sunday.
	WeekStart int
}

type itemGroup struct {
	Title string
	Rows  []itemRow
}

// itemRow is a task or an occurrence of an event.
type itemRow struct {
	itemRef
	Priority string
	Title    string
	Details  string   // projects and contexts
	Names    []string // the same, even if they're the title
	Facts    []planner.Fact
	When     string
	Late     bool
	Struck   bool
}

// Task reports whether it's a task.
func (r itemRow) Task() bool { return r.Kind == planner.KindTasks }

// itemRef is what a page needs to change an item.
type itemRef struct {
	Kind     string
	ID       string
	Replaces string // the date of the occurrence that an event takes the place of
	Revision string // that the user sees
	Path     string // to change it, followed by what to do
	Href     string // to edit it
	Done     bool
	Repeats  bool
}

func taskRef(t todotxt.Task, spaceID string) itemRef {
	return itemRef{Kind: planner.KindTasks, ID: t.Tags["id"], Done: t.Done}.in(spaceID)
}

func eventRef(e calendartxt.Event, spaceID string) itemRef {
	return itemRef{Kind: planner.KindEvents, ID: e.ID, Replaces: planner.FormatDate(e.Replaces), Repeats: e.Repeat != nil || len(e.Also) > 0}.in(spaceID)
}

// in returns the reference with the paths for a space, if the item has an ID.
func (r itemRef) in(spaceID string) itemRef {
	if r.ID == "" {
		return r
	}
	r.Path = spacePath(spaceID) + "/" + r.Kind + "/" + url.PathEscape(r.ID)
	r.Href = r.Path
	if r.Replaces != "" {
		r.Href += "?" + url.Values{"replaces": {r.Replaces}}.Encode()
	}
	return r
}

func spacePath(spaceID string) string { return "/spaces/" + url.PathEscape(spaceID) }

func (s *Server) listPage(w http.ResponseWriter, r *http.Request, userID, spaceID string) error {
	var form lineForm
	if date, err := time.Parse(time.DateOnly, r.FormValue("date")); err == nil { // chosen in the calendar
		form.Line, form.Focus = planner.FormatDate(date)+" ", true
		form.Original = form.Line
	}
	return s.renderList(w, r, userID, spaceID, http.StatusOK, form, "")
}

// oldListPage is for links to the lists that only had tasks or events.
func (s *Server) oldListPage(w http.ResponseWriter, r *http.Request, _, spaceID string) error {
	redirectToList(w, r, spaceID, "")
	return nil
}

// redirectToList goes to the list, to show the item with the ID saved, if any.
func redirectToList(w http.ResponseWriter, r *http.Request, spaceID, saved string) {
	path := spacePath(spaceID)
	if saved != "" {
		path += "?" + url.Values{"saved": {saved}}.Encode()
	}
	http.Redirect(w, r, path, http.StatusSeeOther)
}

// renderList shows the items of a space. If there's an error with what's in the
// form, message says what it is.
func (s *Server) renderList(w http.ResponseWriter, r *http.Request, userID, spaceID string, status int, form lineForm, message string) error {
	space, spaces, err := s.space(r.Context(), userID, spaceID)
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
	sort, err := s.db.Preference(r.Context(), userID, listSortPreference)
	if err != nil {
		return err
	}
	if !listSort.has(sort) {
		sort = listSort.Choices[0].Value
	}
	now := s.now(r)
	data := listPage{Space: space, Kind: "list", Form: form, Sort: preferenceRow{listSort, sort}, WeekStart: int(prefs.weekStart)}
	if err := data.fill(items.events, items.tasks, now, prefs.clock, r.FormValue("saved")); err != nil {
		return err
	}
	for _, rows := range append([]itemGroup{{Rows: data.Done}}, data.Groups...) {
		for i := range rows.Rows {
			rows.Rows[i].Revision = items.revision(rows.Rows[i].itemRef)
		}
	}
	return render(w, status, "list", page{
		Title:    "List",
		SignedIn: true,
		Error:    message,
		Notice:   s.takeNotice(w, r),
		Menu:     &spaceMenu{Current: space, Spaces: spaces},
		Data:     data,
	})
}

// fill groups the tasks and upcoming events by when they matter, in the time zone
// of now, or by priority if that's how they're sorted. If the event with the ID saved isn't shown, there's a notice about it.
func (p *listPage) fill(eventsText, tasksText string, now time.Time, clock planner.Clock, saved string) error {
	events, tasks, err := parseItems(eventsText, tasksText, now.Location())
	if err != nil {
		return err
	}
	slices.SortStableFunc(tasks, planner.CompareTasks)
	y, m, d := now.Date()
	midnight := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	occurrences := calendartxt.Between(events, midnight, midnight.AddDate(0, 0, eventDays))
	today := planner.DateOf(now)

	if i := slices.IndexFunc(events, func(e calendartxt.Event) bool { return saved != "" && e.ID == saved }); i >= 0 &&
		!slices.ContainsFunc(occurrences, func(o calendartxt.Occurrence) bool { return o.ID == saved }) {
		p.Notice = fmt.Sprintf("Saved %s on %s, which isn't in the next %d days.", events[i].Summary(), events[i].Start.Format(fullDate), eventDays)
	}

	var agenda []planner.AgendaGroup
	if p.Sort.Value == sortByPriority {
		agenda = planner.AgendaByPriority(tasks, occurrences)
	} else {
		agenda = planner.Agenda(tasks, occurrences, today, now.Location())
	}
	for _, g := range agenda {
		var rows []itemRow
		for _, item := range g.Items {
			if item.Task == nil {
				row := eventRow(*item.Event, events, p.Space.ID, now, clock)
				if g.Kind == planner.AgendaEvents {
					row.When = eventDay(*item.Event, now) + " · " + row.When
				}
				rows = append(rows, row)
				continue
			}
			task := *item.Task
			description, facts := planner.TaskFacts(task)
			task.Description = description
			row := taskRow(task)
			row.Facts = facts
			row.itemRef = taskRef(*item.Task, p.Space.ID)
			switch g.Kind {
			case planner.AgendaCompleted:
				row.When = "Done"
				if on := item.Task.CompletedOn; !on.IsZero() {
					row.When += " " + formatDate(on, now)
				}
			case planner.AgendaOverdue, planner.AgendaPriority:
				if due, ok := planner.Due(*item.Task); ok {
					row.When, row.Late = planner.DueLabel(due, now)
				}
			}
			rows = append(rows, row)
		}
		if g.Kind == planner.AgendaCompleted {
			p.Done = rows
			continue
		}
		p.Groups = append(p.Groups, itemGroup{groupTitle(g, today), rows})
		for _, row := range rows {
			p.Names = append(p.Names, row.Names...)
		}
	}
	// Projects are first, as + sorts before @. They aren't by how common they are, so
	// that they stay in place when items change.
	slices.Sort(p.Names)
	p.Names = slices.Compact(p.Names)
	return nil
}

func groupTitle(g planner.AgendaGroup, today time.Time) string {
	switch g.Kind {
	case planner.AgendaOverdue:
		return fmt.Sprintf("Overdue · %d", len(g.Items))
	case planner.AgendaNoDate:
		return fmt.Sprintf("No date · %d", len(g.Items))
	case planner.AgendaPriority:
		if g.Priority == todotxt.NoPriority {
			return fmt.Sprintf("No priority · %d", len(g.Items))
		}
		return fmt.Sprintf("Priority %c · %d", rune(g.Priority), len(g.Items))
	case planner.AgendaEvents:
		return fmt.Sprintf("Events · %d", len(g.Items))
	}
	title := g.Date.Format(dayDate)
	switch planner.DaysBetween(today, g.Date) {
	case 0:
		return "Today · " + title
	case 1:
		return "Tomorrow · " + title
	}
	return title
}

// eventDay returns the day that an event is listed under, for lists that aren't
// grouped by it.
func eventDay(o calendartxt.Occurrence, now time.Time) string {
	start := o.Start
	if !o.AllDay {
		start = start.In(now.Location())
	}
	if planner.DaysBetween(now, start) <= 0 {
		return "Today"
	}
	return start.Format(dayDate)
}

// prefixed returns projects and contexts as they're written in a line.
func prefixed(projects, contexts []string) []string {
	var names []string
	for _, name := range projects {
		names = append(names, "+"+name)
	}
	for _, name := range contexts {
		names = append(names, "@"+name)
	}
	return names
}

// taskRow returns a task, without when it's due.
func taskRow(t todotxt.Task) itemRow {
	row := itemRow{Struck: t.Done, Names: prefixed(t.Projects, t.Contexts)}
	row.Title, row.Details = planner.TaskTitle(t)
	if t.Priority != todotxt.NoPriority {
		row.Priority = string(rune(t.Priority))
	}
	return row
}

// eventRow returns an occurrence of one of events.
func eventRow(o calendartxt.Occurrence, events []calendartxt.Event, spaceID string, now time.Time, clock planner.Clock) itemRow {
	start, end := o.Start, o.End
	if !o.AllDay {
		start = start.In(now.Location())
		if !end.IsZero() {
			end = end.In(now.Location())
		}
	}
	row := itemRow{
		itemRef: eventRef(events[o.Index], spaceID),
		When:    planner.EventLabel(start, end, o.AllDay, now, now, clock),
		Struck:  planner.EventOver(o, now),
		Names:   prefixed(o.Projects, o.Contexts),
	}
	// The status and location are facts here.
	named := o.Event
	named.Status, named.Location = "", ""
	row.Title, row.Details = planner.EventTitle(named)
	row.Facts = planner.EventFacts(o.Event, events[o.Index])
	return row
}

// spaceItems are the items of a space, one per line.
type spaceItems struct {
	events, tasks string
	revisions     map[[2]string]string // by kind and ID
}

func (i spaceItems) revision(ref itemRef) string { return i.revisions[[2]string{ref.Kind, ref.ID}] }

func (s *Server) spaceItems(ctx context.Context, spaceID string) (spaceItems, error) {
	items := spaceItems{revisions: make(map[[2]string]string)}
	for kind, text := range map[string]*string{planner.KindEvents: &items.events, planner.KindTasks: &items.tasks} {
		all, err := s.db.Changes(ctx, spaceID, kind, "")
		if err != nil {
			return spaceItems{}, err
		}
		texts := make([]string, len(all.Items))
		for i, item := range all.Items {
			texts[i] = item.Text
			items.revisions[[2]string{kind, item.ID}] = item.Revision
		}
		*text = strings.Join(texts, "\n")
	}
	return items, nil
}

// errChanged is for deleting an item that isn't as the user saw it.
var errChanged = &statusError{status: http.StatusConflict, message: "it was changed elsewhere, so check it again before deleting it"}

// deleteFromPage deletes a task, or an event with all of its repeats.
func (s *Server) deleteFromPage(kind string) memberHandler {
	return func(w http.ResponseWriter, r *http.Request, userID, spaceID string) error {
		id, revision := r.PathValue("id"), r.PostFormValue("revision")
		item, err := s.db.Item(r.Context(), spaceID, kind, id)
		if err != nil {
			return err
		}
		if item.Revision != revision {
			return errChanged
		}
		var rest *string // of the item
		op := syncer.Delete
		if kind == planner.KindEvents {
			events, i, err := findEvent(item, r.FormValue("replaces"))
			if err != nil {
				return err
			}
			if events = planner.RemoveEvent(events, i); len(events) > 0 {
				text := eventsText(events)
				if err := checkItem(kind, id, text); err != nil {
					return err
				}
				rest, op = &text, syncer.Update
			}
		}
		_, err = s.write(r.Context(), userID, spaceID, kind, id, revision, rest, op)
		if errors.Is(err, syncer.ErrConflict) {
			return errChanged
		}
		if err != nil {
			return err
		}
		redirectToList(w, r, spaceID, "")
		return nil
	}
}
