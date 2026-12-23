package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"joelw.dev/planner/todotxt"
)

// search opens the palette and types text.
func search(t *testing.T, m model, text string) model {
	t.Helper()
	return typeText(t, update(t, m, press("/")), text)
}

func typeText(t *testing.T, m model, text string) model {
	t.Helper()
	for _, r := range text {
		m = update(t, m, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return m
}

func names(m model) []string {
	var names []string
	for _, item := range m.palette.Items() {
		names = append(names, item.FilterValue())
	}
	return names
}

func TestPaletteCommands(t *testing.T) {
	m := update(t, idle(t), loaded("Renew passport"), press(">"))
	if got := names(m); m.palette.Value() != ">" || !slices.Equal(got, []string{"New task", "New event"}) {
		t.Errorf("%q has %q", m.palette.Value(), got)
	}
	shows(t, m, "enter run • esc cancel")
	if closed := update(t, m, esc); closed.palette != nil || closed.form != nil {
		t.Error("esc didn't close the palette")
	}

	if got := update(t, m, enter); got.palette != nil || got.form == nil || got.form.item.title() != "New task" {
		t.Errorf("got form %+v", got.form)
	}
	if got := update(t, typeText(t, m, " nevent"), enter); got.form == nil || got.form.item.title() != "New event" || got.form.pane != paneEvents {
		t.Errorf("got form %+v", got.form)
	}

	// From the calendar, the event is on the selected day.
	m = update(t, idle(t), press("tab"), press("tab"), press("l"), press(">"))
	m = update(t, typeText(t, m, "event"), enter)
	if m.form == nil || m.form.pane != paneCalendar || m.form.item.(*eventForm).input.Start != "2026-12-22" {
		t.Errorf("got form %+v", m.form)
	}
}

// Commands and what's searched for are never mixed, but the prefix switches
// between them.
func TestPaletteModes(t *testing.T) {
	m := update(t, idle(t), loaded("Renew passport", "Water plants"), press("/"))
	if got := names(m); !slices.Equal(got, []string{"Renew passport", "Water plants"}) {
		t.Errorf("searching for nothing found %q", got)
	}
	shows(t, m, "enter view • esc cancel")
	if got := names(typeText(t, m, "new")); !slices.Equal(got, []string{"Renew passport"}) {
		t.Errorf("searching found %q", got)
	}

	m = typeText(t, m, ">new")
	if got := names(m); !slices.Equal(got, []string{"New task", "New event"}) {
		t.Errorf("got commands %q", got)
	}
	backspace := tea.KeyPressMsg{Code: tea.KeyBackspace}
	if got := names(update(t, m, backspace, backspace, backspace, backspace)); !slices.Equal(got, []string{"Renew passport", "Water plants"}) {
		t.Errorf("without the prefix, found %q", got)
	}

	m = typeText(t, m, "zzz")
	shows(t, m, "No commands")
	if strings.Contains(screen(m), "enter run") {
		t.Error("offers to run nothing")
	}
}

func TestPaletteSearch(t *testing.T) {
	msg := withEvents(t, loaded("Call Mom +Family", "Water \x1b[2Jplants due:2026-12-22"),
		"2026-12-21 09:00 Standup every:day\n2026-12-23 14:00 Roadmap review @office\n")
	m := update(t, idle(t), msg)

	found := search(t, m, "PLANTS water")
	shows(t, found, "Task · Tue, Dec 22")
	if strings.Contains(found.View().Content, "\x1b[2J") {
		t.Error("shows a control character")
	}
	if got := update(t, found, enter); got.palette != nil || got.focus != paneTasks || got.selected[paneTasks] != 1 {
		t.Errorf("focused %v, selected %v", got.focus, got.selected)
	}

	found = search(t, m, "office")
	shows(t, found, "Event · Wed, Dec 23 · 14:00")
	got := update(t, found, enter)
	if got.focus != paneEvents || got.calendar[got.events[got.selected[paneEvents]].Index].Description != "Roadmap review" {
		t.Errorf("focused %v, selected %v", got.focus, got.selected)
	}

	// An event that repeats is only there once.
	if n := len(search(t, m, "standup").palette.Items()); n != 1 {
		t.Errorf("found %d standups, want 1", n)
	}

	// Pasting also searches, and choosing nothing keeps the palette open.
	none := update(t, search(t, m, ""), tea.PasteMsg{Content: "zzz"}, enter)
	shows(t, none, "Nothing found")

	// The files can change while it's open.
	found = search(t, m, "plants")
	moved := update(t, found, loadedMsg{files: edited, today: today, tasks: append(loaded("First").tasks, msg.tasks...)}, enter)
	if moved.selected[paneTasks] != 2 {
		t.Errorf("selected %d, want 2", moved.selected[paneTasks])
	}
	gone := update(t, found, loadedMsg{files: edited, today: today, tasks: []todotxt.Task{msg.tasks[0]}}, enter)
	shows(t, gone, "that was changed or deleted")
}

func TestPaletteSlash(t *testing.T) {
	m := update(t, idle(t), press("/"))
	if m.palette == nil {
		t.Fatal("/ didn't open the palette")
	}
	if m = update(t, m, press("/")); m.palette == nil || m.palette.Value() != "/" {
		t.Error("/ can't be typed in the palette")
	}
}

func TestPaletteLabels(t *testing.T) {
	msg := withEvents(t, loaded("(A) Call Mom +Family @phone", "Call the bank @phone", "(B) Book flights +Travel", "Plan dinner +Family"),
		"2026-12-23 Family party +Family\n")
	m := update(t, idle(t), msg)

	for _, test := range []struct{ query, want string }{
		{"project:Family ", "Call Mom +Family @phone|Plan dinner +Family|Family party +Family"},
		{"project:family type:task ", "Call Mom +Family @phone|Plan dinner +Family"},
		{"project:Family project:Travel type:task ", "Call Mom +Family @phone|Book flights +Travel|Plan dinner +Family"},
		{"call context:phone ", "Call Mom +Family @phone|Call the bank @phone"},
		{"context:phone bank", "Call the bank @phone"},
		{"priority:a ", "Call Mom +Family @phone"},
		{"type:event ", "Family party +Family"},
		{"project:Fam ", ""},
		{"project:", "Family|Travel"}, // the values to choose from
		{"project:RAV", "Travel"},
		{"type:", "task|event"},
		{"priority:", "A|B"},
	} {
		var want []string
		got := names(search(t, m, test.query))
		if test.want != "" {
			want = strings.Split(test.want, "|")
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%q found %q, want %q", test.query, got, want)
		}
	}

	// Enter first completes the value, and then goes to what's found.
	found := search(t, m, "project:tra")
	shows(t, found, "Filter by project")
	shows(t, found, "1 item")
	shows(t, found, "enter filter • esc back")
	found = update(t, found, enter)
	if found.palette == nil || found.palette.Value() != "project:Travel " {
		t.Fatalf("got palette %+v", found.palette)
	}
	if got := update(t, found, enter); got.palette != nil || got.focus != paneTasks || got.selected[paneTasks] != 2 {
		t.Errorf("focused %v, selected %v", got.focus, got.selected)
	}

	// Esc first stops completing, and then closes the palette.
	found = update(t, search(t, m, "project:"), esc)
	if found.palette == nil || found.palette.Completing() {
		t.Fatal("esc closed the palette, or didn't stop completing")
	}
	if found = update(t, found, esc); found.palette != nil {
		t.Error("esc didn't close the palette")
	}
}

func TestPaletteFits(t *testing.T) {
	for _, size := range []tea.WindowSizeMsg{{Width: 200, Height: 50}, {Width: 81, Height: 24}, {Width: 40, Height: 12}, {Width: 20, Height: 6}, {Width: 1, Height: 1}} {
		m := update(t, idle(t), loaded("Water plants"), press(">"), size)
		w, h := lipgloss.Size(m.View().Content)
		if w > size.Width || h > size.Height {
			t.Errorf("terminal is %dx%d, but the view is %dx%d", size.Width, size.Height, w, h)
		}
		if size.Height >= 12 {
			shows(t, m, "New task")
		}
	}
}
