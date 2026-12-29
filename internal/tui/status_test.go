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
		if m.message.text != want || m.message.failed {
			t.Errorf("got %+v, want %q", m.message, want)
		}
		m = update(t, m, linked()) // which leaves it
		shows(t, m, want)
	}

	m = fill(t, run(t, m, press("n")), "New")
	check("Task added")
	if m.focus != focusEditor || m.form.isDraft() {
		t.Error("the editor isn't ready for another task")
	}
	m = run(t, m, press("tab"), press("e"), press("!"), ctrlS)
	check("Task updated")
	if m.focus != focusMain {
		t.Error("the editor is still focused after editing")
	}
	m = run(t, m, press("x"))
	check("Task completed")
	m = run(t, m, press("z"))
	check("Task reopened")

	m = run(t, m, press("n"))
	m = run(t, typeText(t, m, day(0)+" Party"), ctrlS)
	check("Event added")
	m = run(t, m, press("tab"), press("e"), press("!"), ctrlS)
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
	shows(t, m, " ERROR  first")
	m.showMessage("second", false)
	m = update(t, m, first)
	shows(t, m, " OKAY!  second")
	if m = update(t, m, clearMessageMsg{m.message.seq}); m.message.text != "" {
		t.Errorf("%q is still shown", m.message.text)
	}

	m.showMessage(strings.Repeat("long ", 50), false)
	if bar := m.viewBar(m.width); lipgloss.Width(bar) != m.width || !strings.Contains(bar, "…") {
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
