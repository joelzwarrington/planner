package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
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
	alert             lipgloss.Style                      // for errors and overdue tasks
	today             lipgloss.Style                      // the number of today in the calendar
	selectedDay       lipgloss.Style                      // the number of the selected day
	line              map[planner.LineKind]lipgloss.Style // the parts of an item's line

	// These are of the status bar.
	bar, successBar, failedBar lipgloss.Style
	brand, barHelp             lipgloss.Style // at its start and end
	help                       help.Styles
}

func newStyles(isDark bool) styles {
	lightDark := lipgloss.LightDark(isDark)
	accent := lightDark(lipgloss.Color("#5A3FC0"), lipgloss.Color("#A99BFF"))
	muted := lightDark(lipgloss.Color("#6B6B6B"), lipgloss.Color("#8E8E8E"))
	alert := lightDark(lipgloss.Color("#B3261E"), lipgloss.Color("#FF8A80"))

	border := lightDark(lipgloss.Color("#000000"), lipgloss.Color("#FFFFFF"))
	text := lightDark(lipgloss.Color("#1F1F1F"), lipgloss.Color("#EEEEEE"))
	onAccent := lightDark(lipgloss.Color("#FFFFFF"), lipgloss.Color("#000000"))

	bar := lipgloss.NewStyle().Foreground(text).Background(lightDark(lipgloss.Color("#E6E6E6"), lipgloss.Color("#303030")))
	keys := help.DefaultStyles(isDark)

	pane := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(muted).Padding(0, 1)
	return styles{
		pane:        pane,
		focusedPane: pane.BorderForeground(border),
		title:       lipgloss.NewStyle().Bold(true),
		day:         lipgloss.NewStyle().Bold(true).Foreground(accent),
		label:       lipgloss.NewStyle().Foreground(accent),
		muted:       lipgloss.NewStyle().Foreground(muted),
		alert:       lipgloss.NewStyle().Foreground(alert),
		today:       lipgloss.NewStyle().Bold(true).Reverse(true),
		selectedDay: lipgloss.NewStyle().Bold(true).Foreground(onAccent).Background(accent),
		line: map[planner.LineKind]lipgloss.Style{
			planner.LineDone:      lipgloss.NewStyle().Foreground(muted),
			planner.LinePriority:  lipgloss.NewStyle().Bold(true).Foreground(lightDark(lipgloss.Color("#8F5200"), lipgloss.Color("#FFB86B"))),
			planner.LineDate:      lipgloss.NewStyle().Foreground(lightDark(lipgloss.Color("#00618A"), lipgloss.Color("#7CC7FF"))),
			planner.LineProject:   lipgloss.NewStyle().Foreground(lightDark(lipgloss.Color("#1B6E3C"), lipgloss.Color("#7ED99B"))),
			planner.LineContext:   lipgloss.NewStyle().Foreground(lightDark(lipgloss.Color("#A0307A"), lipgloss.Color("#FF9BD2"))),
			planner.LineAttribute: lipgloss.NewStyle().Foreground(accent),
			planner.LineTag:       lipgloss.NewStyle().Foreground(muted),
		},
		bar:        bar,
		successBar: lipgloss.NewStyle().Foreground(lipgloss.Color("#FFFFFF")).Background(lipgloss.Color("#1B6E3C")),
		failedBar:  lipgloss.NewStyle().Foreground(onAccent).Background(alert),
		brand:      lipgloss.NewStyle().Bold(true).Foreground(onAccent).Background(accent).Padding(0, 1),
		barHelp:    bar.Background(lightDark(lipgloss.Color("#D0D0D0"), lipgloss.Color("#4A4A4A"))).Padding(0, 1),
		help:       keys,
	}
}

func (m model) View() tea.View {
	var v tea.View
	v.AltScreen = true
	v.WindowTitle = "planner"
	if m.width == 0 {
		return v // the size isn't known yet
	}
	left, right := m.sideWidths()
	helpView := m.viewHelp()
	height := m.height - statusHeight
	if helpView != "" {
		height -= lipgloss.Height(helpView)
	}

	main := m.viewPane(m.focus)
	if m.asksToCreate() {
		main = m.viewLanding(m.width, height)
	}
	layers := []*lipgloss.Layer{
		lipgloss.NewLayer(main).X(left),
		lipgloss.NewLayer(m.viewStatus()).Y(max(0, height)),
	}
	if helpView != "" {
		layers = append(layers, lipgloss.NewLayer(helpView).Y(max(0, height)+statusHeight))
	}
	frame := m.styles.pane.GetHorizontalFrameSize()
	if left > 0 {
		layers = append(layers, lipgloss.NewLayer(m.viewSidePane(m.renderNames(left-frame), left, height)))
	}
	if right > 0 {
		layers = append(layers, lipgloss.NewLayer(m.viewSidePane(m.renderDetails(right-frame), right, height)).X(m.width-right))
	}
	if m.palette != nil {
		layers = append(layers, m.modalLayer(m.palette.View(), 0, height))
	}
	if m.about != nil {
		layers = append(layers, m.modalLayer(m.viewAbout(), 0, height))
	}
	if m.form != nil {
		layers = append(layers, m.modalLayer(m.form.view(m.formKeys, m.help.ShowAll), formHeight, height))
	}
	// The canvas cuts off what doesn't fit in the terminal.
	v.SetContent(lipgloss.NewCanvas(m.width, m.height).Compose(lipgloss.NewCompositor(layers...)).Render())
	return v
}

// statusHeight is how many lines the status bar has.
const statusHeight = 1

// viewHelp returns all keys to show below the status bar, or nothing if the user
// didn't ask for them. When others work instead, the status bar has them.
func (m model) viewHelp() string {
	if !m.help.ShowAll || m.form != nil || m.connection != nil || m.deleting != nil || m.palette != nil || m.about != nil || m.asksToCreate() {
		return ""
	}
	m.help.Styles = m.styles.help
	return m.help.FullHelpView(m.keys.FullHelp())
}

// viewPane returns the focused pane, with the tabs to switch to the others above
// it, as on the website.
func (m model) viewPane(p pane) string {
	body := m.panes[p]
	var title string
	if m.connection != nil {
		body.SetContent(m.connection.view(body.Width(), body.Height(), m.styles))
		body.SetYOffset(0)
	} else {
		title = m.viewTabs(body.Width())
	}
	return m.styles.focusedPane.Width(body.Width() + m.styles.pane.GetHorizontalFrameSize()).Render(title + "\n" + body.View())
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
		if m.overdue(t) {
			late++
		}
	}
	text := fmt.Sprintf("%d open", m.openTasks())
	if late > 0 {
		text += fmt.Sprintf(" · %d overdue", late)
	}
	return text
}

// viewStatus returns the status bar, with the status and the main keys that work
// now.
func (m model) viewStatus() string {
	text, failed := m.status()
	bar := m.styles.bar
	switch {
	case m.deleting != nil: // which hides any message
	case failed:
		bar = m.styles.failedBar
	case m.message.text != "":
		bar = m.styles.successBar
	}
	// The help model leaves spaces without a background, so it isn't used here.
	renderKeys := func(keys []key.Binding, room int) string {
		var view string
		for _, k := range keys {
			if !k.Enabled() {
				continue
			}
			h := k.Help()
			item := bar.Bold(true).Render(h.Key) + bar.Render(" "+h.Desc)
			if view != "" {
				item = bar.Render(" • ") + item
			}
			if lipgloss.Width(view)+lipgloss.Width(item)+2 > room { // for the padding
				break
			}
			view += item
		}
		if view == "" {
			return ""
		}
		return bar.Render(" ") + view + bar.Render(" ")
	}
	renderText := func(room int) string {
		if room < 3 || text == "" {
			return ""
		}
		return bar.Padding(0, 1).Render(ansi.Truncate(clean(text), room-2, "…"))
	}

	brand := m.styles.brand.Render("planner")
	room := m.width - lipgloss.Width(brand)
	var status, keys, end string
	switch {
	case m.form != nil: // which has its own keys
		status = renderText(room)
	case m.asksToCreate(): // the keys matter more, as they aren't anywhere else
		keys = renderKeys(m.createKeys.ShortHelp(), room)
		status = renderText(room - lipgloss.Width(keys))
	case m.connection != nil:
		keys = renderKeys(m.connectKeys.ShortHelp(), room)
		status = renderText(room - lipgloss.Width(keys))
	case m.deleting != nil:
		keys = renderKeys(m.deleteKeys.ShortHelp(), room)
		status = renderText(room - lipgloss.Width(keys))
	case m.palette != nil:
		keys = renderKeys(m.palette.ShortHelp(), room)
		status = renderText(room - lipgloss.Width(keys))
	case m.about != nil:
		keys = renderKeys(m.aboutKeys.ShortHelp(), room)
		status = renderText(room - lipgloss.Width(keys))
	default:
		h := m.keys.Help.Help()
		end = m.styles.barHelp.Render(h.Key + " " + h.Desc)
		room -= lipgloss.Width(end)
		status = renderText(room)
		if !m.help.ShowAll {
			keys = renderKeys(m.keys.ShortHelp(), room-lipgloss.Width(status))
		}
	}
	gap := max(0, room-lipgloss.Width(status)-lipgloss.Width(keys))
	return ansi.Truncate(brand+status+bar.Render(strings.Repeat(" ", gap))+keys+end, m.width, "")
}

// status returns what the user has to confirm, or the message if there is one. Otherwise, it describes syncing or
// what went wrong. It also reports whether something did.
func (m model) status() (text string, failed bool) {
	if m.deleting != nil {
		return m.deleting.question(), false
	}
	if m.message.text != "" {
		return m.message.text, m.message.failed
	}
	switch {
	case m.loadErr != nil:
		failed, text = true, m.loadErr.Error()
	case m.notice != "":
		text = m.notice
	case m.today.IsZero():
		text = "loading…"
	case m.asksToCreate(), !m.files.linked: // nothing is synced yet
	case m.connection != nil: // which shows its own progress
	case m.syncing, errors.Is(m.syncErr, planner.ErrFileChanged): // which is retried soon
		text = "syncing…"
	case errors.Is(m.syncErr, planner.ErrNotLoggedIn): // the key to sync asks them to
	case m.syncErr != nil:
		failed, text = true, "couldn't sync: "+m.syncErr.Error()
	case m.help.ShowAll && !m.lastSync.IsZero(): // it's rarely of interest
		text = "synced at " + m.lastSync.Format("15:04")
	}
	if m.conflicts > 0 {
		text = fmt.Sprintf("changed here and elsewhere, kept both: %d", m.conflicts) + separated(text)
	}
	return text, failed
}

// separated returns text to put after other text, if there is any.
func separated(text string) string {
	if text == "" {
		return ""
	}
	return " · " + text
}

// layout enables the keys that can be used, and fits everything to the size of the
// terminal. It's needed when either could change.
func (m *model) layout() {
	count := len(m.tasks)
	switch m.focus {
	case paneEvents:
		count = len(m.events)
	case paneCalendar:
		count = 0 // as items in the calendar can't be selected
	}
	m.keys.Edit.SetEnabled(count > 0)
	m.keys.Delete.SetEnabled(count > 0)
	m.keys.Done.SetHelp("x", "done")
	if m.focus == paneTasks && count > 0 && m.tasks[m.selected[paneTasks]].Done {
		m.keys.Done.SetHelp("x", "reopen")
	}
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
	m.keys.Sync.SetEnabled(m.hasFiles())
	if c := m.connection; c != nil {
		m.connectKeys.Choose.SetEnabled(c.step == stepSpace)
		m.connectKeys.Confirm.SetEnabled(!c.waiting())
		m.connectKeys.Confirm.SetHelp("enter", "sync")
		if c.step == stepServer || c.step == stepConfirm && c.linked {
			m.connectKeys.Confirm.SetHelp("enter", "log in")
		}
		m.connectKeys.Cancel.SetHelp("esc", "cancel")
		if c.step == stepName {
			m.connectKeys.Cancel.SetHelp("esc", "back")
		}
	}
	m.help.SetWidth(m.width)
	// Below the panes are the status bar and help, and above their content a title.
	height := m.height - statusHeight - 1 - m.styles.pane.GetVerticalFrameSize()
	if view := m.viewHelp(); view != "" {
		height -= lipgloss.Height(view)
	}
	left, right := m.sideWidths()
	for i := range m.panes {
		m.panes[i].SetWidth(max(0, m.width-left-right-m.styles.pane.GetHorizontalFrameSize()))
		m.panes[i].SetHeight(max(0, height))
	}
	if m.form != nil {
		m.form.resize(m.width, m.height-statusHeight, m.styles)
	}
	if m.palette != nil {
		m.fitPalette()
	}
	if m.connection != nil {
		// The prompt and cursor also need room.
		width := max(1, m.panes[m.focus].Width()-3)
		m.connection.server.SetWidth(min(width, 40))
		m.connection.name.SetWidth(min(width, 40))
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

// overdue reports whether a task should have been completed before today.
func (m model) overdue(t todotxt.Task) bool {
	due, ok := planner.Due(t)
	return ok && !t.Done && due.Before(m.today)
}

// openTasks returns how many tasks aren't completed, which are the first ones.
func (m model) openTasks() int {
	if i := slices.IndexFunc(m.tasks, func(t todotxt.Task) bool { return t.Done }); i >= 0 {
		return i
	}
	return len(m.tasks)
}

func checkbox(t todotxt.Task) string {
	if t.Done {
		return "☑"
	}
	return "☐"
}

// taskGroup returns the title of the group that a task is in.
func taskGroup(t todotxt.Task) string {
	switch {
	case t.Done:
		return "Completed"
	case t.Priority != todotxt.NoPriority:
		return "Priority " + string(rune(t.Priority))
	}
	return "No priority"
}

// renderTasks groups the open tasks by priority, with the completed ones after
// them, as the website does. It also sets the lines that they're on, like
// renderEvents.
func (m *model) renderTasks(width int) string {
	lines := []int{0}
	defer func() { m.lines[paneTasks] = lines }()
	if len(m.tasks) == 0 {
		return m.styles.muted.Render("Nothing to do")
	}
	counts := make(map[string]int)
	for _, t := range m.tasks {
		counts[taskGroup(t)]++
	}
	var rows []string
	for i, t := range m.tasks {
		end := lines[i]
		if group := taskGroup(t); i == 0 || group != taskGroup(m.tasks[i-1]) {
			if i > 0 {
				rows = append(rows, "")
				end++
			}
			rows = append(rows, m.styles.day.Render(fmt.Sprintf("%s · %d", group, counts[group])))
			end++
		}
		var when string
		var style lipgloss.Style
		if t.Done {
			style = m.styles.muted.Strikethrough(true)
			if !t.CompletedOn.IsZero() {
				when = m.styles.muted.Render("Done " + planner.ShortDate(t.CompletedOn, m.today))
			}
		} else if due, ok := planner.Due(t); ok {
			label, late := planner.DueLabel(due, m.today)
			style := m.styles.muted
			if late {
				style = m.styles.alert
			}
			when = style.Render(label)
		}
		title, details := planner.TaskTitle(t)
		row := m.renderRow(m.marker(paneTasks, i), checkbox(t), title, details, when, style, width)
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
			style = m.styles.muted.Strikethrough(true)
		}
		label := fmt.Sprintf("%-*s", widths[last], labels[i])
		title, details := planner.EventTitle(e.Event)
		row := m.renderRow(m.marker(paneEvents, i), label, title, details, "", style, width)
		rows = append(rows, row)
		lines = append(lines, end+lipgloss.Height(row))
	}
	return strings.Join(rows, "\n")
}

// renderRow returns the title of an item in a style, and its details in a quieter
// one, wrapped to the right of a marker and label. What's on the right of them is
// already styled and cleaned, unlike the title and details.
func (m model) renderRow(marker, label, title, details, right string, style lipgloss.Style, width int) string {
	// The title needs all of its style at once, as it isn't kept by text that is
	// already styled.
	text := style.Bold(strings.TrimSpace(marker) != "").Render(clean(title))
	if details != "" {
		text += " " + m.styles.muted.Render(clean(details))
	}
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
	text = lipgloss.NewStyle().Width(max(1, textWidth)).Render(text)
	return lipgloss.JoinHorizontal(lipgloss.Top, label, text, right)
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
