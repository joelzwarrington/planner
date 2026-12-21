package tui

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"joelw.dev/planner/internal/planner"
	"joelw.dev/planner/todotxt"
)

var (
	enter = tea.KeyPressMsg{Code: tea.KeyEnter}
	esc   = tea.KeyPressMsg{Code: tea.KeyEscape}
	down  = tea.KeyPressMsg{Code: tea.KeyDown}
)

// typed returns the key presses to type text.
func typed(text string) []tea.Msg {
	var msgs []tea.Msg
	for _, r := range text {
		msgs = append(msgs, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return msgs
}

// run sends a message to m, and then what the command it returns results in.
func run(t *testing.T, m model, msg tea.Msg) model {
	t.Helper()
	next, cmd := m.Update(msg)
	if cmd == nil {
		t.Fatalf("%v did nothing", msg)
	}
	return update(t, next.(model), cmd())
}

func loaded(lines ...string) loadedMsg {
	msg := loadedMsg{files: saved, today: today}
	for _, line := range lines {
		msg.tasks = append(msg.tasks, todotxt.ParseTask(line))
	}
	return msg
}

func inDir(t *testing.T, tasks string) {
	t.Helper()
	t.Chdir(t.TempDir())
	for name, content := range map[string]string{planner.TasksFile: tasks, planner.EventsFile: ""} {
		if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func readTasks(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(planner.TasksFile)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestCreateFiles(t *testing.T) {
	t.Chdir(t.TempDir())
	m := update(t, newModel(t.Context(), start), tea.WindowSizeMsg{Width: 100, Height: 20}, load())
	if s := screen(m); !strings.Contains(s, "no todo.txt or calendar.txt") || !strings.Contains(s, "enter create") {
		t.Errorf("didn't ask:\n%s", s)
	}
	if m = update(t, m, press("a")); m.form != nil {
		t.Error("opened a form without files")
	}
	m = run(t, m, enter)
	if missing := planner.MissingFiles(); len(missing) > 0 {
		t.Errorf("%v are still missing", missing)
	}
	m = update(t, m, load())
	if s := screen(m); !strings.Contains(s, "Tasks (0)") {
		t.Errorf("still asks:\n%s", s)
	}

	if err := os.Remove(planner.EventsFile); err != nil {
		t.Fatal(err)
	}
	m = update(t, m, load())
	if s := screen(m); !strings.Contains(s, "no calendar.txt in") {
		t.Errorf("didn't ask for one file:\n%s", s)
	}
}

func TestNotLinked(t *testing.T) {
	unlinked := loaded("Task")
	unlinked.files.linked = false
	m := update(t, newModel(t.Context(), start), tea.WindowSizeMsg{Width: 100, Height: 20}, unlinked)
	s := screen(m)
	if !strings.Contains(s, "planner sync link") || strings.Contains(s, "sync now") {
		t.Errorf("got:\n%s", s)
	}
	if m = update(t, m, press("r"), after(time.Hour, unlinked.files)); m.syncing {
		t.Error("synced without a link")
	}
	// It may be linked while this is running.
	if m = update(t, m, loaded("Task")); !m.syncing || !strings.Contains(screen(m), "sync now") {
		t.Errorf("didn't sync once linked:\n%s", screen(m))
	}
}

func TestAddTask(t *testing.T) {
	inDir(t, "Existing\n")
	m := update(t, idle(t), loaded("Existing"), press("tab"), press("a"))
	// Letters that are keys elsewhere are typed here.
	m = update(t, m, typed("quiz? +Rare")...)
	m = update(t, m, down, press("b"), down)
	m = update(t, m, typed("someday")...)
	m = run(t, m, enter)
	if s := screen(m); !strings.Contains(s, "invalid date") || !strings.Contains(s, "quiz? +Rare") {
		t.Fatalf("the error or text isn't shown:\n%s", s)
	}
	if got := readTasks(t); got != "Existing\n" {
		t.Errorf("saved an invalid task: %q", got)
	}
	m.form.inputs[fieldDue].SetValue("2026-12-24")
	m = run(t, m, enter)
	if m.form != nil || !m.syncing {
		t.Errorf("form %v, syncing %v after saving", m.form, m.syncing)
	}
	want := "Existing\n(B) " + planner.FormatDate(planner.Today()) + " quiz? +Rare due:2026-12-24\n"
	if got := readTasks(t); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	m = update(t, m, load())
	if got := m.tasks[m.selected].Description; got != "quiz?" {
		t.Errorf("selected %q, want the new task", got)
	}
}

func TestAddNothing(t *testing.T) {
	inDir(t, "")
	m := run(t, update(t, idle(t), press("a")), enter)
	if s := screen(m); !strings.Contains(s, "can't be empty") {
		t.Errorf("got:\n%s", s)
	}
	if m = update(t, m, esc); m.form != nil {
		t.Error("the form is still open")
	}
}

func TestEditTask(t *testing.T) {
	inDir(t, "(A) First id:1\n(C) 2026-12-01 Second due:2026-12-24 id:2\n")
	m := update(t, idle(t), load(), down, press("e"))
	s := screen(m)
	for _, want := range []string{"Edit task", "Second", "C", "2026-12-24"} {
		if !strings.Contains(s, want) {
			t.Errorf("%q isn't shown:\n%s", want, s)
		}
	}
	m = update(t, m, typed(" try")...)

	// It changes elsewhere in the meantime.
	if err := os.WriteFile(planner.TasksFile, []byte("(A) First id:1\n(C) 2026-12-01 Other id:2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m = run(t, update(t, m, load()), enter)
	if s := screen(m); !strings.Contains(s, "Other") || !strings.Contains(s, "Second try") {
		t.Fatalf("doesn't show both versions:\n%s", s)
	}
	if got := readTasks(t); !strings.Contains(got, "Other") {
		t.Errorf("replaced a change that the user hadn't seen: %q", got)
	}
	m = run(t, m, enter)
	if got, want := readTasks(t), "(A) First id:1\n(C) 2026-12-01 Second try due:2026-12-24 id:2\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A task saved during a sync may have come too late to be included.
func TestSaveWhileSyncing(t *testing.T) {
	m := update(t, idle(t), press("r"), press("a"), savedMsg{task: todotxt.ParseTask("New")}, syncedMsg{}, after(time.Second, saved))
	if !m.syncing {
		t.Error("didn't sync again")
	}
}

func TestSelection(t *testing.T) {
	m := update(t, idle(t), loaded("One", "Two", "Three"), down)
	// Others are added, and it's given an ID.
	m = update(t, m, loaded("Zero", "One id:1", "Two id:2", "Three id:3"))
	if got := m.tasks[m.selected].Description; got != "Two" {
		t.Errorf("selected %q, want Two", got)
	}
	m = update(t, m, loaded("Zero"))
	if m.selected != 0 {
		t.Errorf("selected %d of one task", m.selected)
	}
	m = update(t, m, loaded())
	if m = update(t, m, down, press("e")); m.form != nil {
		t.Error("edited a task that doesn't exist")
	}

	var lines []string
	for range 50 {
		lines = append(lines, strings.Repeat("word ", 20))
	}
	lines = append(lines, "Last")
	m = update(t, m, loaded(lines...))
	for range 60 {
		m = update(t, m, tea.KeyPressMsg{Code: tea.KeyPgDown})
	}
	if s := screen(m); !strings.Contains(s, "› ") || !strings.Contains(s, "Last") {
		t.Errorf("the selected task isn't visible:\n%s", s)
	}
	for range 60 {
		m = update(t, m, tea.KeyPressMsg{Code: tea.KeyPgUp})
	}
	if m.selected != 0 || m.panes[paneTasks].YOffset() != 0 {
		t.Errorf("selected %d at line %d, want the top", m.selected, m.panes[paneTasks].YOffset())
	}
}

func TestFormAndCreateFit(t *testing.T) {
	missing := loadedMsg{today: today, missing: []string{planner.TasksFile}, dir: "/" + strings.Repeat("long/", 40)}
	form := update(t, idle(t), loaded(strings.Repeat("task ", 50)), press("e"), savedMsg{err: errors.New(strings.Repeat("long error ", 50))})
	for name, m := range map[string]model{"form": form, "create": update(t, idle(t), missing)} {
		for _, size := range []tea.WindowSizeMsg{{Width: 200, Height: 50}, {Width: 81, Height: 24}, {Width: 40, Height: 12}, {Width: 1, Height: 1}} {
			m = update(t, m, size)
			w, h := lipgloss.Size(m.View().Content)
			if size.Height > 1 && (w > size.Width || h != size.Height) {
				t.Errorf("%s: terminal is %dx%d, but the view is %dx%d", name, size.Width, size.Height, w, h)
			}
		}
	}
}

func TestDone(t *testing.T) {
	const before = "One id:1\nTwo id:2\nThree id:3\n"
	inDir(t, before)
	msg := load().(loadedMsg)
	msg.files.linked = true
	m := update(t, idle(t), msg, down)
	if strings.Contains(screen(m), "undo") {
		t.Error("offers to undo nothing")
	}
	if m = update(t, m, press("z")); len(m.tasks) != 3 {
		t.Fatal("undid nothing")
	}

	// It changes elsewhere in the meantime, which is kept.
	if err := os.WriteFile(planner.TasksFile, []byte("One id:1\nTwo! id:2\nThree id:3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m = run(t, m, press("x"))
	if len(m.tasks) != 2 || m.tasks[m.selected].Description != "Three" || !m.syncing {
		t.Errorf("got tasks %v, selected %d, syncing %v", m.tasks, m.selected, m.syncing)
	}
	want := "One id:1\nx " + planner.FormatDate(planner.Today()) + " Two! id:2\nThree id:3\n"
	if got := readTasks(t); got != want {
		t.Errorf("got %q, want %q", got, want)
	}

	m = update(t, run(t, update(t, m, load()), press("z")), load())
	if got, want := readTasks(t), "One id:1\nTwo! id:2\nThree id:3\n"; got != want {
		t.Errorf("after undoing: got %q, want %q", got, want)
	}
	if got := m.tasks[m.selected].Description; got != "Two!" {
		t.Errorf("selected %q, want the task that was undone", got)
	}

	// Only the tasks pane has a selected task.
	if m = update(t, m, press("tab"), press("x")); len(m.tasks) != 3 {
		t.Error("marked a task as done from the other pane")
	}
	if err := os.WriteFile(planner.TasksFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	m = run(t, update(t, m, press("tab")), press("x"))
	if s := screen(m); !strings.Contains(s, "couldn't mark the task") {
		t.Errorf("the error isn't shown:\n%s", s)
	}
}
