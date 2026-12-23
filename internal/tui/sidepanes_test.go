package tui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

func TestSidePanes(t *testing.T) {
	msg := withEvents(t, loaded(
		"(A) 2026-12-01 Call Mom +Family @phone due:2026-12-19 id:abc effort:low",
		"Wrap gifts +Family due:2026-12-24",
	), "2026-12-21 10:30-11:00 Team sync +Launch loc:\"Room 1\" every:day\n")
	m := update(t, idle(t), msg, tea.WindowSizeMsg{Width: 160, Height: 30})
	check := func(name string, m model, want, not []string) {
		t.Helper()
		s := screen(m)
		for _, text := range want {
			if !strings.Contains(s, text) {
				t.Errorf("%s: %q isn't shown:\n%s", name, text, s)
			}
		}
		for _, text := range not {
			if strings.Contains(s, text) {
				t.Errorf("%s: %q is shown:\n%s", name, text, s)
			}
		}
		if w, h := lipgloss.Size(s); w > m.width || h != m.height {
			t.Errorf("%s: terminal is %dx%d, but the view is %dx%d", name, m.width, m.height, w, h)
		}
	}
	check("tasks", m,
		[]string{"Projects", "+Family            2", "@phone             1", "priority  A", "created   2026-12-01", "2026-12-19 2 days ago", "effort    low"},
		[]string{"+Launch", "id:", "abc"})
	check("next task", update(t, m, down), []string{"2026-12-24 in 3 days"}, []string{"priority  A"})
	check("form", update(t, m, press("n")), []string{"New task", "Projects", "ctrl+s save", "2 days ago", "2 open"}, nil)

	m = update(t, m, press("tab"))
	check("events", m,
		[]string{"+Launch            1", "starts    2026-12-21 10:30", "ends      2026-12-21 11:00", "repeats   every day", "location  Room 1"},
		[]string{"+Family"})
	m = update(t, m, press("tab"))
	check("calendar", m, []string{"+Launch", "+Family", "Today · Mon, Dec 21", "10:30–11:00  Team sync"}, nil)

	m = update(t, m, press("l"), press("l"), press("l"))
	check("day with a task", m, []string{"Events", "10:30–11:00  Team sync", "│   ☐  Wrap gifts"}, nil)
	m = update(t, m, press("t"))

	m = update(t, m, tea.WindowSizeMsg{Width: 120, Height: 30})
	check("only details", m, []string{"Today · Mon, Dec 21"}, []string{"Projects"})
	m = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
	check("neither", m, nil, []string{"Today · Mon, Dec 21", "Projects"})
	m = update(t, m, tea.WindowSizeMsg{Width: 160, Height: 6}, press("?"))
	check("short", m, nil, nil)
}

func TestStatusBar(t *testing.T) {
	last := func(m model) string {
		lines := strings.Split(screen(m), "\n")
		return lines[len(lines)-1]
	}
	m := update(t, idle(t), loaded("Task"), syncedMsg{})
	if got := last(m); !strings.HasPrefix(got, " planner ") || strings.Contains(got, "synced") || !strings.Contains(got, "n new • e edit • x done") || !strings.HasSuffix(strings.TrimSpace(got), "? help") {
		t.Errorf("got %q", got)
	}
	if s := screen(update(t, m, press("?"))); !strings.Contains(s, "synced at 12:00") {
		t.Errorf("the help doesn't have the last sync:\n%s", s)
	}
	for _, m := range []model{m, update(t, m, press("n"))} { // the background has no gaps
		canvas := lipgloss.NewCanvas(m.width, 1).Compose(lipgloss.NewLayer(m.viewStatus()))
		for x := range m.width {
			if cell := canvas.CellAt(x, 0); cell == nil || cell.Style.Bg == nil {
				t.Errorf("column %d of the status bar has no background", x)
			}
		}
	}
	// Errors get the room that the keys had.
	m.syncErr = errors.New(strings.Repeat("long ", 30))
	if got := last(m); !strings.Contains(got, "couldn't sync: long") || strings.Contains(got, "n new") || !strings.Contains(got, "? help") {
		t.Errorf("got %q", got)
	}
	if s := screen(update(t, m, press("?"))); !strings.Contains(s, "previous") {
		t.Errorf("the other keys aren't shown:\n%s", s)
	}
}

// All of a title has the same style, even if it's struck through and wrapped.
func TestRowStyle(t *testing.T) {
	m := idle(t)
	style := m.styles.muted.Strikethrough(true)
	const width = 20
	row := m.renderRow("› ", "☑", "Call the dentist to reschedule", "", "", style, width)
	canvas := lipgloss.NewCanvas(width, lipgloss.Height(row)).Compose(lipgloss.NewLayer(row))
	want := canvas.CellAt(5, 0).Style
	if lipgloss.Height(row) < 2 || want.Fg == nil || want.Attrs == 0 {
		t.Fatalf("got style %+v of:\n%s", want, row)
	}
	for y := range lipgloss.Height(row) {
		for x := 5; x < width; x++ {
			if cell := canvas.CellAt(x, y); strings.TrimSpace(cell.Content) != "" && !cell.Style.Equal(&want) {
				t.Errorf("%q at %d,%d has style %+v, want %+v", cell.Content, x, y, cell.Style, want)
			}
		}
	}
}
