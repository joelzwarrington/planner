package tui

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

func TestSidebar(t *testing.T) {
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
	check("task", m,
		[]string{"│ ☑ planner                     dev", "2 tasks • 1 overdue", "│ 1 event", "⟳  Synced just now", "priority  A", "created   2026-12-01", "2026-12-19 2 days ago", "effort    low",
			"Projects ─", "+Family                         2", "+Launch                         1", "@phone                          1"},
		[]string{"id:", "abc"})
	check("event", update(t, m, down),
		[]string{"starts    2026-12-21 10:30", "ends      2026-12-21 11:00", "repeats   every day", "location  Room 1"}, []string{"priority  A"})

	form := update(t, m, press("n"))
	check("empty editor", form, []string{"New task ─", "Nothing written yet", "Example ─", "2 tasks"}, []string{"2 days ago"})
	check("task in editor", typeText(t, form, "(C) Call +Work "), []string{"priority  C", "projects  +Work"}, nil)
	check("event in editor", typeText(t, form, "2026-12-24 09:00 Party "), []string{"New event ─", "starts    2026-12-24 09:00"}, nil)
	check("invalid", typeText(t, form, "Call due:never "), []string{"invalid date"}, nil)

	m = update(t, m, press("shift+tab"))
	check("day", m, []string{"Today · Mon, Dec 21 ─", "10:30–11:00  Team sync"}, nil)
	check("day with a task", update(t, m, press("l"), press("l"), press("l")), []string{"│   10:30–11:00  Team sync", "│   ☐  Wrap gifts"}, nil)
	check("item of a day", update(t, m, press("shift+down")), []string{"location  Room 1"}, nil)

	// Errors are above the editor, with or without a sidebar.
	failed := update(t, m, loadedMsg{files: saved, today: today, tasksErr: errors.New("line 2 is invalid")})
	check("error", failed, []string{"\n line 2 is invalid", "tab focus editor"}, []string{"│ line 2 is invalid"})
	check("error without sidebar", update(t, failed, tea.WindowSizeMsg{Width: 100, Height: 30}),
		[]string{"\n line 2 is invalid", "CALENDAR   tab focus editor"}, nil)
	offline := &url.Error{Op: "Get", URL: "https://planner.example.com/api", Err: errors.New("no such host")}
	failed = update(t, m, ctrlS, syncedMsg{err: fmt.Errorf("listing: %w", offline)})
	check("sync error", failed, []string{"\n couldn't sync: no such host ", "⟳  Not syncing due to an error"}, []string{"example.com"})
	again := update(t, failed, ctrlS, syncedMsg{})
	again.nextSync = start.Add(time.Hour)
	check("synced again", update(t, again, after(2*time.Minute, saved)), []string{"Synced 2 minutes ago"}, []string{"no such host"})

	check("narrow", update(t, m, tea.WindowSizeMsg{Width: 115, Height: 30}), nil, []string{"Projects", "planner"})
	check("short", update(t, m, tea.WindowSizeMsg{Width: 160, Height: 6}, press("ctrl+g")), nil, nil)
}

func TestHelpBar(t *testing.T) {
	m := update(t, idle(t), loaded("Task"), syncedMsg{})
	last := func(m model) string {
		lines := strings.Split(screen(m), "\n")
		return strings.TrimRight(lines[len(lines)-1], " ")
	}
	if got, want := last(m), " LIST   tab focus editor • shift+tab mode • n new • e edit • x done • d delete … ctrl+g help"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := last(update(t, m, tea.WindowSizeMsg{Width: 40, Height: 20})); got != " LIST   tab focus editor … ctrl+g help" {
		t.Errorf("narrow: got %q", got)
	}
	if s := screen(update(t, m, press("ctrl+g"))); !strings.Contains(s, "page down") || strings.Contains(s, "•") {
		t.Errorf("the other keys aren't shown:\n%s", s)
	}

	// It's the same everywhere, and the keys to sync and quit are only in all of it.
	for name, m := range map[string]model{
		"list":     m,
		"calendar": update(t, m, press("shift+tab")),
		"editor":   update(t, m, press("tab")),
		"search":   update(t, m, press("/")),
		"about":    update(t, typeText(t, update(t, m, press(">")), "about"), enter),
		"create":   update(t, m, loadedMsg{today: today, missing: []string{"todo.txt"}}),
		"connect":  update(t, m, loadedMsg{today: today}, ctrlS),
	} {
		m = update(t, m, tea.WindowSizeMsg{Width: 200, Height: 30})
		if got := last(m); !strings.Contains(got, "• ctrl+g help") || strings.Contains(got, "ctrl+c") || strings.Contains(got, "ctrl+s") {
			t.Errorf("%s: got %q", name, got)
		}
		if s := screen(update(t, m, press("ctrl+g"))); !strings.Contains(strings.Join(strings.Fields(s), " "), "ctrl+c quit") {
			t.Errorf("%s: all of the help doesn't have the key to quit:\n%s", name, s)
		}
	}

	// Messages take all of it, so the background has no gaps.
	asking := update(t, m, press("d"))
	m.showMessage("Synced", false)
	for _, m := range []model{m, asking} {
		canvas := lipgloss.NewCanvas(m.width, 1).Compose(lipgloss.NewLayer(m.viewBar(m.width)))
		for x := range m.width {
			if cell := canvas.CellAt(x, 0); cell == nil || cell.Style.Bg == nil {
				t.Errorf("column %d of %q has no background", x, last(m))
			}
		}
	}
	if got := last(m); got != " OKAY!  Synced" {
		t.Errorf("got %q", got)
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

func TestShortVersion(t *testing.T) {
	for version, want := range map[string]string{
		"v1.2.0": "v1.2.0", "v1.2.0+dirty": "dev", "86accea": "dev", "86accea+dirty": "dev", "(devel)": "dev",
	} {
		if got := shortVersion(version); got != want {
			t.Errorf("%s: got %q, want %q", version, got, want)
		}
	}
}

func TestAgo(t *testing.T) {
	for d, want := range map[time.Duration]string{
		0: "just now", time.Minute: "1 minute ago", 59 * time.Minute: "59 minutes ago", 3 * time.Hour: "3 hours ago",
	} {
		if got := ago(d); got != want {
			t.Errorf("%v: got %q, want %q", d, got, want)
		}
	}
}
