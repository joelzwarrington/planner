package tui

import (
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"joelw.dev/planner/internal/planner"
)

func TestDeleteTask(t *testing.T) {
	const before = "One id:1\nTwo id:2\n"
	inDir(t, before, "")
	m := update(t, idle(t), press("d"))
	if m.deleting != nil {
		t.Error("asks to delete nothing")
	}
	m = update(t, m, load(), tea.WindowSizeMsg{Width: 60, Height: 20})

	m = run(t, m, press("d"))
	shows(t, m, "Delete “One”?")
	shows(t, m, "y delete • esc cancel")
	for _, k := range []tea.KeyPressMsg{press("d"), press("x"), enter, esc} { // only y confirms
		m = run(t, m, k)
	}
	if got := readTasks(t); m.deleting != nil || got != before {
		t.Errorf("got %q after canceling", got)
	}

	// The status bar still asks if there's a message.
	m = update(t, m, press("d"))
	m.showMessage("Synced", false)
	shows(t, m, "Delete “One”?")

	// What the user hasn't seen is kept.
	if err := os.WriteFile(planner.TasksFile, []byte("Changed id:1\nTwo id:2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m = run(t, m, press("y"))
	shows(t, m, "Couldn't delete it: it was changed")

	msg := load().(loadedMsg)
	msg.files.linked = true
	m = run(t, update(t, m, msg), press("x")) // the first one, which goes last
	m = update(t, m, load(), down)
	m = run(t, m, press("d"), press("y"))
	shows(t, m, "Task deleted")
	if got := readTasks(t); got != "Two id:2\n" || !m.syncing {
		t.Errorf("got %q, syncing %v", got, m.syncing)
	}
	if len(m.done) != 0 {
		t.Error("offers to reopen the deleted task")
	}
	if m = update(t, m, load()); len(m.tasks) != 1 || m.selected[paneTasks] != 0 {
		t.Errorf("got tasks %v, selected %d", m.tasks, m.selected[paneTasks])
	}
}

func TestDeleteEvent(t *testing.T) {
	date := planner.Today().Format(time.DateOnly)
	inDir(t, "", date+" Gym every:day id:1\n")
	m := run(t, update(t, idle(t), load(), press("tab"), down), press("d"))
	shows(t, m, "Delete all repeats of “Gym”?")
	m = run(t, m, press("y"))
	shows(t, m, "Event deleted")
	if got := read(t, planner.EventsFile); strings.TrimSpace(got) != "" {
		t.Errorf("got %q", got)
	}

	// Nothing is selected in the calendar.
	if m = update(t, m, press("tab"), press("d")); m.deleting != nil {
		t.Error("asks to delete from the calendar")
	}
}
