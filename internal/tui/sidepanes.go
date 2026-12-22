package tui

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/todotxt"
)

// The side panes are only shown if there's still room for the main one.
const (
	namesWidth   = 24
	detailsWidth = 36
	minMainWidth = 80
)

// sideWidths returns the widths of the panes to the left and right of the main
// one, which are 0 for those that aren't shown. The details matter more than the
// names, so they come first, but they're hidden by a form as they aren't about it.
// Setting up syncing takes the full width, as neither is about that.
func (m model) sideWidths() (left, right int) {
	if m.asksToCreate() || m.connection != nil {
		return 0, 0
	}
	room := m.width - minMainWidth
	if m.form == nil && room >= detailsWidth {
		right = detailsWidth
	}
	if room >= namesWidth+detailsWidth {
		left = namesWidth
	}
	return left, right
}

// viewSidePane returns a pane with as many of the rows as fit.
func (m model) viewSidePane(rows []string, width, height int) string {
	lines := strings.Split(strings.Join(rows, "\n"), "\n")
	if room := max(1, height-m.styles.pane.GetVerticalFrameSize()); len(lines) > room {
		lines = append(lines[:room-1], m.styles.muted.Render("…"))
	}
	return m.styles.pane.Width(width).Height(height).Render(strings.Join(lines, "\n"))
}

// renderNames lists the projects and contexts of what the focused pane is about,
// with how many items have each, except for completed tasks. The calendar has both tasks and events.
func (m model) renderNames(width int) []string {
	var projects, contexts [][]string
	if m.focus != paneEvents {
		for _, t := range m.tasks[:m.openTasks()] {
			projects, contexts = append(projects, t.Projects), append(contexts, t.Contexts)
		}
	}
	if m.focus != paneTasks {
		seen := make(map[int]bool) // as an event may repeat
		for _, o := range m.events {
			if !seen[o.Index] {
				seen[o.Index] = true
				projects, contexts = append(projects, o.Projects), append(contexts, o.Contexts)
			}
		}
	}

	var rows []string
	add := func(title, prefix string, lists [][]string) {
		if len(rows) > 0 {
			rows = append(rows, "")
		}
		rows = append(rows, m.styles.title.Render(title))
		counts := planner.CountNames(lists)
		if len(counts) == 0 {
			rows = append(rows, m.styles.muted.Render("None"))
		}
		for _, c := range counts {
			count := strconv.Itoa(c.Count)
			name := fit(clean(prefix+c.Name), max(0, width-len(count)-1))
			rows = append(rows, name+" "+m.styles.muted.Render(count))
		}
	}
	add("Projects", "+", projects)
	add("Contexts", "@", contexts)
	return rows
}

// renderDetails describes the selected item, or what's on the selected day of the
// calendar.
func (m model) renderDetails(width int) []string {
	switch {
	case m.today.IsZero(): // nothing is loaded yet
	case m.focus == paneCalendar:
		y, month, d := m.day.Date()
		day := planner.Days(m.calendar, m.tasks, time.Date(y, month, d, 0, 0, 0, 0, time.Local), 1)[0]
		rows := []string{m.styles.title.Render(formatDay(m.today, m.day))}
		events, tasks := splitItems(day.Items)
		if len(events) > 0 {
			rows = append(rows, "", m.styles.day.Render("Events"))
			rows = append(rows, m.renderDayItems(events, width)...)
		}
		if len(tasks) > 0 {
			rows = append(rows, "", m.styles.day.Render("Tasks"))
			rows = append(rows, m.renderDayItems(tasks, width)...)
		}
		if len(day.Items) == 0 {
			rows = append(rows, "", m.styles.muted.Render("Nothing on this day"))
		}
		return rows
	case m.focus == paneTasks && len(m.tasks) > 0:
		return m.renderTaskDetails(m.tasks[m.selected[paneTasks]], width)
	case m.focus == paneEvents && len(m.events) > 0:
		return m.renderEventDetails(m.events[m.selected[paneEvents]], width)
	}
	return []string{m.styles.title.Render("Details"), "", m.styles.muted.Render("Nothing selected")}
}

func (m model) renderTaskDetails(t todotxt.Task, width int) []string {
	title, _ := planner.TaskTitle(t)
	d := m.newDetails(title, width)
	if t.Priority != todotxt.NoPriority {
		d.add("priority", string(rune(t.Priority)))
	}
	due, hasDue := planner.Due(t)
	switch {
	case t.Done:
		d.add("completed", planner.FormatDate(t.CompletedOn))
		d.add("due", planner.FormatDate(due))
	case hasDue:
		style := m.styles.muted
		if m.overdue(t) {
			style = m.styles.alert
		}
		d.addStyled("due", planner.FormatDate(due)+" "+style.Render(relativeDay(m.today, due)))
	}
	d.add("created", planner.FormatDate(t.CreatedOn))
	d.addNames(t.Projects, t.Contexts)
	d.addTags(t.Tags, func(key string) bool { return key == "id" || key == "due" && hasDue })
	return d.rows
}

func (m model) renderEventDetails(o calendartxt.Occurrence, width int) []string {
	e := o.Event
	title, _ := planner.EventTitle(e)
	d := m.newDetails(title, width)
	format := func(t time.Time) string {
		if t.IsZero() || e.AllDay {
			return planner.FormatDate(t)
		}
		return t.Local().Format(time.DateOnly + " 15:04")
	}
	d.add("starts", format(e.Start))
	d.add("ends", format(e.End))
	// Only the event that it's an occurrence of has the rule.
	if series := m.calendar[o.Index]; series.Repeat != nil {
		d.add("repeats", "every "+planner.InputOf(series).Every)
	}
	d.add("location", e.Location)
	d.add("status", string(e.Status))
	d.addNames(e.Projects, e.Contexts)
	d.add("url", e.URL)
	d.add("notes", e.Notes)
	d.addTags(e.Tags, func(string) bool { return false })
	return d.rows
}

// details are rows with the fields of an item.
type details struct {
	rows   []string
	width  int
	styles styles
}

func (m model) newDetails(title string, width int) *details {
	heading := m.styles.title.Width(max(1, width)).Render(clean(title))
	return &details{rows: []string{heading, ""}, width: width, styles: m.styles}
}

// add adds a field, unless it's empty.
func (d *details) add(label, value string) {
	if value != "" {
		d.addStyled(label, clean(value))
	}
}

func (d *details) addStyled(label, value string) {
	const labelWidth = 10
	label = d.styles.muted.Render(fit(ansi.Truncate(clean(label), labelWidth-1, "…"), labelWidth))
	value = lipgloss.NewStyle().Width(max(1, d.width-labelWidth)).Render(value)
	d.rows = append(d.rows, lipgloss.JoinHorizontal(lipgloss.Top, label, value))
}

func (d *details) addNames(projects, contexts []string) {
	join := func(prefix string, names []string) string {
		if len(names) == 0 {
			return ""
		}
		return prefix + strings.Join(names, " "+prefix)
	}
	d.add("projects", join("+", projects))
	d.add("contexts", join("@", contexts))
}

func (d *details) addTags(tags map[string]string, skip func(key string) bool) {
	for _, key := range slices.Sorted(maps.Keys(tags)) {
		if !skip(key) {
			d.add(key, tags[key])
		}
	}
}

// relativeDay says how far a date is from today.
func relativeDay(today, date time.Time) string {
	switch days := planner.DaysBetween(today, date); {
	case days == 0:
		return "today"
	case days == 1:
		return "tomorrow"
	case days == -1:
		return "yesterday"
	case days < 0:
		return fmt.Sprintf("%d days ago", -days)
	default:
		return fmt.Sprintf("in %d days", days)
	}
}
