package tui

import (
	"errors"
	"fmt"
	"image/color"
	"strings"
	"time"
	"unicode"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/todotxt"
)

type styles struct {
	pane, focusedPane lipgloss.Style
	title             lipgloss.Style // of a pane, which is the tab of its view
	day               lipgloss.Style // above a day's events
	label             lipgloss.Style // to the left of an item
	muted             lipgloss.Style
	alert             lipgloss.Style // for errors and overdue tasks
	today             lipgloss.Style // the number of today in the calendar
	selectedDay       lipgloss.Style // the number of the selected day
	form              *huh.Styles
}

func newStyles(isDark bool) styles {
	lightDark := lipgloss.LightDark(isDark)
	accent := lightDark(lipgloss.Color("#5A3FC0"), lipgloss.Color("#A99BFF"))
	muted := lightDark(lipgloss.Color("#6B6B6B"), lipgloss.Color("#8E8E8E"))
	alert := lightDark(lipgloss.Color("#B3261E"), lipgloss.Color("#FF8A80"))

	pane := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(muted).Padding(0, 1)
	return styles{
		pane:        pane,
		focusedPane: pane.BorderForeground(accent),
		title:       lipgloss.NewStyle().Bold(true),
		day:         lipgloss.NewStyle().Bold(true).Foreground(accent),
		label:       lipgloss.NewStyle().Foreground(accent),
		muted:       lipgloss.NewStyle().Foreground(muted),
		alert:       lipgloss.NewStyle().Foreground(alert),
		today:       lipgloss.NewStyle().Bold(true).Reverse(true),
		selectedDay: lipgloss.NewStyle().Bold(true).Foreground(lightDark(lipgloss.Color("#FFFFFF"), lipgloss.Color("#000000"))).Background(accent),
		form:        newFormStyles(accent, muted),
	}
}

func newFormStyles(accent, muted color.Color) *huh.Styles {
	s := huh.ThemeBase(true) // which is the same for a light background
	for _, f := range []*huh.FieldStyles{&s.Focused, &s.Blurred} {
		f.Base = f.Base.BorderForeground(accent)
		f.Title = f.Title.Foreground(accent)
		f.SelectSelector = f.SelectSelector.Foreground(accent).SetString("› ")
		f.TextInput.Placeholder = f.TextInput.Placeholder.Foreground(muted)
		f.TextInput.Prompt = f.TextInput.Prompt.Foreground(muted)
	}
	s.Focused.Title = s.Focused.Title.Bold(true)
	s.Focused.SelectedOption = s.Focused.SelectedOption.Bold(true)
	s.Group.Description = s.Group.Description.Foreground(muted)
	return s
}

func (m model) View() tea.View {
	var v tea.View
	v.AltScreen = true
	v.WindowTitle = "planner"
	if m.width == 0 {
		return v // the size isn't known yet
	}
	if m.asksToCreate() {
		v.SetContent(lipgloss.JoinVertical(lipgloss.Left, m.viewCreate(), "", m.viewHelp()))
		return v
	}
	v.SetContent(lipgloss.JoinVertical(lipgloss.Left, m.viewPane(m.focus), m.viewStatus(), m.viewHelp()))
	return v
}

// viewHelp returns the keys that work now.
func (m model) viewHelp() string {
	switch {
	case m.form != nil:
		return m.help.View(m.formKeys)
	case m.asksToCreate():
		return m.help.View(m.createKeys)
	}
	return m.help.View(m.keys)
}

// viewCreate asks to create the missing files, in place of the panes.
func (m model) viewCreate() string {
	body := m.panes[paneTasks]
	width := max(0, m.width-m.styles.pane.GetHorizontalFrameSize())
	body.SetWidth(width)
	wrap := lipgloss.NewStyle().Width(max(1, width))
	them := "it"
	if len(m.missing) > 1 {
		them = "them"
	}
	rows := []string{
		"",
		wrap.Render(clean(fmt.Sprintf("There's no %s in %s.", strings.Join(m.missing, " or "), m.dir))),
		"",
		wrap.Render(fmt.Sprintf("Create %s to keep your tasks and events here?", them)),
	}
	if m.createErr != nil {
		rows = append(rows, "", wrap.Inherit(m.styles.alert).Render(clean(m.createErr.Error())))
	}
	body.SetContent(strings.Join(rows, "\n"))
	body.SetYOffset(0)
	title := ansi.Truncate("Welcome to planner", width, "…")
	return m.styles.focusedPane.Width(m.width).Render(m.styles.title.Render(title) + "\n" + body.View())
}

// viewPane returns the focused pane, with the tabs to switch to the others above
// it, as on the website.
func (m model) viewPane(p pane) string {
	body := m.panes[p]
	var title string
	if m.form != nil && p == m.form.pane {
		title = m.styles.title.Render(ansi.Truncate(m.form.item.title(), body.Width(), "…"))
		body.SetContent(m.form.view())
		body.SetYOffset(0)
	} else {
		title = m.viewTabs(body.Width())
	}
	return m.styles.focusedPane.Width(m.width).Render(title + "\n" + body.View())
}

// viewTabs returns the names of the panes, and a summary of the focused one to
// the right of them.
func (m model) viewTabs(width int) string {
	names := [paneCount]string{"Calendar", "Tasks", "Events"}
	tabs := make([]string, paneCount)
	for i, name := range names {
		style := m.styles.muted
		if pane(i) == m.focus {
			style = m.styles.title.Underline(true)
		}
		tabs[i] = style.Render(name)
	}
	left := strings.Join(tabs, "  ")
	right := m.styles.muted.Render(clean(m.summary()))
	gap := width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 2 {
		return ansi.Truncate(left, width, "…")
	}
	return left + strings.Repeat(" ", gap) + right
}

// summary describes what the focused pane shows.
func (m model) summary() string {
	switch m.focus {
	case paneCalendar:
		return m.day.Format("January 2006")
	case paneEvents:
		return fmt.Sprintf("Next %d days", eventDays)
	}
	late := 0
	for _, t := range m.tasks {
		if due, ok := planner.Due(t); ok && due.Before(m.today) {
			late++
		}
	}
	text := fmt.Sprintf("%d open", len(m.tasks))
	if late > 0 {
		text += fmt.Sprintf(" · %d overdue", late)
	}
	return text
}

// viewStatus returns a line about syncing and errors.
func (m model) viewStatus() string {
	style := m.styles.muted
	var text string
	switch {
	case m.loadErr != nil:
		style, text = m.styles.alert, m.loadErr.Error()
	case m.doneErr != nil:
		style, text = m.styles.alert, "couldn't mark the task: "+m.doneErr.Error()
	case m.notice != "":
		text = m.notice
	case m.today.IsZero():
		text = "loading…"
	case !m.files.linked:
		text = planner.ErrNotLinked.Error()
	case m.syncing, errors.Is(m.syncErr, planner.ErrFileChanged): // which is retried soon
		text = "syncing…"
	case errors.Is(m.syncErr, planner.ErrNotLoggedIn):
		text = m.syncErr.Error()
	case m.syncErr != nil:
		style, text = m.styles.alert, "couldn't sync: "+m.syncErr.Error()
	case !m.lastSync.IsZero():
		text = "synced at " + m.lastSync.Format("15:04")
	}
	if m.conflicts > 0 {
		text = fmt.Sprintf("changed here and elsewhere, kept both: %d · %s", m.conflicts, text)
	}
	return style.Render(ansi.Truncate(clean(text), m.width, "…"))
}

// layout enables the keys that can be used, and fits everything to the size of the
// terminal. It's needed when either could change.
func (m *model) layout() {
	noun, count := "task", len(m.tasks)
	switch m.focus {
	case paneEvents:
		noun, count = "event", len(m.events)
	case paneCalendar:
		noun, count = "event", 0 // as items in the calendar can't be selected
	}
	m.keys.Add.SetHelp("a", "add "+noun)
	m.keys.Edit.SetHelp("e", "edit "+noun)
	m.keys.Edit.SetEnabled(count > 0)
	calendar := m.focus == paneCalendar
	for _, k := range []*key.Binding{&m.keys.Left, &m.keys.Right, &m.keys.Today} {
		k.SetEnabled(calendar)
	}
	m.keys.HalfPageUp.SetEnabled(!calendar)
	m.keys.HalfPageDown.SetEnabled(!calendar)
	if calendar {
		m.keys.Left.SetHelp("←/h", "previous day")
		m.keys.Right.SetHelp("→/l", "next day")
		m.keys.Up.SetHelp("↑/k", "previous week")
		m.keys.Down.SetHelp("↓/j", "next week")
		m.keys.PageUp.SetHelp("b/pgup", "previous month")
		m.keys.PageDown.SetHelp("f/pgdn", "next month")
	} else {
		m.keys.Up.SetHelp("↑/k", "up")
		m.keys.Down.SetHelp("↓/j", "down")
		m.keys.PageUp.SetHelp("b/pgup", "page up")
		m.keys.PageDown.SetHelp("f/pgdn", "page down")
	}
	m.keys.Done.SetEnabled(m.focus == paneTasks && count > 0)
	m.keys.Undo.SetEnabled(len(m.done) > 0)
	m.keys.Sync.SetEnabled(m.canSync())
	m.help.SetWidth(m.width)
	// Below the panes are the status and help, and above their content a title.
	height := m.height - lipgloss.Height(m.viewHelp()) - 2 - m.styles.pane.GetVerticalFrameSize()
	for i := range m.panes {
		m.panes[i].SetWidth(max(0, m.width-m.styles.pane.GetHorizontalFrameSize()))
		m.panes[i].SetHeight(max(0, height))
	}
	if m.form != nil {
		body := m.panes[m.form.pane]
		m.form.resize(body.Width(), body.Height(), m.styles)
	}
	m.renderPanes()
}

// renderPanes updates the content of the panes. It's only needed when that, their
// size, the selection or the styles change.
func (m *model) renderPanes() {
	if m.today.IsZero() {
		return // nothing is loaded yet
	}
	calendar := &m.panes[paneCalendar]
	calendar.SetContent(m.renderCalendar(calendar.Width(), calendar.Height()))
	m.panes[paneTasks].SetContent(m.renderTasks(m.panes[paneTasks].Width()))
	m.panes[paneEvents].SetContent(m.renderEvents(m.panes[paneEvents].Width()))

	if m.lines[paneCalendar] == nil {
		calendar.SetYOffset(0) // it fits
	}
	for i := range m.panes { // scroll to the selected item, or day
		p, lines, selected := &m.panes[i], m.lines[i], m.selected[i]
		if selected+1 < len(lines) {
			p.SetYOffset(min(lines[selected], max(p.YOffset(), lines[selected+1]-p.Height())))
		}
	}
}

// marker returns what's to the left of an item, to show whether it's selected.
func (m model) marker(p pane, i int) string {
	if p == m.focus && i == m.selected[p] {
		return "› "
	}
	return "  "
}

// renderTasks groups the tasks by priority, as the website does. It also sets
// the lines that they're on, like renderEvents.
func (m *model) renderTasks(width int) string {
	lines := []int{0}
	defer func() { m.lines[paneTasks] = lines }()
	if len(m.tasks) == 0 {
		return m.styles.muted.Render("Nothing to do")
	}
	counts := make(map[todotxt.Priority]int)
	for _, t := range m.tasks {
		counts[t.Priority]++
	}
	var rows []string
	for i, t := range m.tasks {
		end := lines[i]
		if i == 0 || t.Priority != m.tasks[i-1].Priority {
			if i > 0 {
				rows = append(rows, "")
				end++
			}
			title := "No priority"
			if t.Priority != todotxt.NoPriority {
				title = "Priority " + string(rune(t.Priority))
			}
			rows = append(rows, m.styles.day.Render(fmt.Sprintf("%s · %d", title, counts[t.Priority])))
			end++
		}
		var when string
		if due, ok := planner.Due(t); ok {
			label, late := planner.DueLabel(due, m.today)
			style := m.styles.muted
			if late {
				style = m.styles.alert
			}
			when = style.Render(label)
		}
		title, details := planner.TaskTitle(t)
		row := m.renderRow(m.marker(paneTasks, i), "", m.itemText(title, details, false), when, lipgloss.Style{}, width)
		rows = append(rows, row)
		lines = append(lines, end+lipgloss.Height(row))
	}
	return strings.Join(rows, "\n")
}

func (m *model) renderEvents(width int) string {
	lines := []int{0}
	defer func() { m.lines[paneEvents] = lines }()
	if len(m.events) == 0 {
		return m.styles.muted.Render("No events")
	}
	// The labels line up with those of the same day.
	labels := make([]string, len(m.events))
	widths := make(map[time.Time]int)
	for i, e := range m.events {
		labels[i] = m.eventLabel(e.Event)
		day := m.eventDay(e.Event)
		widths[day] = max(widths[day], ansi.StringWidth(labels[i]))
	}
	var rows []string
	var last time.Time
	for i, e := range m.events {
		end := lines[i]
		if day := m.eventDay(e.Event); !day.Equal(last) {
			if i > 0 {
				rows = append(rows, "")
				end++
			}
			rows = append(rows, m.styles.day.Render(formatDay(m.today, day)))
			end++
			last = day
		}
		var style lipgloss.Style
		if e.Status == calendartxt.Cancelled {
			style = m.styles.muted
		}
		label := fmt.Sprintf("%-*s", widths[last], labels[i])
		title, details := planner.EventTitle(e.Event)
		row := m.renderRow(m.marker(paneEvents, i), label, m.itemText(title, details, e.Status == calendartxt.Cancelled), "", style, width)
		rows = append(rows, row)
		lines = append(lines, end+lipgloss.Height(row))
	}
	return strings.Join(rows, "\n")
}

// renderRow returns text wrapped to the right of a marker and label, and to the
// left of what's on the right. The text and what's on the right are already
// styled and cleaned.
func (m model) renderRow(marker, label, text, right string, style lipgloss.Style, width int) string {
	style = style.Bold(strings.TrimSpace(marker) != "")
	padding := 0
	if label != "" {
		padding = 2
	}
	label = m.styles.label.PaddingRight(padding).Render(marker + label)
	if right != "" {
		right = lipgloss.NewStyle().PaddingLeft(2).Render(right)
	}
	textWidth := width - lipgloss.Width(label) - lipgloss.Width(right)
	if textWidth < 10 {
		right, textWidth = "", width-lipgloss.Width(label) // there's no room for it
	}
	style = style.Width(max(1, textWidth))
	return lipgloss.JoinHorizontal(lipgloss.Top, label, style.Render(text), right)
}

// eventDay returns the date to show an event on, which is today if it began
// earlier.
func (m model) eventDay(e calendartxt.Event) time.Time {
	return m.today.AddDate(0, 0, max(0, planner.DaysBetween(m.today, startDate(e))))
}

// startDate returns a time on the date that an event starts, in local time.
func startDate(e calendartxt.Event) time.Time {
	if e.AllDay {
		return e.Start // it's the same date everywhere
	}
	return e.Start.Local()
}

// eventLabel says when an event is, on the day it's listed under.
func (m model) eventLabel(e calendartxt.Event) string {
	start, end := e.Start, e.End
	if !e.AllDay {
		start = start.Local()
		if !end.IsZero() {
			end = end.Local()
		}
	}
	return planner.EventLabel(start, end, e.AllDay, m.today, m.today)
}

// itemText returns the title of an item, struck through if it's cancelled, and
// its details after it in a quieter style. Both are cleaned.
func (m model) itemText(title, details string, struck bool) string {
	text := clean(title)
	if struck {
		text = lipgloss.NewStyle().Strikethrough(true).Render(text)
	}
	if details != "" {
		text += " " + m.styles.muted.Render(clean(details))
	}
	return text
}

func formatDay(today, day time.Time) string {
	text := day.Format("Mon, Jan 2")
	switch planner.DaysBetween(today, day) {
	case 0:
		return "Today · " + text
	case 1:
		return "Tomorrow · " + text
	}
	return text
}

// clean replaces control characters, such as those of an escape sequence, as items
// may come from someone else.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}
