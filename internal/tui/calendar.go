package tui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"joelw.dev/planner/calendartxt"
	"joelw.dev/planner/internal/planner"
)

// minDayWidth is the narrowest that a day can be in the calendar. Without room for
// that, the calendar is a list of the days that have something on them, as it is
// on the website.
const minDayWidth = 7

// renderCalendar returns the weeks of the selected day's month, with the events
// and due tasks on each day, to fill the pane. As that's where the selected day
// is, the lines are only set for the list, which scrolls.
func (m *model) renderCalendar(width, height int) string {
	m.lines[paneCalendar] = nil
	y, month, _ := m.day.Date()
	start, n := planner.MonthWeeks(time.Date(y, month, 1, 0, 0, 0, 0, time.Local))
	days := planner.Days(m.calendar, m.tasks, start, n)
	// There's a space between days, and the last ones get what's left over.
	dayWidth, extraWidth := (width-6)/7, (width-6)%7
	if dayWidth < minDayWidth {
		return m.renderMonthList(days, month, width)
	}
	widths := make([]int, 7)
	for i := range widths {
		widths[i] = dayWidth
		if i >= 7-extraWidth {
			widths[i]++
		}
	}

	weeks := n / 7
	// Each week has a line with the dates, and the rest for what's on them. The
	// first weeks get the lines that are left over.
	weekHeight, extra := max(1, (height-1)/weeks), max(0, (height-1)%weeks)
	weekdays := make([]string, 7)
	for i, d := range days[:7] {
		weekdays[i] = fit(m.styles.muted.Bold(true).Render(d.Date.Format("Mon")), widths[i])
	}
	rows := []string{strings.Join(weekdays, " ")}
	for week := range weeks {
		lines := weekHeight
		if week < extra {
			lines++
		}
		cells := make([][]string, 7)
		for i, d := range days[week*7 : week*7+7] {
			cells[i] = m.renderDay(d, month, widths[i], lines)
		}
		for line := range lines {
			parts := make([]string, 7)
			for i, cell := range cells {
				parts[i] = cell[line]
			}
			rows = append(rows, strings.Join(parts, " "))
		}
	}
	return strings.Join(rows, "\n")
}

// renderDay returns the lines of a day in the calendar, which has its date and
// as many of its items as fit. Each is as wide as width.
func (m model) renderDay(d planner.Day, month time.Month, width, height int) []string {
	outside := d.Date.Month() != month
	number := lipgloss.NewStyle().Bold(true)
	rule := m.styles.muted
	switch {
	case planner.DaysBetween(d.Date, m.day) == 0:
		number, rule = m.styles.selectedDay, m.styles.label
	case planner.DaysBetween(d.Date, m.today) == 0:
		number = m.styles.today
	case outside:
		number = m.styles.muted
	}

	shown := min(len(d.Items), height-1)
	head := number.Render(" " + strconv.Itoa(d.Date.Day()) + " ")
	var more string
	if hidden := len(d.Items) - shown; hidden > 0 {
		more = " +" + strconv.Itoa(hidden)
	}
	if fill := width - lipgloss.Width(head) - lipgloss.Width(more); fill > 0 {
		head += rule.Render(strings.Repeat("─", fill))
	}
	lines := []string{fit(head+m.styles.muted.Render(more), width)}

	for _, item := range d.Items[:shown] {
		lines = append(lines, fit(m.renderDayItem(item, outside, width), width))
	}
	for len(lines) < height {
		lines = append(lines, strings.Repeat(" ", width))
	}
	return lines
}

// renderDayItem returns an item of a day on one line, which may be too long.
func (m model) renderDayItem(item planner.DayItem, outside bool, width int) string {
	var style lipgloss.Style
	if outside {
		style = m.styles.muted
	}
	if t := item.Task; t != nil {
		title, _ := planner.TaskTitle(*t)
		switch {
		case t.Done:
			style = m.styles.muted
			return style.Render(checkbox(*t)+" ") + style.Strikethrough(true).Render(clean(title))
		case m.overdue(*t):
			style = m.styles.alert
		}
		return style.Render(checkbox(*t) + " " + clean(title))
	}
	o := item.Event
	if o.Status == calendartxt.Cancelled {
		style = m.styles.muted.Strikethrough(true)
	}
	title, _ := planner.EventTitle(o.Event)
	text := style.Render(clean(title))
	if item.Time == "" {
		return text
	}
	clock := item.Time
	if before, _, ok := strings.Cut(clock, "–"); ok && width < 20 {
		clock = before // there isn't room for when it ends
	}
	return m.styles.label.Render(clock) + " " + text
}

// renderMonthList returns the days of a month that have something on them, today
// and the selected day, for when the calendar doesn't fit. It sets the lines that
// the selected day is on.
func (m *model) renderMonthList(days []planner.Day, month time.Month, width int) string {
	var rows []string
	line := 0
	add := func(row string) {
		rows = append(rows, row)
		line += lipgloss.Height(row)
	}
	for _, d := range days {
		selected := planner.DaysBetween(d.Date, m.day) == 0
		if d.Date.Month() != month || len(d.Items) == 0 && !selected && planner.DaysBetween(d.Date, m.today) != 0 {
			continue
		}
		if len(rows) > 0 {
			add("")
		}
		begin := line
		heading := m.styles.day.Render(formatDay(m.today, d.Date))
		if selected {
			heading = m.styles.selectedDay.Render(" " + formatDay(m.today, d.Date) + " ")
		}
		add(heading)

		events, tasks := splitItems(d.Items)
		for _, row := range append(m.renderDayItems(events, width), m.renderDayItems(tasks, width)...) {
			add(row)
		}
		if len(d.Items) == 0 {
			add(m.styles.muted.Render("  Nothing on this day"))
		}
		if selected {
			m.lines[paneCalendar] = []int{begin, line}
		}
	}
	return strings.Join(rows, "\n")
}

// splitItems separates the events of a day from its tasks, as the labels of only one
// kind line up well.
func splitItems(items []planner.DayItem) (events, tasks []planner.DayItem) {
	for _, item := range items {
		if item.Task != nil {
			tasks = append(tasks, item)
		} else {
			events = append(events, item)
		}
	}
	return events, tasks
}

// renderDayItems returns a row for each of the items of a day, with their labels
// lined up.
func (m model) renderDayItems(items []planner.DayItem, width int) []string {
	var rows []string
	labels := make([]string, len(items))
	labelWidth := 0
	for i, item := range items {
		switch {
		case item.Task != nil:
			labels[i] = checkbox(*item.Task)
		case item.Time == "":
			labels[i] = "all day"
		default:
			labels[i] = item.Time
		}
		labelWidth = max(labelWidth, ansi.StringWidth(labels[i]))
	}
	for i, item := range items {
		var style lipgloss.Style
		var title, details string
		if t := item.Task; t != nil {
			title, details = planner.TaskTitle(*t)
			switch {
			case t.Done:
				style = m.styles.muted.Strikethrough(true)
			case m.overdue(*t):
				style = m.styles.alert
			}
		} else {
			title, details = planner.EventTitle(item.Event.Event)
			if item.Event.Status == calendartxt.Cancelled {
				style = m.styles.muted.Strikethrough(true)
			}
		}
		rows = append(rows, m.renderRow("  ", fmt.Sprintf("%-*s", labelWidth, labels[i]), title, details, "", style, width))
	}
	return rows
}

// fit truncates or pads styled text to a width.
func fit(s string, width int) string {
	s = ansi.Truncate(s, width, "…")
	return s + strings.Repeat(" ", max(0, width-ansi.StringWidth(s)))
}
