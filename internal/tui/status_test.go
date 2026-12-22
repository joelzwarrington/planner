package tui

import (
	"errors"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"joelw.dev/planner/internal/planner"
)

func TestMessages(t *testing.T) {
	inDir(t, "Existing id:1\n", "")
	linked := func() loadedMsg {
		msg := load().(loadedMsg)
		msg.files.linked = true
		return msg
	}
	m := update(t, idle(t), linked())
	check := func(want string) {
		t.Helper()
		if text, failed := m.status(); text != want || failed {
			t.Errorf("got %q, failed %v, want %q", text, failed, want)
		}
		m = update(t, m, linked()) // which leaves it
		shows(t, m, want)
	}

	m = run(t, fill(t, run(t, m, press("n")), "New"), ctrlS)
	check("Task added")
	m = run(t, m, press("e"), press("!"), ctrlS)
	check("Task updated")
	m = run(t, m, press("x"))
	check("Task completed")
	m = run(t, m, press("z"))
	check("Task reopened")

	m = run(t, m, press("tab"), press("n"))
	m = run(t, fill(t, fill(t, m, "Party"), ""), press("t"), press("o"), press("d"), press("a"), press("y"), ctrlS)
	check("Event added")
	m = run(t, m, press("e"), press("!"), ctrlS)
	check("Event updated")
}

func TestCreatedMessage(t *testing.T) {
	inDir(t, "", "")
	m := update(t, idle(t), createFiles([]string{planner.TasksFile, planner.EventsFile}, false)())
	shows(t, m, "Created todo.txt and calendar.txt")
}

func TestMessageTimeout(t *testing.T) {
	m := idle(t)
	if cmd := m.showMessage("first", true); cmd == nil {
		t.Fatal("nothing clears it")
	}
	first := clearMessageMsg{m.message.seq}
	if _, failed := m.status(); !failed {
		t.Error("the error doesn't look like one")
	}
	m.showMessage("second", false)
	m = update(t, m, first)
	if text, failed := m.status(); text != "second" || failed {
		t.Errorf("got %q, failed %v after the first timed out", text, failed)
	}
	if m = update(t, m, clearMessageMsg{m.message.seq}); m.message.text != "" {
		t.Errorf("%q is still shown", m.message.text)
	}

	m.showMessage(strings.Repeat("long ", 50), false)
	if bar := m.viewStatus(); lipgloss.Width(bar) != m.width || !strings.Contains(bar, "…") {
		t.Errorf("got %q", bar)
	}
}

// Only syncs that the user asked for have a message.
func TestSyncedMessage(t *testing.T) {
	if m := idle(t); m.message.text != "" {
		t.Errorf("got %q after syncing on its own", m.message.text)
	}
	m := update(t, idle(t), ctrlS, syncedMsg{err: planner.ErrFileChanged})
	if m.message.text != "" {
		t.Errorf("got %q before the retry", m.message.text)
	}
	if m = update(t, m, syncedMsg{}); m.message.text != "Synced" {
		t.Errorf("got %q", m.message.text)
	}
	m = update(t, idle(t), ctrlS, syncedMsg{err: errors.New("no route")}, syncedMsg{})
	if m.message.text != "" {
		t.Errorf("got %q long after asking", m.message.text)
	}
}
