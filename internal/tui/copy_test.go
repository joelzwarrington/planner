package tui

import "testing"

// The commands aren't run, as they would replace what's in the clipboard.
func TestCopy(t *testing.T) {
	m := idle(t)
	if m = update(t, m, press("c")); m.message.text != "" {
		t.Errorf("got %q without anything to copy", m.message.text)
	}

	const (
		task  = "(A) 2026-12-01 Call Mom +Family due:2026-12-21"
		event = "2026-12-21 10:30 Team sync every:day"
	)
	m = update(t, m, withEvents(t, loaded(task+" id:abc"), event+" id:def\n"))
	check := func(m model, wantLine, wantMessage string) {
		t.Helper()
		if line, _ := m.selectedLine(); line != wantLine {
			t.Errorf("got line %q, want %q", line, wantLine)
		}
		next, cmd := fork(m).Update(press("c"))
		if cmd == nil {
			t.Error("nothing is copied")
		}
		shows(t, next.(model), wantMessage)
	}
	check(m, task, "Task copied")
	check(update(t, m, down), event, "Event copied")

	m = update(t, m, press("shift+tab"))
	if m = update(t, m, press("c")); m.message.text != "" {
		t.Errorf("got %q with only a day selected", m.message.text)
	}
	check(update(t, m, press("shift+down")), task, "Task copied")
}
