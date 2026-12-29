package tui

import (
	"errors"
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

// The sidebar is only shown if there's still room for the main view.
const (
	sidebarWidth = 36
	minMainWidth = 80
)

// sidebarWidth returns the width of the sidebar, which is 0 if it isn't shown. Setting
// up takes the full width, as there's nothing to say about that.
func (m model) sidebarWidth() int {
	if m.asksToCreate() || m.connection != nil || m.width < minMainWidth+sidebarWidth {
		return 0
	}
	return sidebarWidth
}

// viewSidebar returns as much as fits of what the user should know about the directory
// and what's focused, and of the projects and contexts.
func (m model) viewSidebar(width, height int) string {
	style := m.styles.sidebar
	inner := width - style.GetHorizontalFrameSize()
	rows := append(m.renderStatus(inner), "")
	if m.focus == focusEditor {
		rows = append(rows, m.renderDraft(inner)...)
	} else {
		rows = append(rows, m.renderDetails(inner)...)
	}
	rows = append(rows, m.renderNames(inner)...)
	lines := strings.Split(strings.Join(rows, "\n"), "\n")
	if len(lines) > height {
		lines = append(lines[:max(0, height-1)], m.styles.muted.Render("…"))
	}
	return style.Width(width).Height(height).Render(strings.Join(lines, "\n"))
}

// renderStatus says where the tasks and events are, how many there are and whether
// they're synced.
func (m model) renderStatus(width int) []string {
	const brand, folder = "☑ planner", "📁 "
	muted := m.styles.muted
	version := ansi.Truncate(shortVersion(planner.Version()), max(0, width-ansi.StringWidth(brand)-1), "…")
	gap := strings.Repeat(" ", max(1, width-ansi.StringWidth(brand)-ansi.StringWidth(version)))
	rows := []string{m.styles.title.Render(brand) + gap + muted.Render(version), ""}
	if dir := clean(m.dir); dir != "" {
		if extra := ansi.StringWidth(folder+dir) - width; extra > 0 {
			dir = ansi.TruncateLeft(dir, extra+1, "…") // its end says the most
		}
		rows = append(rows, folder+muted.Render(dir), "")
	}
	if m.today.IsZero() {
		return append(rows, muted.Render("Loading…"))
	}

	late := 0
	for _, t := range m.tasks {
		if m.overdue(t) {
			late++
		}
	}
	todo := muted.Render(count(m.openTasks(), "task"))
	if late > 0 {
		todo += muted.Render(" • ") + m.styles.alert.Render(fmt.Sprintf("%d overdue", late))
	}
	upcoming := make(map[int]bool) // as an event may repeat
	for _, o := range m.events {
		upcoming[o.Index] = true
	}
	return append(rows, todo, muted.Render(count(len(upcoming), "event")), "", muted.Render("⟳  "+m.syncState()))
}

// shortVersion returns the version if it's a release, or else only that it's not.
func shortVersion(version string) string {
	if !strings.HasPrefix(version, "v") || strings.HasSuffix(version, "+dirty") {
		return "dev"
	}
	return clean(version)
}

// syncState says whether the files are synced, but not what went wrong.
func (m model) syncState() string {
	switch {
	case !m.files.linked:
		return "Not synced, ctrl+s to set up"
	case errors.Is(m.syncErr, planner.ErrNotLoggedIn): // the key to sync asks them to
		return "Logged out, ctrl+s to log in"
	case m.syncing, errors.Is(m.syncErr, planner.ErrFileChanged): // which is retried soon
		return "Syncing…"
	case m.syncErr != nil:
		return "Not syncing due to an error"
	case m.lastSync.IsZero():
		return "Not synced yet"
	}
	return "Synced " + ago(m.now.Sub(m.lastSync))
}

func ago(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return count(int(d.Minutes()), "minute") + " ago"
	}
	return count(int(d.Hours()), "hour") + " ago"
}

// count returns a number of things, such as "1 task" or "2 tasks".
func count(n int, name string) string {
	if n != 1 {
		name += "s"
	}
	return fmt.Sprintf("%d %s", n, name)
}

// heading returns a title with a line after it.
func (m model) heading(title string, width int) string {
	return m.styles.muted.Render(title + " " + strings.Repeat("─", max(0, width-ansi.StringWidth(title)-1)))
}

// renderNames lists the projects and contexts, with how many open tasks and events have
// each.
func (m model) renderNames(width int) []string {
	var projects, contexts [][]string
	for _, t := range m.tasks[:m.openTasks()] {
		projects, contexts = append(projects, t.Projects), append(contexts, t.Contexts)
	}
	seen := make(map[int]bool) // as an event may repeat
	for _, o := range m.events {
		if !seen[o.Index] {
			seen[o.Index] = true
			projects, contexts = append(projects, o.Projects), append(contexts, o.Contexts)
		}
	}

	var rows []string
	add := func(title, prefix string, lists [][]string) {
		counts := planner.CountNames(lists)
		if len(counts) == 0 {
			return
		}
		rows = append(rows, "", m.heading(title, width))
		for _, c := range counts {
			number := strconv.Itoa(c.Count)
			name := fit(clean(prefix+c.Name), max(0, width-len(number)-1))
			rows = append(rows, name+" "+m.styles.muted.Render(number))
		}
	}
	add("Projects", "+", projects)
	add("Contexts", "@", contexts)
	return rows
}

// renderDraft describes what the line in the editor says.
func (m model) renderDraft(width int) []string {
	f := m.form
	rows := []string{m.heading(f.item.title(), width)}
	text, failed := f.summary()
	item, ok := f.parse()
	switch wrap := lipgloss.NewStyle().Width(max(1, width)); {
	case failed:
		rows = append(rows, wrap.Inherit(m.styles.alert).Render(text))
	case f.saving || text != "" && !ok:
		rows = append(rows, wrap.Inherit(m.styles.muted).Render(text))
	case text == "":
		rows = append(rows, m.styles.muted.Render("Nothing written yet"))
	case item.task != nil:
		rows = append(rows, m.renderTaskDetails(*item.task, width)...)
	default:
		rows = append(rows, m.renderEventDetails(*item.event, *item.event, width)...)
	}
	example := newLineInput()
	example.Highlight = f.highlight
	example.SetWidth(width)
	example.SetValue(f.format.Example)
	return append(rows, "", m.heading("Example", width), example.View())
}

// renderDetails describes the selected item, or what's on the selected day of the
// calendar.
func (m model) renderDetails(width int) []string {
	if m.today.IsZero() {
		return nil // nothing is loaded yet
	}
	if item, ok := m.selectedItem(); ok {
		if item.Task != nil {
			return append([]string{m.heading("Task", width)}, m.renderTaskDetails(*item.Task, width)...)
		}
		return append([]string{m.heading("Event", width)}, m.renderEventDetails(item.Event.Event, m.calendar[item.Event.Index], width)...)
	}
	if m.mode == modeList {
		return []string{m.styles.muted.Render("Nothing selected")}
	}
	rows := []string{m.heading(formatDay(m.today, m.day), width)}
	items := m.dayItems()
	if len(items) == 0 {
		return append(rows, m.styles.muted.Render("Nothing on this day"))
	}
	// The labels of only one kind line up well.
	var events, tasks []planner.DayItem
	for _, item := range items {
		if item.Task != nil {
			tasks = append(tasks, item)
		} else {
			events = append(events, item)
		}
	}
	return append(rows, append(m.renderDayItems(events, -1, width), m.renderDayItems(tasks, -1, width)...)...)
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

// renderEventDetails describes an event, which may be an occurrence of one that
// repeats.
func (m model) renderEventDetails(e, series calendartxt.Event, width int) []string {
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
	if series.Repeat != nil {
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
