package tui

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/todotxt"
)

// minSplitWidth is the narrowest that the terminal can be to show both panes.
const minSplitWidth = 80

type styles struct {
	pane, focusedPane lipgloss.Style
	title             lipgloss.Style // of a pane
	day               lipgloss.Style // above a day's events
	label             lipgloss.Style // to the left of an item
	muted             lipgloss.Style
	alert             lipgloss.Style // for errors and overdue tasks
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
	}
}

func (m model) View() tea.View {
	var v tea.View
	v.AltScreen = true
	v.WindowTitle = "planner"
	if m.width == 0 {
		return v // the size isn't known yet
	}
	var panes string
	if m.split() {
		panes = lipgloss.JoinHorizontal(lipgloss.Top, m.viewPane(paneTasks), m.viewPane(paneEvents))
	} else {
		panes = m.viewPane(m.focus)
	}
	v.SetContent(lipgloss.JoinVertical(lipgloss.Left, panes, m.viewStatus(), m.help.View(m.keys)))
	return v
}

func (m model) viewPane(p pane) string {
	style := m.styles.pane
	if p == m.focus {
		style = m.styles.focusedPane
	}
	title := fmt.Sprintf("Tasks (%d)", len(m.tasks))
	if p == paneEvents {
		title = fmt.Sprintf("Next %d days", eventDays)
	}
	title = ansi.Truncate(title, m.panes[p].Width(), "…")
	return style.Width(m.paneWidth(p)).Render(m.styles.title.Render(title) + "\n" + m.panes[p].View())
}

// viewStatus returns a line about syncing and errors.
func (m model) viewStatus() string {
	style := m.styles.muted
	var text string
	switch {
	case m.loadErr != nil:
		style, text = m.styles.alert, m.loadErr.Error()
	case m.syncing:
		text = "syncing…"
	case errors.Is(m.syncErr, planner.ErrNotLinked), errors.Is(m.syncErr, planner.ErrNotLoggedIn):
		text = m.syncErr.Error()
	case m.syncErr != nil:
		style, text = m.styles.alert, "couldn't sync: "+m.syncErr.Error()
	default:
		text = "synced at " + m.lastSync.Format("15:04")
	}
	if m.conflicts > 0 {
		text = fmt.Sprintf("changed here and elsewhere, kept both: %d · %s", m.conflicts, text)
	}
	return style.Render(ansi.Truncate(clean(text), m.width, "…"))
}

// split reports whether both panes are shown, and not just the focused one.
func (m model) split() bool { return m.width >= minSplitWidth }

func (m model) paneWidth(p pane) int {
	switch {
	case !m.split():
		return m.width
	case p == paneTasks:
		return m.width / 2
	}
	return m.width - m.width/2
}

// layout fits everything to the size of the terminal.
func (m *model) layout() {
	m.help.SetWidth(m.width)
	// Below the panes are the status and help, and above their content a title.
	height := m.height - lipgloss.Height(m.help.View(m.keys)) - 2 - m.styles.pane.GetVerticalFrameSize()
	for i := range m.panes {
		m.panes[i].SetWidth(max(0, m.paneWidth(pane(i))-m.styles.pane.GetHorizontalFrameSize()))
		m.panes[i].SetHeight(max(0, height))
	}
	m.renderPanes()
}

// renderPanes updates the content of the panes. It's only needed when that, their
// size or the styles change.
func (m *model) renderPanes() {
	m.panes[paneTasks].SetContent(m.renderTasks(m.panes[paneTasks].Width()))
	m.panes[paneEvents].SetContent(m.renderEvents(m.panes[paneEvents].Width()))
}

func (m model) renderTasks(width int) string {
	if len(m.tasks) == 0 {
		return m.styles.muted.Render("Nothing to do")
	}
	var rows []string
	for _, t := range m.tasks {
		label := " "
		if t.Priority != todotxt.NoPriority {
			label = string(rune(t.Priority))
		}
		var style lipgloss.Style
		if due, ok := planner.Due(t); ok && due.Before(m.today) {
			style = m.styles.alert
		}
		// The label has the priority, and the creation date is just noise.
		t.Priority, t.CreatedOn = todotxt.NoPriority, time.Time{}
		rows = append(rows, m.renderRow(label, planner.TaskText(t), style, width))
	}
	return strings.Join(rows, "\n")
}

func (m model) renderEvents(width int) string {
	if len(m.events) == 0 {
		return m.styles.muted.Render("No events")
	}
	labels := make([]string, len(m.events))
	labelWidth := 0
	for i, e := range m.events {
		labels[i] = eventTime(e.Event, m.eventDay(e.Event))
		labelWidth = max(labelWidth, ansi.StringWidth(labels[i]))
	}
	var rows []string
	var last time.Time
	for i, e := range m.events {
		if day := m.eventDay(e.Event); !day.Equal(last) {
			if i > 0 {
				rows = append(rows, "")
			}
			rows = append(rows, m.styles.day.Render(formatDay(m.today, day)))
			last = day
		}
		var style lipgloss.Style
		if e.Status == calendartxt.Cancelled {
			style = m.styles.muted
		}
		label := fmt.Sprintf("%-*s", labelWidth, labels[i])
		rows = append(rows, m.renderRow(label, planner.EventSummary(e.Event), style, width))
	}
	return strings.Join(rows, "\n")
}

// renderRow returns text wrapped to the right of a label.
func (m model) renderRow(label, text string, style lipgloss.Style, width int) string {
	label = m.styles.label.PaddingRight(2).Render(label)
	style = style.Width(max(1, width-lipgloss.Width(label)))
	return lipgloss.JoinHorizontal(lipgloss.Top, label, style.Render(clean(text)))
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

// eventTime formats the part of an event that's on a day or later.
func eventTime(e calendartxt.Event, day time.Time) string {
	if e.AllDay {
		if !e.End.IsZero() && planner.DaysBetween(day, e.End) > 0 {
			return "to " + e.End.Format("Mon Jan 2")
		}
		return "all day"
	}
	if planner.DaysBetween(startDate(e), day) > 0 {
		end := e.End.Local()
		if planner.DaysBetween(day, end) > 0 {
			return "to " + end.Format("Mon Jan 2")
		}
		return "to " + end.Format("15:04")
	}
	_, clock := planner.FormatWhen(e)
	return clock
}

func formatDay(today, day time.Time) string {
	text := day.Format("Mon Jan 2")
	switch planner.DaysBetween(today, day) {
	case 0:
		return "Today, " + text
	case 1:
		return "Tomorrow, " + text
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
