package tui

import (
	"errors"
	"fmt"
	"image/color"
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
	"joelw.dev/planner/internal/api"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/internal/theme"
	"joelw.dev/planner/todotxt"
)

type styles struct {
	pane, focusedPane lipgloss.Style // boxes over the rest
	sidebar           lipgloss.Style
	title             lipgloss.Style
	day               lipgloss.Style // above a group of items, such as those of a day
	label             lipgloss.Style // to the left of an item
	muted             lipgloss.Style
	priority          lipgloss.Style // of an item in a list, like the names below
	project, context  lipgloss.Style
	alert             lipgloss.Style                      // for errors and overdue tasks
	today             lipgloss.Style                      // the number of today in the calendar
	selectedDay       lipgloss.Style                      // the number of the selected day
	line              map[planner.LineKind]lipgloss.Style // the parts of an item's line

	// These are of the help bar. What takes its place starts with a label.
	badge                      lipgloss.Style
	bar, successBar, failedBar lipgloss.Style
	barLabel                   lipgloss.Style
	key                        lipgloss.Style // that looks like a button
	button                     lipgloss.Style
	help                       help.Styles
}

func newStyles(t theme.Tokens) styles {
	foreground := func(c color.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }
	muted, primary := foreground(t.Muted), foreground(t.Primary)
	onPrimary := foreground(t.OnPrimary).Background(t.Primary).Bold(true)
	bar := foreground(t.Text).Background(t.Surface)
	pane := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(t.Border).Padding(0, 1)
	return styles{
		pane:        pane,
		focusedPane: pane.BorderForeground(t.BorderFocused),
		sidebar:     lipgloss.NewStyle().Border(lipgloss.NormalBorder(), false, false, false, true).BorderForeground(t.Border).Padding(0, 1),
		title:       lipgloss.NewStyle().Bold(true),
		day:         primary.Bold(true),
		label:       primary,
		muted:       muted,
		priority:    foreground(t.ListPriority),
		project:     foreground(t.ListProject),
		context:     foreground(t.ListContext),
		alert:       foreground(t.Destructive).Bold(true),
		today:       lipgloss.NewStyle().Bold(true).Underline(true),
		selectedDay: onPrimary,
		line:        t.LineStyles(),
		bar:         bar,
		successBar:  foreground(t.OnSuccess).Background(t.Success),
		failedBar:   foreground(t.OnDestructive).Background(t.Destructive),
		badge:       onPrimary.Padding(0, 1),
		barLabel:    bar.Background(t.SurfaceStrong).Bold(true).Padding(0, 1),
		button:      bar.Background(t.SurfaceStrong),
		key:         bar.Background(t.SurfaceStrong).Bold(true).Padding(0, 1),
		help: help.Styles{
			ShortKey:       primary,
			ShortDesc:      muted,
			ShortSeparator: muted,
			Ellipsis:       muted,
			FullKey:        primary,
			FullDesc:       muted,
			FullSeparator:  muted,
		},
	}
}

// areas are where everything goes in the terminal: the main view with the editor and
// help bar below it, and the sidebar to the right of them.
type areas struct {
	left, top     int // of the main view and editor
	width         int // of those
	height        int // of the main view
	lasting       int // the line above the editor that it starts on
	editor        int // the line that it starts on
	rows, summary int // of the editor, for the text and for the summary below it
	bar           int // the line that it starts on
	barWidth      int
	sidebar       int // its width, or 0 if it isn't shown
}

func (m model) areas() areas {
	a := areas{sidebar: m.sidebarWidth()}
	a.barWidth = m.width - a.sidebar
	a.bar = max(0, m.height-lipgloss.Height(m.viewBar(a.barWidth)))
	if m.width >= 40 {
		a.left = 1
	}
	a.width = max(1, a.barWidth-2*a.left)

	gap := 0 // above the editor
	if m.height >= shortHeight {
		a.top, gap = 1, 1
	}
	a.rows, a.summary = m.form.rows(m.height), 1 // which is empty with a sidebar
	if a.sidebar == 0 && m.height >= shortHeight {
		a.summary = max(1, lipgloss.Height(m.form.viewSummary(a.width, 3)))
	}
	a.editor = max(0, a.bar-a.summary-a.rows)
	a.lasting = a.editor
	if view := m.viewLasting(a.width); view != "" {
		a.lasting = max(0, a.editor-lipgloss.Height(view))
	}
	a.height = max(0, a.lasting-gap-a.top)
	return a
}

func (m model) View() tea.View {
	var v tea.View
	v.AltScreen = true
	v.WindowTitle = "planner"
	if m.width == 0 {
		return v // the size isn't known yet
	}
	a := m.areas()
	var layers []*lipgloss.Layer
	add := func(view string, x, y int) { layers = append(layers, lipgloss.NewLayer(view).X(x).Y(y)) }
	add(m.viewBar(a.barWidth), 0, a.bar)
	switch {
	case m.asksToCreate():
		add(m.viewLanding(m.width, a.bar), 0, 0)
	case m.connection != nil:
		add(m.viewConnection(a.bar), 0, 0)
	default:
		if a.height > 0 {
			add(m.viewMain(), a.left, a.top)
		}
		if a.lasting < a.editor {
			add(m.viewLasting(a.width), a.left, a.lasting)
		}
		add(m.form.view(a.width, a.rows), a.left, a.editor)
		if a.sidebar > 0 {
			add(m.viewSidebar(a.sidebar, m.height), a.barWidth, 0)
		} else {
			add(m.form.viewSummary(a.width, a.summary), a.left, a.editor+a.rows)
		}
		if p := m.form.picker; p != nil && a.editor > 0 {
			view := p.view(a.width, a.editor, m.styles)
			layers = append(layers, lipgloss.NewLayer(view).X(a.left).Y(max(0, a.editor-lipgloss.Height(view))).Z(1))
		}
	}
	if m.palette != nil {
		layers = append(layers, m.modalLayer(m.palette.View(), a.bar))
	}
	if m.about != nil {
		layers = append(layers, m.modalLayer(m.viewAbout(), a.bar))
	}
	if m.quitting != nil { // over the others, and in the middle
		view := lipgloss.NewStyle().MaxHeight(max(1, a.bar)).Render(m.viewQuit())
		x, y := (m.width-lipgloss.Width(view))/2, (a.bar-lipgloss.Height(view))/2
		layers = append(layers, lipgloss.NewLayer(view).X(max(0, x)).Y(max(0, y)).Z(2))
	}
	// The canvas cuts off what doesn't fit in the terminal.
	v.SetContent(lipgloss.NewCanvas(m.width, m.height).Compose(lipgloss.NewCompositor(layers...)).Render())
	return v
}

// viewMain returns the list or calendar. Above the latter is the month.
func (m model) viewMain() string {
	if m.today.IsZero() {
		return m.styles.muted.Render("Loading…")
	}
	if m.mode == modeCalendar {
		return m.styles.title.Render(m.day.Format("January 2006")) + "\n" + m.main.View()
	}
	return m.main.View()
}

// viewConnection returns the steps to set up syncing, in all of the space above the
// help bar.
func (m model) viewConnection(height int) string {
	box := m.styles.focusedPane
	width, height := m.width-box.GetHorizontalFrameSize(), height-box.GetVerticalFrameSize()
	return box.Width(m.width).Render(m.connection.view(width, height, m.styles))
}

// barHeight is how many lines the help bar has, unless it shows all keys.
const barHeight = 1

// currentKeys returns the keys that work now.
func (m model) currentKeys() help.KeyMap {
	switch {
	case m.quitting != nil:
		return m.quitKeys
	case m.asksToCreate():
		return m.createKeys
	case m.connection != nil:
		return m.connectKeys
	case m.palette != nil:
		return searchKeyMap{m.palette}
	case m.about != nil:
		return m.aboutKeys
	case m.focus == focusEditor:
		return m.shownFormKeys()
	}
	return m.keys
}

// shownFormKeys returns the keys of the editor for the help. Those that a picker takes
// are only left out here, as it doesn't always do so.
func (m model) shownFormKeys() formKeyMap {
	keys := m.formKeys
	picking := m.form.picker != nil
	keys.Choose.SetEnabled(picking && m.form.picker.dates == nil)
	keys.Pick.SetEnabled(picking)
	keys.Close.SetEnabled(picking)
	for _, k := range []*key.Binding{&keys.Switch, &keys.Mode, &keys.Save, &keys.Cancel, &keys.Add, &keys.Help} {
		k.SetEnabled(!picking)
	}
	if !m.form.isDraft() {
		keys.Cancel.SetHelp("esc", "back")
	}
	keys.Switch.SetHelp("tab", "focus "+m.mode.String())
	return keys
}

// viewBar returns the help bar, which has the mode and the keys that work now. A
// message or question takes its place.
func (m model) viewBar(width int) string {
	badge := strings.ToUpper(m.mode.String())
	if m.asksToCreate() || m.connection != nil {
		badge = "planner" // as there's no main view
	}
	badge = m.styles.badge.Render(badge) + "  "
	room := max(0, width-lipgloss.Width(badge))
	keys := m.currentKeys()

	first := shortHelp(keys.ShortHelp(), room, m.styles.help)

	var more string
	if m.showsAllKeys() {
		all := m.help
		all.Styles = m.styles.help
		all.SetWidth(room)
		lines := strings.Split(all.FullHelpView(keys.FullHelp()), "\n")
		// The rest needs some of the room too.
		lines = lines[:min(len(lines), max(1, m.height/3))]
		if len(lines) > 1 { // or else there's no room for any of the columns
			first = lines[0]
		}
		for _, line := range lines[1:] {
			more += "\n" + strings.Repeat(" ", lipgloss.Width(badge)) + line
		}
	}

	line := badge + first
	switch {
	case m.quitting != nil: // whose keys matter more
	case m.deleting != nil: // which hides any message
		line = m.viewBanner("DELETE", m.deleting.question(), m.styles.bar, m.deleteKeys.ShortHelp(), width)
	case m.message.text != "" && m.message.failed:
		line = m.viewBanner("ERROR", m.message.text, m.styles.failedBar, nil, width)
	case m.message.text != "":
		line = m.viewBanner("OKAY!", m.message.text, m.styles.successBar, nil, width)
	case m.notice != "":
		line = m.viewBanner("NOTE", m.notice, m.styles.bar, nil, width)
	}
	return ansi.Truncate(line, width, "") + more
}

// showsAllKeys reports whether the help bar has all keys, if the user asked for them.
func (m model) showsAllKeys() bool {
	return m.help.ShowAll && m.hasMoreKeys()
}

// hasMoreKeys reports whether there are keys that the help bar doesn't have on one
// line. Questions show all of theirs, and a picker needs the room more.
func (m model) hasMoreKeys() bool {
	if m.quitting != nil || m.deleting != nil {
		return false
	}
	inEditor := m.focus == focusEditor && m.palette == nil && m.about == nil && m.connection == nil && !m.asksToCreate()
	return !inEditor || m.form.picker == nil
}

// viewBanner returns text on a line in one color, with a label before it and maybe
// some keys after it.
func (m model) viewBanner(label, text string, style lipgloss.Style, keys []key.Binding, width int) string {
	label = m.styles.barLabel.Render(label)
	room := max(0, width-lipgloss.Width(label)-2) // for the spaces around the text
	var end string
	if len(keys) > 0 {
		bold := style.Bold(true)
		end = shortHelp(keys, room, help.Styles{ShortKey: bold, ShortDesc: style, ShortSeparator: style, Ellipsis: style})
		room = max(0, room-lipgloss.Width(end)-2)
		end = style.Render("  ") + end
	}
	line := label + style.Render(" "+ansi.Truncate(clean(text), room, "…")) + end
	return line + style.Render(strings.Repeat(" ", max(0, width-lipgloss.Width(line))))
}

// shortHelp returns as many keys as fit on a line, with an ellipsis if some don't. If
// the last one is for all of the help, it's always at the end.
func shortHelp(keys []key.Binding, width int, s help.Styles) string {
	var items []string
	var end string
	for _, k := range keys {
		if !k.Enabled() {
			continue
		}
		item := s.ShortKey.Render(k.Help().Key) + s.ShortDesc.Render(" "+k.Help().Desc)
		if k.Help() == helpKey.Help() {
			end = item
		} else {
			items = append(items, item)
		}
	}
	separator := s.ShortSeparator.Render(" • ")
	for n := len(items); n > 0; n-- {
		view := strings.Join(items[:n], separator)
		switch {
		case n < len(items) && end != "":
			view += s.Ellipsis.Render(" … ") + end
		case n < len(items):
			view += s.Ellipsis.Render(" …")
		case end != "":
			view += separator + end
		}
		if lipgloss.Width(view) <= width {
			return view
		}
	}
	if lipgloss.Width(end) <= width {
		return end
	}
	return ""
}

// lasting returns what the user should know for as long as it's the case, and reports
// whether something went wrong.
func (m model) lasting() (text string, failed bool) {
	switch {
	case m.asksToCreate(): // which has its own error
	case m.loadErr != nil:
		failed, text = true, errorText(m.loadErr)
	case m.connection != nil: // which shows its own progress
	case m.syncErr != nil && !errors.Is(m.syncErr, planner.ErrFileChanged) && !errors.Is(m.syncErr, planner.ErrNotLoggedIn):
		failed, text = true, "couldn't sync: "+syncErrorText(m.syncErr)
	}
	if m.conflicts > 0 {
		text = fmt.Sprintf("changed here and elsewhere, kept both: %d", m.conflicts) + separated(text)
	}
	return text, failed
}

// syncErrorText leaves out what was being sent if the server is unreachable, as
// that doesn't matter then.
func syncErrorText(err error) string {
	if unreachable, ok := errors.AsType[*api.UnreachableError](err); ok {
		return unreachable.Error()
	}
	return err.Error()
}

// viewLasting returns what the user should know in a line or two, or nothing.
func (m model) viewLasting(width int) string {
	text, failed := m.lasting()
	if text == "" {
		return ""
	}
	style := m.styles.muted
	if failed {
		style = m.styles.alert
	}
	height := 2
	if m.height < shortHeight {
		height = 1
	}
	return style.Render(wrapLines(clean(text), width, height))
}

// wrapLines wraps text to at most height lines, with an ellipsis if there's more.
func wrapLines(text string, width, height int) string {
	width = max(1, width)
	lines := strings.Split(ansi.Wrap(text, width, ""), "\n")
	if len(lines) > height {
		lines = lines[:height]
		lines[height-1] = ansi.Truncate(lines[height-1], width-1, "") + "…"
	}
	return strings.Join(lines, "\n")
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
	item, ok := m.selectedItem()
	m.keys.Edit.SetEnabled(ok)
	m.keys.Delete.SetEnabled(ok)
	m.keys.Copy.SetEnabled(ok)
	m.keys.Done.SetEnabled(ok && item.Task != nil)
	m.keys.Done.SetHelp("x", "done")
	if ok && isDone(item) {
		m.keys.Done.SetHelp("x", "reopen")
	}
	m.keys.Undo.SetEnabled(len(m.done) > 0)
	m.keys.Sync.SetEnabled(m.hasFiles())

	calendar := m.mode == modeCalendar
	for _, k := range []*key.Binding{&m.keys.Left, &m.keys.Right, &m.keys.Today} {
		k.SetEnabled(calendar)
	}
	hasItems := calendar && len(m.dayItems()) > 0
	m.keys.PreviousItem.SetEnabled(hasItems)
	m.keys.NextItem.SetEnabled(hasItems)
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
		// The prompt and cursor also need room.
		width := max(1, m.width-m.styles.pane.GetHorizontalFrameSize()-3)
		c.server.SetWidth(min(width, 40))
		c.name.SetWidth(min(width, 40))
	}

	m.form.resize(m.areas().width, m.height, m.styles)
	a := m.areas() // again, as its text may be wrapped differently now
	m.main.SetWidth(a.width)
	m.main.SetHeight(a.height)
	if calendar { // the month is above it
		m.main.SetHeight(max(0, a.height-1))
	}
	if m.palette != nil {
		m.fitPalette()
	}
	m.renderMain()
}

// renderMain updates the content of the main view. It's only needed when that, its
// size, the selection, the focus or the styles change.
func (m *model) renderMain() {
	if m.today.IsZero() {
		return // nothing is loaded yet
	}
	selected := 0
	if m.mode == modeCalendar {
		m.main.SetContent(m.renderCalendar(m.main.Width(), m.main.Height()))
		if m.lines == nil {
			m.main.SetYOffset(0) // it fits
		}
	} else {
		m.main.SetContent(m.renderList(m.main.Width()))
		selected = m.selected
	}
	if selected+1 < len(m.lines) { // scroll to the selected item, or day
		m.main.SetYOffset(min(m.lines[selected], max(m.main.YOffset(), m.lines[selected+1]-m.main.Height())))
	}
}

// marker returns what's to the left of an item, to show whether it's selected.
func marker(selected bool) string {
	if selected {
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

// groupTitle returns what's above a group of items.
func (m model) groupTitle(g planner.AgendaGroup) string {
	title := "Overdue"
	switch g.Kind {
	case planner.AgendaDay:
		return formatDay(m.today, g.Date)
	case planner.AgendaNoDate:
		title = "No date"
	case planner.AgendaCompleted:
		title = "Completed"
	}
	return fmt.Sprintf("%s · %d", title, len(g.Items))
}

// renderList returns the tasks and events in their groups. It also sets the lines
// that they're on. The selected one is only marked while keys are for the list.
func (m *model) renderList(width int) string {
	m.lines = []int{0}
	if len(m.items) == 0 {
		return m.styles.muted.Render("Nothing planned")
	}
	var rows []string
	end := 0 // of the rows
	add := func(row string) {
		rows = append(rows, row)
		end += lipgloss.Height(row)
	}
	i := 0
	for _, g := range m.agenda {
		if i > 0 {
			add("")
		}
		add(m.styles.day.Render(m.groupTitle(g)))
		labels, widest := make([]string, len(g.Items)), 0 // which line up in the group
		for n, item := range g.Items {
			if item.Task != nil {
				labels[n] = checkbox(*item.Task)
			} else {
				labels[n] = m.eventLabel(item.Event.Event)
			}
			widest = max(widest, ansi.StringWidth(labels[n]))
		}
		for n, item := range g.Items {
			add(m.renderItem(marker(i == m.selected && m.focus == focusMain), fit(labels[n], widest), item, g.Kind, width))
			m.lines = append(m.lines, end)
			i++
		}
	}
	return strings.Join(rows, "\n")
}

func (m model) renderItem(marker, label string, item planner.DayItem, group planner.AgendaKind, width int) string {
	var style lipgloss.Style
	if item.Event != nil {
		if item.Event.Status == calendartxt.Cancelled {
			style = m.styles.muted.Strikethrough(true)
		}
		title, details := planner.EventTitle(item.Event.Event)
		return m.renderRow(marker, label, "", title, details, "", style, width)
	}
	t := *item.Task
	title, details := planner.TaskTitle(t)
	var when string
	switch group {
	case planner.AgendaCompleted:
		style = m.styles.muted.Strikethrough(true)
		if !t.CompletedOn.IsZero() {
			when = m.styles.muted.Render("Done " + planner.ShortDate(t.CompletedOn, m.today))
		}
	case planner.AgendaOverdue:
		due, _ := planner.Due(t)
		label, _ := planner.DueLabel(due, m.today)
		when = m.styles.alert.Render(label)
	}
	var priority string
	if t.Priority != todotxt.NoPriority && !t.Done {
		priority = "(" + string(rune(t.Priority)) + ")"
	}
	return m.renderRow(marker, label, priority, title, details, when, style, width)
}

// renderRow returns the title of an item in a style, after its priority if it has
// one, and its details in quieter ones, wrapped to the right of a marker and label. What's on the right of them is
// already styled and cleaned, unlike the title and details.
func (m model) renderRow(marker, label, priority, title, details, right string, style lipgloss.Style, width int) string {
	// The title needs all of its style at once, as it isn't kept by text that is
	// already styled.
	bold := style.GetBold() || strings.TrimSpace(marker) != ""
	text := style.Bold(bold).Render(clean(title))
	if priority != "" {
		text = m.styles.priority.Bold(bold).Render(priority) + " " + text
	}
	if details != "" {
		text += " " + m.renderItemDetails(clean(details), style.GetStrikethrough())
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

// renderItemDetails returns the details of an item, with its projects and contexts in their
// own colors unless it's completed or cancelled.
func (m model) renderItemDetails(details string, over bool) string {
	if over {
		return m.styles.muted.Render(details)
	}
	words := strings.Split(details, " ")
	for i, word := range words {
		style := m.styles.muted
		switch {
		case strings.HasPrefix(word, planner.KeyProject):
			style = m.styles.project
		case strings.HasPrefix(word, planner.KeyContext):
			style = m.styles.context
		}
		words[i] = style.Render(word)
	}
	return strings.Join(words, " ")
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
	return planner.EventLabel(start, end, e.AllDay, m.today, m.today, planner.Clock24)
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
