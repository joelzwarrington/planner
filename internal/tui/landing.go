package tui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"joelw.dev/planner/internal/planner"
)

// viewLanding welcomes the user and asks to create the missing files, in place of
// everything else. What matters least is left out if it doesn't fit.
func (m model) viewLanding(width, height int) string {
	if width < 1 || height < 1 {
		return ""
	}
	wrap := lipgloss.NewStyle().Width(min(width, 60)).Align(lipgloss.Center)
	heading := lipgloss.JoinVertical(lipgloss.Center,
		m.styles.day.Render("planner"),
		wrap.Inherit(m.styles.muted).Render("Your tasks and events, in plain text"),
	)

	where := "Create it in "
	if len(m.missing) > 1 {
		where = "Create them in "
	}
	dir, room := clean(m.dir), max(1, min(width, 60)-len(where))
	if extra := ansi.StringWidth(dir) - room; extra > 0 {
		dir = ansi.TruncateLeft(dir, extra+1, "…") // its end says the most
	}
	ask := wrap.Render(where + lipgloss.NewStyle().Bold(true).Render(dir))
	if m.files.linked {
		ask += "\n" + wrap.Inherit(m.styles.muted).Render("The next sync fills them from your space")
	}
	if m.createErr != nil {
		ask += "\n\n" + wrap.Inherit(m.styles.alert).Render(clean(m.createErr.Error()))
	}

	var actions []string
	for _, k := range []key.Binding{m.createKeys.Create, m.createKeys.Examples} {
		if k.Enabled() {
			h := k.Help()
			actions = append(actions, m.styles.key.Render(h.Key)+" "+h.Desc)
		}
	}
	buttons := strings.Join(actions, "   ")
	if lipgloss.Width(buttons) > width {
		buttons = strings.Join(actions, "\n")
	}

	full := []string{m.renderMonthDots(), heading, m.renderFiles(), ask, buttons}
	var block string
	for _, parts := range [][]string{full, full[1:], full[2:], full[3:]} {
		block = lipgloss.JoinVertical(lipgloss.Center, separate(parts)...)
		if lipgloss.Height(block) <= height {
			break
		}
	}
	return lipgloss.NewStyle().MaxWidth(width).MaxHeight(height).
		Render(lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, block))
}

// separate puts an empty line between parts, and makes the lines of each equally
// wide so that they stay lined up when centered.
func separate(parts []string) []string {
	var rows []string
	for i, part := range parts {
		if i > 0 {
			rows = append(rows, "")
		}
		rows = append(rows, lipgloss.NewStyle().Width(lipgloss.Width(part)).Render(part))
	}
	return rows
}

// renderFiles lists the files as tasks, of which those that exist are done.
func (m model) renderFiles() string {
	var rows []string
	for _, f := range []struct{ name, about string }{
		{planner.TasksFile, "a task on each line"},
		{planner.EventsFile, "an event on each line"},
	} {
		box, about := "☐", f.about
		if !slices.Contains(m.missing, f.name) {
			box, about = "☑", "already here"
		}
		rows = append(rows, m.styles.label.Render(box)+fmt.Sprintf(" %-*s  ", len(planner.EventsFile), f.name)+m.styles.muted.Render(about))
	}
	return strings.Join(rows, "\n")
}

// renderMonthDots draws the current month as a calendar with a dot for each day,
// where today stands out and the days before it are quieter.
func (m model) renderMonthDots() string {
	start, n := planner.MonthWeeks(m.today, time.Monday)
	var rows []string
	for week := range n / 7 {
		dots := make([]string, 7)
		for i := range dots {
			date := start.AddDate(0, 0, week*7+i)
			dots[i] = m.monthDot(date)
		}
		rows = append(rows, strings.Join(dots, "   "))
	}
	return strings.Join(rows, "\n")
}

func (m model) monthDot(date time.Time) string {
	days := planner.DaysBetween(m.today, date)
	switch {
	case date.Month() != m.today.Month():
		return " "
	case days == 0:
		return lipgloss.NewStyle().Bold(true).Render("◆")
	case days < 0:
		return m.styles.muted.Render("•")
	}
	return m.styles.label.Render("•")
}
